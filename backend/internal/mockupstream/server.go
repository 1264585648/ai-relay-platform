package mockupstream

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net/http"
	"strings"
	"sync"
	"time"

	"ai-relay-platform/internal/adapter"
	"ai-relay-platform/internal/model"

	"github.com/gin-gonic/gin"
)

type mockChannel struct {
	ChannelID        string
	ResourceType     string
	Credential       string
	DeclaredQuotaUSD float64
	TotalConsumedUSD float64
	Status           string
	CreatedAt        time.Time
}

type mockStore struct {
	mu       sync.Mutex
	code     string
	quotes   []adapter.QuoteItem
	channels map[string]*mockChannel
	seq      int
	// reportRatio < 1 simulates an upstream that under-reports consumption
	// (the "吃量 / 黑账" case our reconciliation is meant to catch).
	reportRatio float64
}

// Store A mimics token.lk999.ai: API Keys & Cloud IAM with % discount @ 6.72 FX.
// It receives virtual keys (proxy mode) and drives real traffic through our gateway.
func newStoreA() *mockStore {
	return &mockStore{
		code:        "a",
		reportRatio: 0.90,
		quotes: []adapter.QuoteItem{
			{ResourceType: model.ResTypeAnthropicKey, PricingMode: "discount", DiscountPct: 85, ExchangeRate: 6.72, BuyPrice: 5.712, DemandQuota: 100, FilledQuota: 12},
			{ResourceType: model.ResTypeOpenAIKey, PricingMode: "discount", DiscountPct: 60, ExchangeRate: 6.72, BuyPrice: 4.032, DemandQuota: 120, FilledQuota: 20},
			{ResourceType: model.ResTypeGoogleAIKey, PricingMode: "discount", DiscountPct: 65, ExchangeRate: 6.72, BuyPrice: 4.368, DemandQuota: 80, FilledQuota: 8},
			{ResourceType: model.ResTypeOpenRouterKey, PricingMode: "discount", DiscountPct: 75, ExchangeRate: 6.72, BuyPrice: 5.040, DemandQuota: 60, FilledQuota: 5},
			{ResourceType: model.ResTypeVertexADC, PricingMode: "discount", DiscountPct: 55, ExchangeRate: 6.72, BuyPrice: 3.696, DemandQuota: 90, FilledQuota: 14},
			{ResourceType: model.ResTypeAWSBedrock, PricingMode: "discount", DiscountPct: 85, ExchangeRate: 6.72, BuyPrice: 5.712, DemandQuota: 70, FilledQuota: 10},
			{ResourceType: model.ResTypeAzureAI, PricingMode: "discount", DiscountPct: 53, ExchangeRate: 6.72, BuyPrice: 3.562, DemandQuota: 80, FilledQuota: 9},
		},
		channels: make(map[string]*mockChannel),
	}
}

// Store B mimics gm.agentdata.vip + 004.console.gold: Subscription/RT/SK pools priced in CNY/USD.
func newStoreB() *mockStore {
	return &mockStore{
		code:        "b",
		reportRatio: 1.0,
		quotes: []adapter.QuoteItem{
			{ResourceType: model.ResTypeClaudeSK, PricingMode: "cny_per_usd", ExchangeRate: 6.70, BuyPrice: 1.600, DemandQuota: 1720, FilledQuota: 42},
			{ResourceType: model.ResTypeGoogleAGRT, PricingMode: "cny_per_usd", ExchangeRate: 6.72, BuyPrice: 2.550, DemandQuota: 300, FilledQuota: 35},
			{ResourceType: model.ResTypeChatGPTCodexRT, PricingMode: "cny_per_usd", ExchangeRate: 6.72, BuyPrice: 2.280, DemandQuota: 200, FilledQuota: 18},
			{ResourceType: model.ResTypeKiroAccount, PricingMode: "cny_per_usd", ExchangeRate: 6.72, BuyPrice: 2.050, DemandQuota: 150, FilledQuota: 10},
			{ResourceType: model.ResTypeOpenAIKey, PricingMode: "discount", DiscountPct: 58, ExchangeRate: 6.72, BuyPrice: 3.898, DemandQuota: 50, FilledQuota: 6},
			{ResourceType: model.ResTypeAnthropicKey, PricingMode: "discount", DiscountPct: 86, ExchangeRate: 6.72, BuyPrice: 5.779, DemandQuota: 40, FilledQuota: 8},
		},
		channels: make(map[string]*mockChannel),
	}
}

// MountRoutes registers two simulated upstream platforms plus a mock LLM
// provider. selfBaseURL is this server's own base URL, used by upstream A to
// call our reverse-proxy gateway with the virtual keys it received.
func MountRoutes(r *gin.Engine, selfBaseURL string) {
	stores := map[string]*mockStore{
		"a": newStoreA(),
		"b": newStoreB(),
	}
	client := &http.Client{Timeout: 20 * time.Second}

	mountMockLLM(r)

	grp := r.Group("/mock-upstream/:code")
	grp.GET("/quotes", func(c *gin.Context) {
		s, ok := stores[c.Param("code")]
		if !ok {
			c.JSON(http.StatusNotFound, gin.H{"error": "unknown mock upstream"})
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		out := make([]adapter.QuoteItem, len(s.quotes))
		for i, q := range s.quotes {
			if q.PricingMode == "discount" {
				fluct := math.Round((rand.Float64()-0.5)*2*10) / 10
				q.DiscountPct = math.Max(30, math.Round((q.DiscountPct+fluct)*10)/10)
				q.BuyPrice = math.Round((q.DiscountPct/100.0)*q.ExchangeRate*1000) / 1000
			} else {
				fluct := (rand.Float64() - 0.5) * 0.08
				q.BuyPrice = math.Max(1.0, math.Round((q.BuyPrice+fluct)*1000)/1000)
			}
			out[i] = q
		}
		c.JSON(http.StatusOK, gin.H{"quotes": out})
	})

	grp.POST("/channels", func(c *gin.Context) {
		s, ok := stores[c.Param("code")]
		if !ok {
			c.JSON(http.StatusNotFound, gin.H{"error": "unknown mock upstream"})
			return
		}
		var req struct {
			ResourceID       uint    `json:"resource_id"`
			ResourceType     string  `json:"resource_type"`
			Credential       string  `json:"credential"`
			DeclaredQuotaUSD float64 `json:"declared_quota_usd"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.seq++
		chID := fmt.Sprintf("up_%s_ch_%d_%d", s.code, req.ResourceID, s.seq)
		quota := req.DeclaredQuotaUSD
		if quota <= 0 {
			quota = 120
		}
		s.channels[chID] = &mockChannel{
			ChannelID:        chID,
			ResourceType:     req.ResourceType,
			Credential:       req.Credential,
			DeclaredQuotaUSD: quota,
			Status:           model.ResStatusRunning,
			CreatedAt:        time.Now(),
		}
		for i := range s.quotes {
			if s.quotes[i].ResourceType == req.ResourceType && s.quotes[i].FilledQuota < s.quotes[i].DemandQuota {
				s.quotes[i].FilledQuota++
			}
		}
		c.JSON(http.StatusOK, gin.H{
			"channel_id": chID,
			"message":    fmt.Sprintf("mock upstream %s accepted resource #%d", s.code, req.ResourceID),
		})
	})

	grp.GET("/channels/:chID/usage", func(c *gin.Context) {
		s, ok := stores[c.Param("code")]
		if !ok {
			c.JSON(http.StatusNotFound, gin.H{"error": "unknown mock upstream"})
			return
		}
		chID := c.Param("chID")
		s.mu.Lock()
		ch, exists := s.channels[chID]
		if !exists {
			// Channel lost after a restart: recreate without credential.
			ch = &mockChannel{ChannelID: chID, DeclaredQuotaUSD: 150, Status: model.ResStatusRunning, CreatedAt: time.Now()}
			s.channels[chID] = ch
		}
		status := ch.Status
		cred := ch.Credential
		resType := ch.ResourceType
		s.mu.Unlock()

		if status == model.ResStatusRunning {
			var consumed float64
			if strings.HasPrefix(cred, "sk-relay-") && selfBaseURL != "" {
				// Proxy mode: really consume through our gateway with the
				// virtual key, then report (possibly under-reported) cost.
				consumed = driveGatewayTraffic(client, selfBaseURL, cred, resType) * s.reportRatio
			} else {
				consumed = 2.0 + rand.Float64()*6.5
			}
			s.mu.Lock()
			ch.TotalConsumedUSD = math.Round((ch.TotalConsumedUSD+consumed)*1e6) / 1e6
			if ch.TotalConsumedUSD >= ch.DeclaredQuotaUSD {
				ch.TotalConsumedUSD = ch.DeclaredQuotaUSD
				ch.Status = model.ResStatusExhausted
			}
			s.mu.Unlock()
		}

		s.mu.Lock()
		snap := adapter.UsageSnapshot{
			ChannelID:        ch.ChannelID,
			TotalConsumedUSD: ch.TotalConsumedUSD,
			Status:           ch.Status,
			Message:          "ok",
		}
		s.mu.Unlock()
		c.JSON(http.StatusOK, snap)
	})

	grp.DELETE("/channels/:chID", func(c *gin.Context) {
		s, ok := stores[c.Param("code")]
		if !ok {
			c.JSON(http.StatusNotFound, gin.H{"error": "unknown mock upstream"})
			return
		}
		s.mu.Lock()
		if ch, exists := s.channels[c.Param("chID")]; exists {
			ch.Status = model.ResStatusRetired
		}
		s.mu.Unlock()
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
}

// driveGatewayTraffic sends one request through our /v1 gateway using the
// virtual key and returns the cost the upstream computes from returned usage.
func driveGatewayTraffic(client *http.Client, selfBaseURL, virtualKey, resType string) float64 {
	isClaude := resType == model.ResTypeAnthropicKey || resType == model.ResTypeClaudeSK
	path := "/v1/chat/completions"
	modelName := "gpt-4o"
	if isClaude {
		path = "/v1/messages"
		modelName = "claude-sonnet-4-5"
	}
	body, _ := json.Marshal(map[string]any{
		"model":    modelName,
		"messages": []map[string]string{{"role": "user", "content": "ping from mock upstream"}},
	})
	req, err := http.NewRequest(http.MethodPost, strings.TrimRight(selfBaseURL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return 0
	}
	req.Header.Set("Content-Type", "application/json")
	if isClaude {
		req.Header.Set("x-api-key", virtualKey)
	} else {
		req.Header.Set("Authorization", "Bearer "+virtualKey)
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0
	}
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var parsed struct {
		Usage struct {
			PromptTokens     float64 `json:"prompt_tokens"`
			CompletionTokens float64 `json:"completion_tokens"`
			InputTokens      float64 `json:"input_tokens"`
			OutputTokens     float64 `json:"output_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(data, &parsed) != nil {
		return 0
	}
	in := parsed.Usage.PromptTokens + parsed.Usage.InputTokens
	out := parsed.Usage.CompletionTokens + parsed.Usage.OutputTokens
	if isClaude {
		return (in*3.0 + out*15.0) / 1e6
	}
	return (in*2.5 + out*10.0) / 1e6
}

// mountMockLLM serves OpenAI- and Anthropic-compatible endpoints that return
// realistic usage blocks, so the gateway can be exercised without real keys.
func mountMockLLM(r *gin.Engine) {
	handler := func(provider string) gin.HandlerFunc {
		return func(c *gin.Context) {
			if c.GetHeader("Authorization") == "" && c.GetHeader("x-api-key") == "" {
				c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"message": "missing api key"}})
				return
			}
			var req struct {
				Model  string `json:"model"`
				Stream bool   `json:"stream"`
			}
			_ = c.ShouldBindJSON(&req)
			in := int64(150000 + rand.Intn(350000))
			out := int64(30000 + rand.Intn(90000))

			if req.Stream {
				c.Header("Content-Type", "text/event-stream")
				c.Status(http.StatusOK)
				w := c.Writer
				if provider == "anthropic" {
					fmt.Fprintf(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"model\":%q,\"usage\":{\"input_tokens\":%d,\"output_tokens\":1}}}\n\n", req.Model, in)
					fmt.Fprint(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"pong\"}}\n\n")
					fmt.Fprintf(w, "event: message_delta\ndata: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":%d}}\n\n", out)
				} else {
					fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"pong\"}}]}\n\n")
					fmt.Fprintf(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":%d,\"completion_tokens\":%d}}\n\n", in, out)
					fmt.Fprint(w, "data: [DONE]\n\n")
				}
				return
			}
			if provider == "anthropic" {
				c.JSON(http.StatusOK, gin.H{
					"id": fmt.Sprintf("msg_mock_%d", time.Now().UnixNano()), "type": "message", "model": req.Model,
					"content": []gin.H{{"type": "text", "text": "pong"}},
					"usage":   gin.H{"input_tokens": in, "output_tokens": out},
				})
				return
			}
			c.JSON(http.StatusOK, gin.H{
				"id": fmt.Sprintf("chatcmpl_mock_%d", time.Now().UnixNano()), "object": "chat.completion", "model": req.Model,
				"choices": []gin.H{{"index": 0, "message": gin.H{"role": "assistant", "content": "pong"}, "finish_reason": "stop"}},
				"usage":   gin.H{"prompt_tokens": in, "completion_tokens": out, "total_tokens": in + out},
			})
		}
	}
	r.POST("/mock-llm/v1/chat/completions", handler("openai"))
	r.POST("/mock-llm/v1/responses", handler("openai"))
	r.POST("/mock-llm/v1/messages", handler("anthropic"))
}
