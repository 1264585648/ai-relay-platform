package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ai-relay-platform/internal/model"
)

// LK999Adapter connects to token.lk999.ai official OpenAPI (/api/v1/openapi).
// It supports API keys and the cloud IAM envelopes used by Vertex, Bedrock and
// Azure. Credentials are decoded only to construct the upstream request body.
type LK999Adapter struct {
	client *http.Client
}

func NewLK999Adapter() *LK999Adapter {
	return &LK999Adapter{client: &http.Client{Timeout: 12 * time.Second}}
}

func (a *LK999Adapter) FetchQuotes(ctx context.Context, up *model.Upstream, cred string) ([]QuoteItem, error) {
	// OpenAPI does not expose a public price-list endpoint. Prices are synced
	// through the portal or an administrator-managed quote configuration.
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
		"proxy_type":   pushReq.ProxyType,
		"proxy_region": pushReq.ProxyRegion,
		"tpm":          pushReq.TPM,
		"rpm":          pushReq.RPM,
		"account_type": accType,
		"discount":     pushReq.DiscountPct,
		"remark":       fmt.Sprintf("relay#%d %s", pushReq.ResourceID, pushReq.Remark),
	}
	addLK999Credential(payload, pushReq.ResourceType, pushReq.CredentialToPush)
	if pushReq.ProxyType == "bind_custom" && pushReq.ProxyURL != "" {
		payload["proxy_url"] = pushReq.ProxyURL
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	url := strings.TrimRight(up.Endpoint, "/") + "/api/v1/openapi/accounts"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	setBearer(req, cred)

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
		ID      any    `json:"id"`
		Status  string `json:"status"`
		Msg     string `json:"msg"`
		Message string `json:"message"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, err
	}
	message := res.Msg
	if message == "" {
		message = res.Message
	}
	return &PushResult{ChannelID: fmt.Sprintf("%v", res.ID), Message: message}, nil
}

func (a *LK999Adapter) PullUsage(ctx context.Context, up *model.Upstream, cred string, channelID string) (*UsageSnapshot, error) {
	if snapshot, ok, err := a.queryMetrics(ctx, up, cred, channelID); err == nil && ok {
		return snapshot, nil
	}

	idInt, err := strconv.Atoi(channelID)
	if err != nil {
		return nil, fmt.Errorf("invalid lk999 account id %q", channelID)
	}
	now := time.Now()
	payload := map[string]any{
		"account_ids": []int{idInt},
		"start_ds":    now.AddDate(0, 0, -60).Format("2006-01-02"),
		"end_ds":      now.Format("2006-01-02"),
	}
	body, _ := json.Marshal(payload)
	url := strings.TrimRight(up.Endpoint, "/") + "/api/v1/openapi/bill/query"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	setBearer(req, cred)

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
	return &UsageSnapshot{ChannelID: channelID, TotalConsumedUSD: total, Status: model.ResStatusRunning, Message: "synced from lk999 offline bill"}, nil
}

func (a *LK999Adapter) queryMetrics(ctx context.Context, up *model.Upstream, cred, channelID string) (*UsageSnapshot, bool, error) {
	payload := map[string]any{
		"account_ids": []string{channelID},
		"metrics":     []string{"usage", "cost", "status"},
	}
	body, _ := json.Marshal(payload)
	url := strings.TrimRight(up.Endpoint, "/") + "/api/v1/openapi/metrics/query"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("Content-Type", "application/json")
	setBearer(req, cred)
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed {
		return nil, false, nil
	}
	if resp.StatusCode >= 300 {
		return nil, false, fmt.Errorf("lk999 metrics query http %d", resp.StatusCode)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, false, err
	}
	snapshot, ok := parseLK999Metrics(data, channelID)
	return snapshot, ok, nil
}

func parseLK999Metrics(data []byte, channelID string) (*UsageSnapshot, bool) {
	var root any
	if json.Unmarshal(data, &root) != nil {
		return nil, false
	}
	obj, ok := findMetricObject(root, channelID)
	if !ok {
		if top, ok := root.(map[string]any); ok {
			obj = top
		} else {
			return nil, false
		}
	}
	total, found := metricNumber(obj, "total_consumed_usd", "total_usage_usd", "total_cost_usd", "total_cost", "cost", "usage", "used")
	status := normalizeLK999Status(metricString(obj, "status", "state", "account_status"))
	message := metricString(obj, "message", "msg", "detail")
	if !found && status == "" {
		return nil, false
	}
	if status == "" {
		status = model.ResStatusRunning
	}
	return &UsageSnapshot{ChannelID: channelID, TotalConsumedUSD: total, Status: status, Message: message}, true
}

func findMetricObject(value any, channelID string) (map[string]any, bool) {
	switch v := value.(type) {
	case map[string]any:
		id := metricString(v, "account_id", "id", "channel_id")
		if id == channelID || (id == "" && hasMetricKey(v)) {
			return v, true
		}
		for _, child := range v {
			if obj, ok := findMetricObject(child, channelID); ok {
				return obj, true
			}
		}
	case []any:
		for _, child := range v {
			if obj, ok := findMetricObject(child, channelID); ok {
				return obj, true
			}
		}
	}
	return nil, false
}

func hasMetricKey(obj map[string]any) bool {
	for _, key := range []string{"total_consumed_usd", "total_usage_usd", "total_cost_usd", "total_cost", "cost", "usage", "status", "state"} {
		if _, ok := obj[key]; ok {
			return true
		}
	}
	return false
}

func metricString(obj map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := obj[key]; ok {
			if str, ok := value.(string); ok {
				return strings.TrimSpace(str)
			}
			if value != nil {
				return fmt.Sprint(value)
			}
		}
	}
	return ""
}

func metricNumber(obj map[string]any, keys ...string) (float64, bool) {
	for _, key := range keys {
		if value, ok := obj[key]; ok {
			switch n := value.(type) {
			case float64:
				return n, true
			case json.Number:
				if parsed, err := n.Float64(); err == nil {
					return parsed, true
				}
			case string:
				if parsed, err := strconv.ParseFloat(strings.TrimSpace(n), 64); err == nil {
					return parsed, true
				}
			}
		}
	}
	return 0, false
}

func normalizeLK999Status(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "banned", "ban", "forbidden", "invalid", "blocked":
		return model.ResStatusBanned
	case "disabled", "retired", "deleted":
		return model.ResStatusRetired
	case "exhausted", "quota_exhausted":
		return model.ResStatusExhausted
	case "cooldown", "rate_limited":
		return model.ResStatusCooldown
	case "running", "active", "ok", "":
		return model.ResStatusRunning
	default:
		return status
	}
}

func addLK999Credential(payload map[string]any, resourceType, raw string) {
	obj, isObject := decodeCredentialObject(raw)
	switch resourceType {
	case model.ResTypeVertexADC:
		adc, ok := credentialObject(obj, "adc_config", "credentials", "service_account")
		if !ok && isObject {
			adc = obj
		}
		if len(adc) > 0 {
			payload["adc_config"] = adc
		}
		if region := credentialString(obj, "region", "google_region", "location"); region != "" {
			payload["region"] = region
		}
	case model.ResTypeAWSBedrock:
		for key, aliases := range map[string][]string{
			"arn":             {"arn", "role_arn", "iam_arn"},
			"aksk":            {"aksk", "access_key", "access_key_id"},
			"aws_region":      {"aws_region", "region"},
			"aws_project_id":  {"aws_project_id", "project_id", "account_id"},
			"api_secret":      {"api_secret", "secret_access_key", "secret"},
		} {
			if value := credentialString(obj, aliases...); value != "" {
				payload[key] = value
			}
		}
		if value, ok := obj["aksk"].(map[string]any); ok {
			payload["aksk"] = value
		}
	case model.ResTypeAzureAI:
		adc, ok := credentialObject(obj, "adc_config")
		if !ok && isObject {
			adc = obj
		}
		if len(adc) > 0 {
			payload["adc_config"] = adc
			if url := credentialString(adc, "url", "endpoint", "base_url"); url != "" {
				payload["url"] = url
			}
		}
	default:
		payload["api_key"] = raw
	}
	if _, ok := payload["api_key"]; !ok && resourceType != model.ResTypeVertexADC && resourceType != model.ResTypeAWSBedrock && resourceType != model.ResTypeAzureAI {
		payload["api_key"] = raw
	}
}

func setBearer(req *http.Request, cred string) {
	if strings.TrimSpace(cred) != "" {
		req.Header.Set("Authorization", "Bearer "+cred)
	}
}

func (a *LK999Adapter) RecallResource(ctx context.Context, up *model.Upstream, cred string, channelID string) error {
	// lk999 OpenAPI does not expose delete; local retirement preserves history.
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
