package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"ai-relay-platform/internal/model"
)

// MockHTTPAdapter talks over real HTTP to any upstream exposing standard relay protocol
// (used by our built-in mock upstreams A and B, and adaptable to custom upstreams).
type MockHTTPAdapter struct {
	client *http.Client
}

func NewMockHTTPAdapter() *MockHTTPAdapter {
	return &MockHTTPAdapter{
		client: &http.Client{Timeout: 8 * time.Second},
	}
}

func (a *MockHTTPAdapter) FetchQuotes(ctx context.Context, up *model.Upstream, cred string) ([]QuoteItem, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, up.Endpoint+"/quotes", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+cred)

	resp, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("upstream quotes http %d", resp.StatusCode)
	}
	var payload struct {
		Quotes []QuoteItem `json:"quotes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}
	return payload.Quotes, nil
}

func (a *MockHTTPAdapter) PushResource(ctx context.Context, up *model.Upstream, cred string, pushReq PushRequest) (*PushResult, error) {
	body, _ := json.Marshal(map[string]any{
		"resource_id":        pushReq.ResourceID,
		"resource_type":      pushReq.ResourceType,
		"category":           pushReq.Category,
		"credential":         pushReq.CredentialToPush,
		"declared_quota_usd": pushReq.DeclaredQuotaUSD,
		"tier":               pushReq.Tier,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, up.Endpoint+"/channels", bytes.NewReader(body))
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
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("upstream push http %d", resp.StatusCode)
	}
	var res struct {
		ChannelID string `json:"channel_id"`
		Message   string `json:"message"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, err
	}
	return &PushResult{ChannelID: res.ChannelID, Message: res.Message}, nil
}

func (a *MockHTTPAdapter) PullUsage(ctx context.Context, up *model.Upstream, cred string, channelID string) (*UsageSnapshot, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/channels/%s/usage", up.Endpoint, channelID), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+cred)

	resp, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("upstream usage http %d", resp.StatusCode)
	}
	var snap UsageSnapshot
	if err := json.NewDecoder(resp.Body).Decode(&snap); err != nil {
		return nil, err
	}
	return &snap, nil
}

func (a *MockHTTPAdapter) RecallResource(ctx context.Context, up *model.Upstream, cred string, channelID string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, fmt.Sprintf("%s/channels/%s", up.Endpoint, channelID), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+cred)
	resp, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return nil
}
