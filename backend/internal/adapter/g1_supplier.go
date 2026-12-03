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

// G1SupplierAdapter connects to gm.agentdata.vip official Supplier Open API (/api/supplier, Bearer yfp_...).
// Supports Google Antigravity (AG) RT, ChatGPT Codex RT, and Kiro credentials with exclusive proxy binding.
type G1SupplierAdapter struct {
	client *http.Client
}

func NewG1SupplierAdapter() *G1SupplierAdapter {
	return &G1SupplierAdapter{client: &http.Client{Timeout: 12 * time.Second}}
}

func (a *G1SupplierAdapter) FetchQuotes(ctx context.Context, up *model.Upstream, cred string) ([]QuoteItem, error) {
	return nil, nil
}

func (a *G1SupplierAdapter) PushResource(ctx context.Context, up *model.Upstream, cred string, pushReq PushRequest) (*PushResult, error) {
	method := pushReq.UpstreamMethod
	if method == "" {
		method = "direct"
	}
	payload := map[string]any{
		"refresh_tokens":  []string{pushReq.CredentialToPush},
		"on_conflict":     "update",
		"upstream_method": method,
	}
	if pushReq.ProxyURL != "" {
		payload["proxies"] = []string{pushReq.ProxyURL}
	}
	body, _ := json.Marshal(payload)
	url := strings.TrimRight(up.Endpoint, "/") + "/api/supplier/import/refresh-tokens"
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
		return nil, fmt.Errorf("g1 import rt failed http %d", resp.StatusCode)
	}
	var res struct {
		AccountID string `json:"account_id"`
		Message   string `json:"message"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&res)
	chID := res.AccountID
	if chID == "" {
		chID = fmt.Sprintf("g1_%d", pushReq.ResourceID)
	}
	return &PushResult{ChannelID: chID, Message: "imported via G1 Supplier Open API"}, nil
}

func (a *G1SupplierAdapter) PullUsage(ctx context.Context, up *model.Upstream, cred string, channelID string) (*UsageSnapshot, error) {
	url := fmt.Sprintf("%s/api/supplier/accounts/%s/usage?range=30d", strings.TrimRight(up.Endpoint, "/"), channelID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+cred)
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("g1 usage query http %d", resp.StatusCode)
	}
	var res struct {
		TotalCredits float64 `json:"total_credits"`
		Status       string  `json:"status"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&res)
	status := model.ResStatusRunning
	if res.Status == "invalid" || res.Status == "forbidden" {
		status = model.ResStatusBanned
	} else if res.Status == "disabled" {
		status = model.ResStatusRetired
	}
	return &UsageSnapshot{
		ChannelID:        channelID,
		TotalConsumedUSD: res.TotalCredits,
		Status:           status,
		Message:          "polled from G1 supplier usage API",
	}, nil
}

func (a *G1SupplierAdapter) RecallResource(ctx context.Context, up *model.Upstream, cred string, channelID string) error {
	url := fmt.Sprintf("%s/api/supplier/accounts/%s", strings.TrimRight(up.Endpoint, "/"), channelID)
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, url, nil)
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
