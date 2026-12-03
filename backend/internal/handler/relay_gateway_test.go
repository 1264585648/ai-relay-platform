package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"ai-relay-platform/internal/config"
	"ai-relay-platform/internal/crypto"
	"ai-relay-platform/internal/model"
	"ai-relay-platform/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestRelayGateway_OpenAIAndAnthropicMetering(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var seenOpenAIAuth, seenClaudeKey string
	upstreamMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/chat/completions":
			seenOpenAIAuth = r.Header.Get("Authorization")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "chatcmpl-1",
				"usage": map[string]any{
					"prompt_tokens":     1000,
					"completion_tokens": 500,
				},
			})
		case "/v1/messages":
			seenClaudeKey = r.Header.Get("x-api-key")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "msg-1",
				"usage": map[string]any{
					"input_tokens":  2000,
					"output_tokens": 1000,
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstreamMock.Close()

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("sqlite err: %v", err)
	}
	_ = db.AutoMigrate(
		&model.User{}, &model.PlatformPricing{}, &model.AgentPricingRule{},
		&model.Upstream{}, &model.Resource{}, &model.UsageRecord{},
		&model.LedgerAccount{}, &model.LedgerEntry{},
	)

	cfg := &config.Config{
		MasterEncryptKey:   "0123456789abcdef0123456789abcdef",
		UsageTokenUSDPer1K: 0.002,
		RelayProxyBaseURL:  upstreamMock.URL,
	}

	authSvc := service.NewAuthService(db, cfg)
	ledgerSvc := service.NewLedgerService(db, authSvc)

	user := model.User{Username: "sup", PasswordHash: "x", Role: model.RoleSupplier, AncestorPath: "0/", InviteCode: "S1", Status: "active"}
	db.Create(&user)
	db.Create(&model.PlatformPricing{ResourceType: model.ResTypeOpenAIKey, DisplayName: "OpenAI", Category: "api_key", BaseBuyPrice: 4.0})
	db.Create(&model.PlatformPricing{ResourceType: model.ResTypeAnthropicKey, DisplayName: "Claude", Category: "api_key", BaseBuyPrice: 5.0})

	up := model.Upstream{Name: "Local", AdapterType: model.AdapterLocalProxy, Endpoint: "local://", Status: "active"}
	db.Create(&up)

	encOpenAI, _ := crypto.EncryptAESGCM(cfg.MasterEncryptKey, "sk-real-openai-secret")
	encClaude, _ := crypto.EncryptAESGCM(cfg.MasterEncryptKey, "sk-ant-real-claude-secret")

	db.Create(&model.Resource{
		UserID:            user.ID,
		Username:          user.Username,
		ResourceType:      model.ResTypeOpenAIKey,
		Category:          "api_key",
		MaskedCredential:  "sk-r****cret",
		FingerprintHash:   "fp-oai",
		EncryptedPayload:  encOpenAI,
		Status:            model.ResStatusRunning,
		CurrentUpstreamID: &up.ID,
		VirtualKey:        "sk-relay-virtual-openai",
		MatchedUpPrice:    4.5,
	})
	db.Create(&model.Resource{
		UserID:            user.ID,
		Username:          user.Username,
		ResourceType:      model.ResTypeAnthropicKey,
		Category:          "api_key",
		MaskedCredential:  "sk-a****cret",
		FingerprintHash:   "fp-ant",
		EncryptedPayload:  encClaude,
		Status:            model.ResStatusRunning,
		CurrentUpstreamID: &up.ID,
		VirtualKey:        "sk-relay-virtual-claude",
		MatchedUpPrice:    5.5,
	})

	proxyH := NewProxyHandler(db)
	proxyH.SetRelayDependencies(cfg, ledgerSvc, nil)

	r := gin.New()
	r.POST("/v1/chat/completions", proxyH.RelayGateway)
	r.POST("/v1/messages", proxyH.RelayGateway)

	// 1. OpenAI Virtual Key Call
	req1 := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewBufferString(`{"model":"gpt-4o"}`))
	req1.Header.Set("Authorization", "Bearer sk-relay-virtual-openai")
	w1 := httptest.NewRecorder()
	r.ServeHTTP(w1, req1)
	if w1.Code != http.StatusOK || seenOpenAIAuth != "Bearer sk-real-openai-secret" {
		t.Fatalf("openai relay failed: code=%d auth=%s", w1.Code, seenOpenAIAuth)
	}

	// 2. Anthropic Virtual Key Call
	req2 := httptest.NewRequest(http.MethodPost, "/v1/messages", bytes.NewBufferString(`{"model":"claude-sonnet-4-5"}`))
	req2.Header.Set("x-api-key", "sk-relay-virtual-claude")
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, req2)
	if w2.Code != http.StatusOK || seenClaudeKey != "sk-ant-real-claude-secret" {
		t.Fatalf("claude relay failed: code=%d key=%s", w2.Code, seenClaudeKey)
	}

	var usageCount int64
	db.Model(&model.UsageRecord{}).Count(&usageCount)
	if usageCount != 2 {
		t.Fatalf("expected 2 metered usage records, got %d", usageCount)
	}
	accs, _ := ledgerSvc.GetUserAccounts(user.ID)
	if accs[model.AccTypePending] <= 0 {
		t.Fatalf("expected positive pending earnings from relay metering, got %#v", accs)
	}
}

func TestRateLimitMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/login", RateLimitMiddleware(2), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/login", nil)
		req.RemoteAddr = "10.0.0.1:1234"
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200 on request %d, got %d", i+1, w.Code)
		}
	}
	req3 := httptest.NewRequest(http.MethodPost, "/login", nil)
	req3.RemoteAddr = "10.0.0.1:1234"
	w3 := httptest.NewRecorder()
	r.ServeHTTP(w3, req3)
	if w3.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on 3rd request, got %d", w3.Code)
	}
}
