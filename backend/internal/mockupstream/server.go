package mockupstream

import (
	"fmt"
	"math"
	"math/rand"
	"net/http"
	"sync"
	"time"

	"ai-relay-platform/internal/adapter"
	"ai-relay-platform/internal/model"

	"github.com/gin-gonic/gin"
)

type mockChannel struct {
	ChannelID        string
	ResourceType     string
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
}

// Store A mimics token.lk999.ai: API Keys & Cloud IAM with % discount @ 6.72 FX
func newStoreA() *mockStore {
	return &mockStore{
		code: "a",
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

// Store B mimics gm.agentdata.vip + 004.console.gold: Subscription/RT/SK pools priced in CNY/USD
func newStoreB() *mockStore {
	return &mockStore{
		code: "b",
		quotes: []adapter.QuoteItem{
			{ResourceType: model.ResTypeClaudeSK, PricingMode: "cny_per_usd", DiscountPct: 0, ExchangeRate: 6.70, BuyPrice: 1.600, DemandQuota: 1720, FilledQuota: 42},
			{ResourceType: model.ResTypeGoogleAGRT, PricingMode: "cny_per_usd", DiscountPct: 0, ExchangeRate: 6.72, BuyPrice: 2.550, DemandQuota: 300, FilledQuota: 35},
			{ResourceType: model.ResTypeChatGPTCodexRT, PricingMode: "cny_per_usd", DiscountPct: 0, ExchangeRate: 6.72, BuyPrice: 2.280, DemandQuota: 200, FilledQuota: 18},
			{ResourceType: model.ResTypeKiroAccount, PricingMode: "cny_per_usd", DiscountPct: 0, ExchangeRate: 6.72, BuyPrice: 2.050, DemandQuota: 150, FilledQuota: 10},
			{ResourceType: model.ResTypeOpenAIKey, PricingMode: "discount", DiscountPct: 58, ExchangeRate: 6.72, BuyPrice: 3.898, DemandQuota: 50, FilledQuota: 6},
			{ResourceType: model.ResTypeAnthropicKey, PricingMode: "discount", DiscountPct: 86, ExchangeRate: 6.72, BuyPrice: 5.779, DemandQuota: 40, FilledQuota: 8},
		},
		channels: make(map[string]*mockChannel),
	}
}

func MountRoutes(r *gin.Engine) {
	stores := map[string]*mockStore{
		"a": newStoreA(),
		"b": newStoreB(),
	}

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
			DeclaredQuotaUSD: quota,
			TotalConsumedUSD: 0,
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
		defer s.mu.Unlock()
		ch, exists := s.channels[chID]
		if !exists {
			ch = &mockChannel{
				ChannelID:        chID,
				DeclaredQuotaUSD: 150,
				TotalConsumedUSD: 0,
				Status:           model.ResStatusRunning,
				CreatedAt:        time.Now(),
			}
			s.channels[chID] = ch
		}
		if ch.Status == model.ResStatusRunning {
			step := math.Round((2.0+rand.Float64()*6.5)*100) / 100
			ch.TotalConsumedUSD = math.Round((ch.TotalConsumedUSD+step)*100) / 100
			if ch.TotalConsumedUSD >= ch.DeclaredQuotaUSD {
				ch.TotalConsumedUSD = ch.DeclaredQuotaUSD
				ch.Status = model.ResStatusExhausted
			}
		}
		c.JSON(http.StatusOK, adapter.UsageSnapshot{
			ChannelID:        ch.ChannelID,
			TotalConsumedUSD: ch.TotalConsumedUSD,
			Status:           ch.Status,
			Message:          "ok",
		})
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
