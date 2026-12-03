package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ai-relay-platform/internal/model"
)

// LK999Adapter connects to token.lk999.ai official OpenAPI (/api/v1/openapi).
// Supports API Keys (OpenAI/Anthropic/Google AI Studio/OpenRouter) and Cloud IAM (Vertex/Bedrock/Azure).
type LK999Adapter struct {
	client *http.Client
}

func NewLK999Adapter() *LK999Adapter {
	return &LK999Adapter{client: &http.Client{Timeout: 12 * time.Second}}
}

func (a *LK999Adapter) FetchQuotes(ctx context.Context, up *model.Upstream, cred string) ([]QuoteItem, error) {
	// OpenAPI does not expose price-list directly; prices are synced via portal or admin config.
	return nil, nil
}

func (a *LK999Adapter) PushResource(ctx context.Context, up *model.Upstream, cred string, pushReq PushRequest) (*PushResult, error) {
	provider := mapToLK999Provider(pushReq.ResourceType)
	if provider == "" {
		return nil, fmt.Errorf("lk999 openapi does not support resource type %s", pushReq.ResourceType)
	}
	accType := 0
	if pushReq.AccountMode == "fast" {
		accType = 1
	}
	payload := map[string]any{
		"provider":     provider,
		"api_key":      pushReq.CredentialToPush,
		"proxy_type":   pushReq.ProxyType,
		"proxy_region": pushReq.ProxyRegion,
		"tpm":          pushReq.TPM,
		"rpm":          pushReq.RPM,
		"account_type": accType,
		"discount":     pushReq.DiscountPct,
		"remark":       fmt.Sprintf("relay#%d %s", pushReq.ResourceID, pushReq.Remark),
	}
	if pushReq.ProxyType == "bind_custom" && pushReq.ProxyURL != "" {
		payload["proxy_url"] = pushReq.ProxyURL
	}
	body, _ := json.Marshal(payload)
	url := strings.TrimRight(up.Endpoint, "/") + "/api/v1/openapi/accounts"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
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
	if resp.StatusCode == http.StatusConflict {
		return nil, fmt.Errorf("lk999 duplicate active key (409)")
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("lk999 push failed http %d", resp.StatusCode)
	}
	var res struct {
		ID     any    `json:"id"`
		Status string `json:"status"`
		Msg    string `json:"msg"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, err
	}
	return &PushResult{
		ChannelID: fmt.Sprintf("%v", res.ID),
		Message:   res.Msg,
	}, nil
}

func (a *LK999Adapter) PullUsage(ctx context.Context, up *model.Upstream, cred string, channelID string) (*UsageSnapshot, error) {
	idInt, _ := strconv.Atoi(channelID)
	now := time.Now()
	startDs := now.AddDate(0, 0, -60).Format("2006-01-02")
	endDs := now.Format("2006-01-02")

	payload := map[string]any{
		"account_ids": []int{idInt},
		"start_ds":    startDs,
		"end_ds":      endDs,
	}
	body, _ := json.Marshal(payload)
	url := strings.TrimRight(up.Endpoint, "/") + "/api/v1/openapi/bill/query"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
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
		return nil, fmt.Errorf("lk999 bill query http %d", resp.StatusCode)
	}
	var res struct {
		Accounts []struct {
			Cost float64 `json:"cost"`
		} `json:"accounts"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, err
	}
	var total float64
	for _, acc := range res.Accounts {
		total += acc.Cost
	}
	return &UsageSnapshot{
		ChannelID:        channelID,
		TotalConsumedUSD: total,
		Status:           model.ResStatusRunning,
		Message:          "synced from lk999 offline bill",
	}, nil
}

func (a *LK999Adapter) RecallResource(ctx context.Context, up *model.Upstream, cred string, channelID string) error {
	// lk999 OpenAPI does not expose delete; mark locally retired.
	return nil
}

func mapToLK999Provider(rt string) string {
	switch rt {
	case model.ResTypeOpenAIKey:
		return "openai"
	case model.ResTypeAnthropicKey:
		return "anthropic"
	case model.ResTypeGoogleAIKey:
		return "google-ai-studio"
	case model.ResTypeOpenRouterKey:
		return "openrouter"
	case model.ResTypeVertexADC:
		return "google"
	case model.ResTypeAWSBedrock:
		return "aws_third"
	case model.ResTypeAzureAI:
		return "azure_openai"
	default:
		return ""
	}
}
