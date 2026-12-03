package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"ai-relay-platform/internal/model"
)

type NewAPIAdapter struct {
	client *http.Client
}

func NewNewAPIAdapter() *NewAPIAdapter {
	return &NewAPIAdapter{client: &http.Client{Timeout: 10 * time.Second}}
}

func (a *NewAPIAdapter) FetchQuotes(ctx context.Context, up *model.Upstream, cred string) ([]QuoteItem, error) {
	return nil, nil
}

func (a *NewAPIAdapter) PushResource(ctx context.Context, up *model.Upstream, cred string, pushReq PushRequest) (*PushResult, error) {
	channelType := 1
	models := "gpt-4o,gpt-5,o3-mini"
	switch pushReq.ResourceType {
	case model.ResTypeAnthropicKey, model.ResTypeClaudeSK:
		channelType = 14
		models = "claude-sonnet-4-5,claude-opus-4-6,claude-fable-5-2"
	case model.ResTypeGoogleAIKey, model.ResTypeVertexADC, model.ResTypeGoogleAGRT:
		channelType = 24
		models = "gemini-3-flash,gemini-4-neon"
	}

	payload := map[string]any{
		"name":   fmt.Sprintf("relay_res_%d", pushReq.ResourceID),
		"type":   channelType,
		"key":    pushReq.CredentialToPush,
		"models": models,
		"group":  "default",
	}
	body, _ := json.Marshal(payload)
	url := strings.TrimRight(up.Endpoint, "/") + "/api/channel/"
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
		return nil, fmt.Errorf("new-api push failed with status %d", resp.StatusCode)
	}
	return &PushResult{
		ChannelID: fmt.Sprintf("newapi_%d", pushReq.ResourceID),
		Message:   "pushed to New-API channel",
	}, nil
}

func (a *NewAPIAdapter) PullUsage(ctx context.Context, up *model.Upstream, cred string, channelID string) (*UsageSnapshot, error) {
	endpoint := strings.TrimRight(up.Endpoint, "/") + "/api/channel/" + url.PathEscape(channelID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if strings.TrimSpace(cred) != "" {
		req.Header.Set("Authorization", "Bearer "+cred)
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("new-api usage query http %d", resp.StatusCode)
	}
	var raw map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, err
	}
	payload := raw
	if inner, ok := raw["data"].(map[string]any); ok {
		payload = inner
	}
	usedQuota, _ := metricNumber(payload, "used_quota")
	statusStr := metricString(payload, "status")
	message := metricString(payload, "message")
	deleted, _ := payload["deleted"].(bool)
	enabledVal, hasEnabled := payload["enabled"].(bool)
	if !hasEnabled {
		if stInt, ok := metricNumber(payload, "status"); ok && stInt > 1 {
			statusStr = "disabled"
		}
	}

	status := model.ResStatusRunning
	switch strings.ToLower(statusStr) {
	case "banned", "invalid", "forbidden", "disabled":
		status = model.ResStatusBanned
	case "exhausted":
		status = model.ResStatusExhausted
	case "cooldown", "rate_limited":
		status = model.ResStatusCooldown
	}
	if deleted || (hasEnabled && !enabledVal) {
		status = model.ResStatusRetired
	}
	if message == "" {
		message = "synced from New-API channel used_quota"
	}
	return &UsageSnapshot{
		ChannelID:        channelID,
		TotalConsumedUSD: usedQuota / 500000.0,
		Status:           status,
		Message:          message,
	}, nil
}

func (a *NewAPIAdapter) RecallResource(ctx context.Context, up *model.Upstream, cred string, channelID string) error {
	url := strings.TrimRight(up.Endpoint, "/") + "/api/channel/" + channelID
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
