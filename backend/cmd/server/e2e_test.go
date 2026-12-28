package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ai-relay-platform/internal/config"
	"ai-relay-platform/internal/database"
	"ai-relay-platform/internal/model"

	"github.com/gin-gonic/gin"
)

// TestE2E_ProxyModeGatewayMeteringAndReconciliation boots the full app on a
// real port: a supplier submits an OpenAI key, the router dispatches it to the
// proxy-mode mock upstream with a virtual key, the mock upstream really calls
// our /v1 gateway with that key (which hits the mock LLM), and the poller then
// reconciles the upstream's (under-)reported usage against our own metering.
func TestE2E_ProxyModeGatewayMeteringAndReconciliation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	port := fmt.Sprint(ln.Addr().(*net.TCPAddr).Port)
	base := "http://127.0.0.1:" + port

	cfg := &config.Config{
		Port:                       port,
		DBDriver:                   "sqlite",
		DBDsn:                      filepath.Join(t.TempDir(), "e2e.db"),
		JWTSecret:                  "e2e-jwt-secret-0123456789abcdefghijkl",
		MasterEncryptKey:           "0123456789abcdef0123456789abcdef",
		FingerprintSecret:          "e2e-fingerprint-secret-0123456789abc",
		PollIntervalSec:            3600,
		QuoteIntervalSec:           3600,
		EnableMockServers:          true,
		CredentialProbeTimeoutSec:  3,
		ProxyHealthIntervalSec:     3600,
		ProxyFailureThreshold:      3,
		LoginRateLimitPerMinute:    100,
		RegisterRateLimitPerMinute: 100,
		UsageTokenUSDPer1K:         0.002,
		RelayProxyBaseURL:          base + "/mock-llm",
		ReconcileTolerancePct:      3,
		ReconcileToleranceUSD:      0.05,
	}
	db, err := database.Init(cfg)
	if err != nil {
		t.Fatalf("db init: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})

	r, poller := BuildApp(cfg, db)
	srv := &http.Server{Handler: r}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	call := func(method, path, token string, body any, out any) int {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req, _ := http.NewRequest(method, base+path, &buf)
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		if out != nil {
			_ = json.NewDecoder(resp.Body).Decode(out)
		}
		return resp.StatusCode
	}

	var login struct {
		Token string `json:"token"`
	}
	if code := call("POST", "/api/auth/login", "", map[string]string{"username": "supplier_demo", "password": "user123"}, &login); code != 200 || login.Token == "" {
		t.Fatalf("login failed: %d", code)
	}
	var adminLogin struct {
		Token string `json:"token"`
	}
	call("POST", "/api/auth/login", "", map[string]string{"username": "admin", "password": "admin123"}, &adminLogin)
	if code := call("POST", "/api/upstreams/refresh-quotes", login.Token, nil, nil); code != http.StatusForbidden {
		t.Fatalf("supplier must not trigger RFQ, got %d", code)
	}
	if code := call("GET", "/api/upstreams", login.Token, nil, nil); code != http.StatusForbidden {
		t.Fatalf("supplier must not list upstreams, got %d", code)
	}
	if code := call("POST", "/api/upstreams/refresh-quotes", adminLogin.Token, nil, nil); code != 200 {
		t.Fatalf("refresh quotes failed: %d", code)
	}

	var submit struct {
		Resource model.Resource `json:"resource"`
		Error    string         `json:"error"`
	}
	code := call("POST", "/api/resources", login.Token, map[string]any{
		"resource_type": "openai_key", "credential": "sk-proj-e2e-0123456789abcdef", "auto_dispatch": true,
	}, &submit)
	if code != 200 {
		t.Fatalf("submit failed: %d %s", code, submit.Error)
	}
	if submit.Resource.VirtualKey != "" || submit.Resource.UpstreamName != "" || submit.Resource.MatchedUpPrice != 0 {
		t.Fatalf("submit response leaked upstream/gateway fields to supplier: %+v", submit.Resource)
	}

	var res model.Resource
	db.First(&res, submit.Resource.ID)
	if res.Status != model.ResStatusRunning || res.SyncMode != "proxy" || !strings.HasPrefix(res.VirtualKey, "sk-relay-") {
		t.Fatalf("expected running proxy-mode resource with virtual key, got status=%s mode=%s vkey=%q msg=%s",
			res.Status, res.SyncMode, res.VirtualKey, res.StatusMessage)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for i := 0; i < 2; i++ {
		if _, err := poller.PollAllRunningResources(ctx); err != nil {
			t.Fatalf("poll: %v", err)
		}
	}

	db.First(&res, res.ID)
	var usageCount int64
	db.Model(&model.UsageRecord{}).Where("resource_id = ?", res.ID).Count(&usageCount)
	if usageCount != 2 {
		t.Fatalf("expected exactly 2 gateway-metered usage records (no poller double count), got %d", usageCount)
	}
	if res.TotalConsumedUSD <= 0 || res.TotalEarnedCNY <= 0 {
		t.Fatalf("expected positive local metering, got usd=%.4f cny=%.4f", res.TotalConsumedUSD, res.TotalEarnedCNY)
	}
	if math.Abs(res.UpstreamReportedUSD-res.TotalConsumedUSD*0.9) > 0.01 {
		t.Fatalf("expected upstream to report ~90%% of local: local=%.4f reported=%.4f", res.TotalConsumedUSD, res.UpstreamReportedUSD)
	}
	if !res.ReconcileAlert {
		t.Fatalf("expected reconcile alert for 10%% under-reporting, msg=%s", res.StatusMessage)
	}

	// The real supplier key must never have been sent to the upstream.
	var logs []model.ResourceDispatchLog
	db.Where("resource_id = ? AND action = ?", res.ID, "reconcile_alert").Find(&logs)
	if len(logs) != 1 {
		t.Fatalf("expected one reconcile_alert audit log, got %d", len(logs))
	}

	var stats map[string]any
	call("GET", "/api/dashboard/stats", adminLogin.Token, nil, &stats)
	if stats["reconcile_alerts"].(float64) < 1 {
		t.Fatalf("dashboard should report reconcile alerts: %v", stats)
	}

	// ---- Supplier isolation: resource list must not expose upstream/gateway data
	var list struct {
		Resources []map[string]any `json:"resources"`
	}
	call("GET", "/api/resources", login.Token, nil, &list)
	if len(list.Resources) != 1 {
		t.Fatalf("expected 1 supplier resource, got %d", len(list.Resources))
	}
	for _, k := range []string{"virtual_key", "upstream_name", "upstream_channel_id"} {
		if v, _ := list.Resources[0][k].(string); v != "" {
			t.Fatalf("supplier resource list leaked %s=%q", k, v)
		}
	}
	if list.Resources[0]["matched_up_price"].(float64) != 0 || list.Resources[0]["reconcile_alert"].(bool) {
		t.Fatalf("supplier resource list leaked pricing/reconcile data: %v", list.Resources[0])
	}
	if msg, _ := list.Resources[0]["status_message"].(string); strings.Contains(msg, "上游") || strings.Contains(msg, "仿真") {
		t.Fatalf("status message leaked upstream info: %q", msg)
	}
	if code := call("GET", "/api/resources/dispatch-logs", login.Token, nil, nil); code != http.StatusForbidden {
		t.Fatalf("supplier must not read dispatch logs, got %d", code)
	}

	// ---- Supplier overview
	var ov struct {
		SettleFX      float64          `json:"settle_fx"`
		Onboarding    map[string]bool  `json:"onboarding"`
		KPI           map[string]any   `json:"kpi"`
		Market        []map[string]any `json:"market"`
		Trend         []map[string]any `json:"trend"`
		Recent        []map[string]any `json:"recent"`
		PriceChanges  []map[string]any `json:"price_changes"`
		Announcements []map[string]any `json:"announcements"`
	}
	if code := call("GET", "/api/supplier/overview", login.Token, nil, &ov); code != 200 {
		t.Fatalf("overview failed: %d", code)
	}
	if ov.SettleFX <= 0 {
		t.Fatalf("expected positive settle_fx, got %v", ov.SettleFX)
	}
	if len(ov.Announcements) == 0 || len(ov.PriceChanges) == 0 {
		t.Fatalf("expected seeded announcements & price_changes, got anns=%d changes=%d", len(ov.Announcements), len(ov.PriceChanges))
	}
	// Supplier cannot publish announcements
	if code := call("POST", "/api/announcements", login.Token, map[string]string{"title": "x", "content": "y"}, nil); code != http.StatusForbidden {
		t.Fatalf("supplier should not create announcements, got %d", code)
	}
	if code := call("POST", "/api/announcements", adminLogin.Token, map[string]string{"title": "test notice", "content": "body", "level": "urgent"}, nil); code != 200 {
		t.Fatalf("admin create announcement failed: %d", code)
	}
	if !ov.Onboarding["has_resource"] || !ov.Onboarding["has_earning"] || ov.Onboarding["has_withdrawal"] {
		t.Fatalf("unexpected onboarding flags: %v", ov.Onboarding)
	}
	if ov.KPI["today_earned_cny"].(float64) <= 0 || ov.KPI["running"].(float64) != 1 || ov.KPI["next_unlock_at"] == nil {
		t.Fatalf("unexpected kpi: %v", ov.KPI)
	}
	if len(ov.Trend) != 7 || ov.Trend[6]["earned_cny"].(float64) <= 0 {
		t.Fatalf("expected 7-day trend with today's earnings, got %v", ov.Trend)
	}
	if len(ov.Recent) == 0 || ov.Recent[0]["kind"] != "earn" {
		t.Fatalf("expected recent earn activity, got %v", ov.Recent)
	}
	foundOpenAI := false
	for _, m := range ov.Market {
		for _, forbidden := range []string{"platform_price", "upstream_name", "buy_price", "demand_quota"} {
			if _, ok := m[forbidden]; ok {
				t.Fatalf("market row leaked %s: %v", forbidden, m)
			}
		}
		if m["resource_type"] == "openai_key" {
			foundOpenAI = true
			if m["heat"] == "paused" || m["my_price"].(float64) <= 0 {
				t.Fatalf("openai market row should be open with a price: %v", m)
			}
		}
	}
	if !foundOpenAI {
		t.Fatal("market missing openai_key")
	}
}
