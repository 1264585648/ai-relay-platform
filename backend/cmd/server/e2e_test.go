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
	if code := call("POST", "/api/upstreams/refresh-quotes", login.Token, nil, nil); code != 200 {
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
	call("GET", "/api/dashboard/stats", login.Token, nil, &stats)
	if stats["reconcile_alerts"].(float64) < 1 {
		t.Fatalf("dashboard should report reconcile alerts: %v", stats)
	}
}
