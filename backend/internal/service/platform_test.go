package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"ai-relay-platform/internal/config"
	"ai-relay-platform/internal/model"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setupTestDB(t *testing.T) (*gorm.DB, *config.Config) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("sqlite open failed: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1) // keep a single shared :memory: connection
	}
	if err := db.AutoMigrate(
		&model.User{},
		&model.PlatformPricing{},
		&model.AgentPricingRule{},
		&model.Upstream{},
		&model.UpstreamQuote{},
		&model.ProxyNode{},
		&model.Resource{},
		&model.ResourceDispatchLog{},
		&model.UsageRecord{},
		&model.LedgerAccount{},
		&model.LedgerEntry{},
		&model.Withdrawal{},
	); err != nil {
		t.Fatalf("automigrate failed: %v", err)
	}
	cfg := &config.Config{
		JWTSecret:                 "test-jwt-secret-12345678901234567890",
		MasterEncryptKey:          "0123456789abcdef0123456789abcdef",
		FingerprintSecret:         "test-fingerprint-secret-1234567890",
		CredentialProbeTimeoutSec: 3,
		ProxyHealthIntervalSec:    60,
		ProxyFailureThreshold:     2,
		UsageTokenUSDPer1K:        0.002,
	}
	return db, cfg
}

func TestLedger_SplitMaturityAndClawback(t *testing.T) {
	db, cfg := setupTestDB(t)
	authSvc := NewAuthService(db, cfg)
	ledgerSvc := NewLedgerService(db, authSvc)

	// Platform base price = 5.00 CNY/USD, Agent sub_price = 4.50 CNY/USD, Upstream price = 5.80 CNY/USD
	db.Create(&model.PlatformPricing{ResourceType: model.ResTypeOpenAIKey, DisplayName: "OpenAI", Category: "api_key", BaseBuyPrice: 5.00})
	agent := model.User{Username: "agent1", PasswordHash: "x", Role: model.RoleAgent, AncestorPath: "0/", InviteCode: "AG1", Status: "active"}
	db.Create(&agent)
	db.Create(&model.AgentPricingRule{AgentID: agent.ID, ResourceType: model.ResTypeOpenAIKey, SubPrice: 4.50})
	supplier := model.User{Username: "sup1", PasswordHash: "x", Role: model.RoleSupplier, ParentID: &agent.ID, AncestorPath: "0/1/", InviteCode: "SP1", Status: "active"}
	db.Create(&supplier)

	// Cannot set sub_price higher than effective price
	if err := authSvc.SetAgentPricingRule(&agent, model.ResTypeOpenAIKey, 5.20); err == nil {
		t.Fatal("expected spread inversion error")
	}

	up := model.Upstream{Name: "Up1", AdapterType: model.AdapterMockHTTP, Endpoint: "http://localhost", SettlementCycleDays: 1, Status: "active"}
	db.Create(&up)

	res := model.Resource{
		UserID:            supplier.ID,
		Username:          supplier.Username,
		ResourceType:      model.ResTypeOpenAIKey,
		Category:          "api_key",
		MaskedCredential:  "sk-***",
		FingerprintHash:   "fp1",
		EncryptedPayload:  "enc",
		Status:            model.ResStatusRunning,
		CurrentUpstreamID: &up.ID,
		MatchedUpPrice:    5.80,
	}
	db.Create(&res)

	rec, err := ledgerSvc.RecordUsageAndSplitWithTokens(&res, "idem-1", 0, 10.0, TokenUsage{InputTokens: 1000, OutputTokens: 500})
	if err != nil {
		t.Fatalf("record usage failed: %v", err)
	}
	if rec.SupplierCNY != 45.0 || rec.AgentCommission != 5.0 || rec.PlatformProfit != 8.0 {
		t.Fatalf("unexpected split: supplier=%.2f agent=%.2f platform=%.2f", rec.SupplierCNY, rec.AgentCommission, rec.PlatformProfit)
	}

	// Maturity check: created now with 1-day cycle should NOT settle strictly
	cnt, _, err := ledgerSvc.SettlePendingBalances()
	if err != nil || cnt != 0 {
		t.Fatalf("expected 0 premature settlements, got cnt=%d err=%v", cnt, err)
	}

	// Backdate record by 25 hours -> should settle cleanly
	db.Model(&model.UsageRecord{}).Where("id = ?", rec.ID).Update("created_at", time.Now().Add(-25*time.Hour))
	cnt, total, err := ledgerSvc.SettlePendingBalances()
	if err != nil || cnt != 1 || total != 50.0 {
		t.Fatalf("expected 1 settled record totaling 50.0, got cnt=%d total=%.2f err=%v", cnt, total, err)
	}

	// Clawback 20 CNY across supplier & agent (now in available balance)
	if err := ledgerSvc.ClawbackUsage(rec.ID, 20.0, "chargeback"); err != nil {
		t.Fatalf("clawback failed: %v", err)
	}
	// Idempotent repeat of same target should be a no-op
	if err := ledgerSvc.ClawbackUsage(rec.ID, 20.0, "chargeback"); err != nil {
		t.Fatalf("idempotent clawback failed: %v", err)
	}

	supAcc, _ := ledgerSvc.GetUserAccounts(supplier.ID)
	if supAcc[model.AccTypeAvailable] != 25.0 {
		t.Fatalf("expected supplier available=25.0 after clawback, got %.2f", supAcc[model.AccTypeAvailable])
	}
}

func TestProxyHealth_AutoMigrateUnhealthy(t *testing.T) {
	db, cfg := setupTestDB(t)
	cfg.EnableProxyHealthCheck = true
	cfg.ProxyFailureThreshold = 2

	goodProxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ip":"1.1.1.1"}`))
	}))
	defer goodProxy.Close()

	// Target URL served through the proxy
	probeTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer probeTarget.Close()
	cfg.ProxyProbeURL = probeTarget.URL

	badNode := model.ProxyNode{UserID: 1, Protocol: "http", Address: "http://127.0.0.1:1", Region: "US", Status: "bound"}
	db.Create(&badNode)
	idleNode := model.ProxyNode{UserID: 1, Protocol: "http", Address: goodProxy.URL, Region: "US", Status: "idle"}
	db.Create(&idleNode)

	res := model.Resource{
		UserID:           1,
		ResourceType:     model.ResTypeOpenAIKey,
		Category:         "api_key",
		MaskedCredential: "sk-***",
		FingerprintHash:  "fp2",
		EncryptedPayload: "enc",
		ProxyURL:         badNode.Address,
		Status:           model.ResStatusRunning,
	}
	db.Create(&res)
	db.Model(&badNode).Update("bound_resource_id", res.ID)

	svc := NewProxyHealthService(db, cfg)
	// First check -> failure_count = 1 (below threshold 2)
	_, unhealthy1, migrated1, err := svc.CheckAll(context.Background())
	if err != nil || unhealthy1 != 0 || migrated1 != 0 {
		t.Fatalf("unexpected 1st check: unhealthy=%d migrated=%d err=%v", unhealthy1, migrated1, err)
	}
	// Second check -> threshold reached -> migrated to idleNode
	_, unhealthy2, migrated2, err := svc.CheckAll(context.Background())
	if err != nil || unhealthy2 != 1 || migrated2 != 1 {
		t.Fatalf("unexpected 2nd check: unhealthy=%d migrated=%d err=%v", unhealthy2, migrated2, err)
	}
	var updatedRes model.Resource
	db.First(&updatedRes, res.ID)
	if updatedRes.ProxyURL != idleNode.Address {
		t.Fatalf("expected resource migrated to %s, got %s", idleNode.Address, updatedRes.ProxyURL)
	}
}

func TestCredentialProbe_LiveHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-valid-123456" {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": "bad key"}})
			return
		}
		w.Header().Set("x-ratelimit-tier", "Tier4")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
	}))
	defer srv.Close()

	_, cfg := setupTestDB(t)
	cfg.EnableCredentialProbe = true
	cfg.CredentialProbeBaseURL = srv.URL
	probe := NewCredentialProbe(cfg)

	okRes := probe.Probe(context.Background(), model.ResTypeOpenAIKey, "sk-valid-123456", "")
	if !okRes.Valid || okRes.Tier != "Tier4" {
		t.Fatalf("expected valid Tier4 probe, got %#v", okRes)
	}
	badRes := probe.Probe(context.Background(), model.ResTypeOpenAIKey, "sk-invalid-999", "")
	if badRes.Valid {
		t.Fatalf("expected invalid probe result, got %#v", badRes)
	}
}
