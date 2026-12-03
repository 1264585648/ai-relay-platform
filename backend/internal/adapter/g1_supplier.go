package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"ai-relay-platform/internal/model"
)

// G1SupplierAdapter connects to gm.agentdata.vip's supplier API. It supports
// refresh-token imports, Kiro credential variants and exported JSON/TXT/ZIP
// files, while keeping diagnosis as part of the push acknowledgement.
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
	if filename := strings.TrimSpace(pushReq.CredentialFileName); filename != "" {
		ext := strings.ToLower(filepath.Ext(filename))
		if ext == ".json" || ext == ".txt" || ext == ".zip" {
			return a.importFile(ctx, up, cred, pushReq)
		}
		return nil, fmt.Errorf("g1 unsupported import file type %q", ext)
	}

	method := pushReq.UpstreamMethod
	if method == "" {
		method = "direct"
	}
	payload := map[string]any{
		"on_conflict":     "update",
		"upstream_method": method,
	}
	if pushReq.ProxyURL != "" {
		payload["proxies"] = []string{pushReq.ProxyURL}
	}
	if pushReq.ResourceType == model.ResTypeKiroAccount {
		addKiroCredential(payload, pushReq.CredentialToPush)
	} else {
		payload["refresh_tokens"] = []string{pushReq.CredentialToPush}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	requestURL := strings.TrimRight(up.Endpoint, "/") + "/api/supplier/import/refresh-tokens"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, requestURL, bytes.NewReader(body))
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
		return nil, fmt.Errorf("g1 import credential failed http %d", resp.StatusCode)
	}
	result, err := decodeG1PushResult(resp.Body, pushReq.ResourceID)
	if err != nil {
		return nil, err
	}
	if result.ChannelID != "" {
		if diagnosis, diagErr := a.diagnose(ctx, up, cred, result.ChannelID); diagErr == nil && diagnosis != "" {
			result.Message = strings.TrimSpace(result.Message + "; diagnose: " + diagnosis)
		}
	}
	return result, nil
}

func (a *G1SupplierAdapter) importFile(ctx context.Context, up *model.Upstream, cred string, pushReq PushRequest) (*PushResult, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", filepath.Base(pushReq.CredentialFileName))
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(part, strings.NewReader(pushReq.CredentialToPush)); err != nil {
		return nil, err
	}
	_ = writer.WriteField("resource_type", pushReq.ResourceType)
	_ = writer.WriteField("on_conflict", "update")
	if pushReq.ProxyURL != "" {
		_ = writer.WriteField("proxy", pushReq.ProxyURL)
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	requestURL := strings.TrimRight(up.Endpoint, "/") + "/api/supplier/import/files"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, requestURL, &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	setBearer(req, cred)
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("g1 import file failed http %d", resp.StatusCode)
	}
	return decodeG1PushResult(resp.Body, pushReq.ResourceID)
}

func addKiroCredential(payload map[string]any, raw string) {
	trimmed := strings.TrimSpace(raw)
	obj, isObject := decodeCredentialObject(trimmed)
	if strings.HasPrefix(trimmed, "ksk_") {
		payload["ksk_tokens"] = []string{trimmed}
		return
	}
	if isObject {
		if value := credentialString(obj, "builder_id", "builderID", "builderId"); value != "" {
			payload["builder_ids"] = []string{value}
			if token := credentialString(obj, "access_token", "token"); token != "" {
				payload["builder_tokens"] = []string{token}
			}
			return
		}
		if value := credentialString(obj, "sso_cookie", "sso_cookie_value", "cookie", "cookies"); value != "" {
			payload["sso_cookies"] = []string{value}
			return
		}
	}
	if strings.Contains(strings.ToLower(trimmed), "cookie") || strings.Contains(strings.ToLower(trimmed), "session") {
		payload["sso_cookies"] = []string{trimmed}
		return
	}
	payload["refresh_tokens"] = []string{trimmed}
}

func decodeG1PushResult(reader io.Reader, resourceID uint) (*PushResult, error) {
	var res struct {
		AccountID string   `json:"account_id"`
		ID        string   `json:"id"`
		AccountIDs []string `json:"account_ids"`
		Message   string   `json:"message"`
		Msg       string   `json:"msg"`
	}
	if err := json.NewDecoder(reader).Decode(&res); err != nil {
		return nil, err
	}
	chID := res.AccountID
	if chID == "" {
		chID = res.ID
	}
	if chID == "" && len(res.AccountIDs) > 0 {
		chID = res.AccountIDs[0]
	}
	if chID == "" {
		chID = fmt.Sprintf("g1_%d", resourceID)
	}
	message := res.Message
	if message == "" {
		message = res.Msg
	}
	if message == "" {
		message = "imported via G1 Supplier Open API"
	}
	return &PushResult{ChannelID: chID, Message: message}, nil
}

func (a *G1SupplierAdapter) diagnose(ctx context.Context, up *model.Upstream, cred, accountID string) (string, error) {
	pathID := url.PathEscape(accountID)
	requestURL := fmt.Sprintf("%s/api/supplier/accounts/%s/diagnose", strings.TrimRight(up.Endpoint, "/"), pathID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, requestURL, bytes.NewReader([]byte(`{}`)))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	setBearer(req, cred)
	resp, err := a.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("g1 diagnose http %d", resp.StatusCode)
	}
	var result struct {
		Status  string `json:"status"`
		Healthy *bool  `json:"healthy"`
		Message string `json:"message"`
		Detail  string `json:"detail"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", err
	}
	if result.Message != "" {
		return result.Message, nil
	}
	if result.Detail != "" {
		return result.Detail, nil
	}
	if result.Status != "" {
		return result.Status, nil
	}
	if result.Healthy != nil {
		return fmt.Sprintf("healthy=%t", *result.Healthy), nil
	}
	return "ok", nil
}

func (a *G1SupplierAdapter) PullUsage(ctx context.Context, up *model.Upstream, cred string, channelID string) (*UsageSnapshot, error) {
	requestURL := fmt.Sprintf("%s/api/supplier/accounts/%s/usage?range=30d", strings.TrimRight(up.Endpoint, "/"), url.PathEscape(channelID))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return nil, err
	}
	setBearer(req, cred)
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("g1 usage query http %d", resp.StatusCode)
	}
	var res struct {
		TotalCredits   float64 `json:"total_credits"`
		TotalConsumed  float64 `json:"total_consumed_usd"`
		UsedUSD        float64 `json:"used_usd"`
		Status         string  `json:"status"`
		Message        string  `json:"message"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, err
	}
	total := res.TotalCredits
	if total == 0 {
		total = res.TotalConsumed
	}
	if total == 0 {
		total = res.UsedUSD
	}
	status := model.ResStatusRunning
	switch strings.ToLower(res.Status) {
	case "invalid", "forbidden", "banned":
		status = model.ResStatusBanned
	case "disabled", "retired":
		status = model.ResStatusRetired
	case "exhausted":
		status = model.ResStatusExhausted
	case "cooldown", "rate_limited":
		status = model.ResStatusCooldown
	}
	message := res.Message
	if message == "" {
		message = "polled from G1 supplier usage API"
	}
	return &UsageSnapshot{ChannelID: channelID, TotalConsumedUSD: total, Status: status, Message: message}, nil
}

func (a *G1SupplierAdapter) RecallResource(ctx context.Context, up *model.Upstream, cred string, channelID string) error {
	requestURL := fmt.Sprintf("%s/api/supplier/accounts/%s", strings.TrimRight(up.Endpoint, "/"), url.PathEscape(channelID))
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, requestURL, nil)
	if err != nil {
		return err
	}
	setBearer(req, cred)
	resp, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode != http.StatusNotFound {
		return fmt.Errorf("g1 recall http %d", resp.StatusCode)
	}
	return nil
}
