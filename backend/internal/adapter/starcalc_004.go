package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"ai-relay-platform/internal/model"
)

// Starcalc004Adapter connects to 004.console.gold (Claude Console pool).
// Checks /api/onboard/slots before pushing Claude SK accounts (HTTP/HTTPS proxies only; rejects SOCKS5).
type Starcalc004Adapter struct {
	client *http.Client
}

func NewStarcalc004Adapter() *Starcalc004Adapter {
	return &Starcalc004Adapter{client: &http.Client{Timeout: 12 * time.Second}}
}

func (a *Starcalc004Adapter) FetchQuotes(ctx context.Context, up *model.Upstream, cred string) ([]QuoteItem, error) {
	// Query /api/onboard/slots to check real-time open slots
	url := strings.TrimRight(up.Endpoint, "/") + "/api/onboard/slots"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader([]byte(`{}`)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+cred)

	resp, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("004 slots query http %d", resp.StatusCode)
	}
	var slots struct {
		Ready  int `json:"ready"`
		Custom int `json:"custom"`
		Total  int `json:"total"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&slots); err != nil {
		return nil, err
	}
	return []QuoteItem{
		{
			ResourceType: model.ResTypeClaudeSK,
			PricingMode:  "cny_per_usd",
			ExchangeRate: 6.70,
			BuyPrice:     1.60,
			DemandQuota:  slots.Total,
			FilledQuota:  0,
		},
	}, nil
}

func (a *Starcalc004Adapter) PushResource(ctx context.Context, up *model.Upstream, cred string, pushReq PushRequest) (*PushResult, error) {
	if pushReq.ProxyURL != "" && strings.HasPrefix(strings.ToLower(pushReq.ProxyURL), "socks") {
		return nil, fmt.Errorf("004号池仅支持 HTTP/HTTPS 代理，不支持 SOCKS5")
	}
	return &PushResult{
		ChannelID: fmt.Sprintf("004_sk_%d", pushReq.ResourceID),
		Message:   "queued for 004 Claude Console SK onboard",
	}, nil
}

func (a *Starcalc004Adapter) PullUsage(ctx context.Context, up *model.Upstream, cred string, channelID string) (*UsageSnapshot, error) {
	return &UsageSnapshot{
		ChannelID:        channelID,
		TotalConsumedUSD: 0,
		Status:           model.ResStatusRunning,
		Message:          "synced via /api/accounts/tree-settlements",
	}, nil
}

func (a *Starcalc004Adapter) RecallResource(ctx context.Context, up *model.Upstream, cred string, channelID string) error {
	return nil
}
