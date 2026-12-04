package adapter

import (
	"context"
	"fmt"

	"ai-relay-platform/internal/model"
)

type QuoteItem struct {
	ResourceType string  `json:"resource_type"`
	PricingMode  string  `json:"pricing_mode"`  // discount | cny_per_usd
	DiscountPct  float64 `json:"discount_pct"`  // e.g. 85.0
	ExchangeRate float64 `json:"exchange_rate"` // e.g. 6.72
	BuyPrice     float64 `json:"buy_price"`     // Effective CNY per $1 USD
	DemandQuota  int     `json:"demand_quota"`
	FilledQuota  int     `json:"filled_quota"`
}

type PushRequest struct {
	ResourceID       uint
	ResourceType     string
	Category         string
	CredentialToPush string
	// CredentialFileName/ContentType are used by supplier APIs that accept
	// JSON, TXT or ZIP imports. They are optional for normal token imports.
	CredentialFileName    string
	CredentialContentType string
	DeclaredQuotaUSD      float64
	Tier                  string
	TPM                   int
	RPM                   int
	Concurrency           int
	AccountMode           string
	ProxyType             string
	ProxyRegion           string
	ProxyURL              string
	UpstreamMethod        string
	DiscountPct           float64
	Remark                string
}

type PushResult struct {
	ChannelID string
	Message   string
}

type UsageSnapshot struct {
	ChannelID        string  `json:"channel_id"`
	TotalConsumedUSD float64 `json:"total_consumed_usd"`
	Status           string  `json:"status"` // running | cooldown | exhausted | banned | retired
	Message          string  `json:"message"`
}

type UpstreamAdapter interface {
	FetchQuotes(ctx context.Context, up *model.Upstream, cred string) ([]QuoteItem, error)
	PushResource(ctx context.Context, up *model.Upstream, cred string, req PushRequest) (*PushResult, error)
	PullUsage(ctx context.Context, up *model.Upstream, cred string, channelID string) (*UsageSnapshot, error)
	RecallResource(ctx context.Context, up *model.Upstream, cred string, channelID string) error
}

type Registry struct {
	adapters map[string]UpstreamAdapter
}

func NewRegistry() *Registry {
	return &Registry{
		adapters: map[string]UpstreamAdapter{
			model.AdapterMockHTTP:    NewMockHTTPAdapter(),
			model.AdapterNewAPI:      NewNewAPIAdapter(),
			model.AdapterLocalProxy:  NewLocalProxyAdapter(),
			model.AdapterLK999:       NewLK999Adapter(),
			model.AdapterG1Supplier:  NewG1SupplierAdapter(),
			model.AdapterStarcalc004: NewStarcalc004Adapter(),
		},
	}
}

func (r *Registry) Get(adapterType string) (UpstreamAdapter, error) {
	a, ok := r.adapters[adapterType]
	if !ok {
		return nil, fmt.Errorf("unsupported upstream adapter: %s", adapterType)
	}
	return a, nil
}
