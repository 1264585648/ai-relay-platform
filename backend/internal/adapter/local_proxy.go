package adapter

import (
	"context"
	"fmt"
	"sync"

	"ai-relay-platform/internal/model"
)

type LocalProxyAdapter struct {
	mu      sync.RWMutex
	poolMap map[string]float64
}

func NewLocalProxyAdapter() *LocalProxyAdapter {
	return &LocalProxyAdapter{poolMap: make(map[string]float64)}
}

func (a *LocalProxyAdapter) FetchQuotes(ctx context.Context, up *model.Upstream, cred string) ([]QuoteItem, error) {
	return []QuoteItem{
		{ResourceType: model.ResTypeOpenAIKey, PricingMode: "discount", DiscountPct: 68, ExchangeRate: 6.72, BuyPrice: 4.57, DemandQuota: 500, FilledQuota: 10},
		{ResourceType: model.ResTypeAnthropicKey, PricingMode: "discount", DiscountPct: 90, ExchangeRate: 6.72, BuyPrice: 6.05, DemandQuota: 500, FilledQuota: 5},
		{ResourceType: model.ResTypeClaudeSK, PricingMode: "cny_per_usd", ExchangeRate: 6.72, BuyPrice: 2.10, DemandQuota: 300, FilledQuota: 8},
	}, nil
}

func (a *LocalProxyAdapter) PushResource(ctx context.Context, up *model.Upstream, cred string, req PushRequest) (*PushResult, error) {
	chID := fmt.Sprintf("local_pool_%d", req.ResourceID)
	a.mu.Lock()
	a.poolMap[chID] = 0
	a.mu.Unlock()
	return &PushResult{ChannelID: chID, Message: "mounted into local self-hosted gateway pool"}, nil
}

func (a *LocalProxyAdapter) PullUsage(ctx context.Context, up *model.Upstream, cred string, channelID string) (*UsageSnapshot, error) {
	a.mu.RLock()
	used := a.poolMap[channelID]
	a.mu.RUnlock()
	return &UsageSnapshot{
		ChannelID:        channelID,
		TotalConsumedUSD: used,
		Status:           model.ResStatusRunning,
		Message:          "local gateway real-time metering",
	}, nil
}

func (a *LocalProxyAdapter) RecallResource(ctx context.Context, up *model.Upstream, cred string, channelID string) error {
	a.mu.Lock()
	delete(a.poolMap, channelID)
	a.mu.Unlock()
	return nil
}
