package adapter

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"time"

	"ai-relay-platform/internal/model"
)

type starSession struct {
	client    *http.Client
	token     string
	expiresAt time.Time
}

// Starcalc004Adapter connects to 004.console.gold (Claude Console pool).
// Sessions are cached per endpoint and credential fingerprint and refreshed
// before expiry, so polling does not require a fresh login on every request.
type Starcalc004Adapter struct {
	client   *http.Client
	mu       sync.Mutex
	sessions map[string]*starSession
}

func NewStarcalc004Adapter() *Starcalc004Adapter {
	jar, _ := cookiejar.New(nil)
	return &Starcalc004Adapter{
		client:   &http.Client{Timeout: 12 * time.Second, Jar: jar},
		sessions: make(map[string]*starSession),
	}
}

func (a *Starcalc004Adapter) FetchQuotes(ctx context.Context, up *model.Upstream, cred string) ([]QuoteItem, error) {
	session, err := a.ensureSession(ctx, up, cred)
	if err != nil {
		return nil, err
	}
	var slots map[string]any
	if err := a.doJSON(ctx, session, up, http.MethodPost, "/api/onboard/slots", map[string]any{}, &slots); err != nil {
		return nil, err
	}
	ready, _ := metricNumber(slots, "ready", "available", "free", "open")
	custom, _ := metricNumber(slots, "custom", "custom_slots")
	total, ok := metricNumber(slots, "total", "total_slots", "capacity")
	if !ok {
		total = ready + custom
	}
	return []QuoteItem{{
		ResourceType: model.ResTypeClaudeSK,
		PricingMode:  "cny_per_usd",
		ExchangeRate: 6.70,
		BuyPrice:     1.60,
		DemandQuota:  int(total),
		FilledQuota:  int(total - ready - custom),
	}}, nil
}

func (a *Starcalc004Adapter) PushResource(ctx context.Context, up *model.Upstream, cred string, pushReq PushRequest) (*PushResult, error) {
	if pushReq.ProxyURL != "" && strings.HasPrefix(strings.ToLower(pushReq.ProxyURL), "socks") {
		return nil, fmt.Errorf("004号池仅支持 HTTP/HTTPS 代理，不支持 SOCKS5")
	}
	session, err := a.ensureSession(ctx, up, cred)
	if err != nil {
		return nil, err
	}
	// Keep the slot check immediately before onboarding to avoid accepting an
	// account after the remote pool has become full.
	if _, err := a.FetchQuotes(ctx, up, cred); err != nil {
		return nil, err
	}
	payload := map[string]any{
		"credential":  pushReq.CredentialToPush,
		"sk":          pushReq.CredentialToPush,
		"proxy":       pushReq.ProxyURL,
		"proxy_url":   pushReq.ProxyURL,
		"resource_id": pushReq.ResourceID,
		"remark":      pushReq.Remark,
	}
	var result struct {
		ID        any    `json:"id"`
		AccountID any    `json:"account_id"`
		ChannelID any    `json:"channel_id"`
		Message   string `json:"message"`
		Msg       string `json:"msg"`
	}
	err = a.doJSON(ctx, session, up, http.MethodPost, "/api/onboard/sk", payload, &result)
	if err != nil {
		return nil, err
	}
	channelID := firstAnyString(result.ID, result.AccountID, result.ChannelID)
	if channelID == "" {
		channelID = fmt.Sprintf("004_sk_%d", pushReq.ResourceID)
	}
	message := result.Message
	if message == "" {
		message = result.Msg
	}
	if message == "" {
		message = "onboarded Claude Console SK via 004"
	}
	return &PushResult{ChannelID: channelID, Message: message}, nil
}

func (a *Starcalc004Adapter) PullUsage(ctx context.Context, up *model.Upstream, cred string, channelID string) (*UsageSnapshot, error) {
	session, err := a.ensureSession(ctx, up, cred)
	if err != nil {
		return nil, err
	}
	payload := map[string]any{"account_id": channelID, "account_ids": []string{channelID}}
	var raw json.RawMessage
	err = a.doRaw(ctx, session, up, http.MethodPost, "/api/accounts/tree-settlements", payload, &raw)
	if err != nil {
		return nil, err
	}
	var root any
	if json.Unmarshal(raw, &root) != nil {
		return nil, fmt.Errorf("004 tree-settlements 返回格式无效")
	}
	obj, ok := findMetricObject(root, channelID)
	if !ok {
		if top, topOK := root.(map[string]any); topOK {
			obj = top
		}
	}
	if obj == nil {
		obj = map[string]any{}
	}
	total, _ := metricNumber(obj, "total_consumed_usd", "consumed_usd", "usage_usd", "settled_usd", "total_cost", "cost", "usage", "amount")
	status := normalizeLK999Status(metricString(obj, "status", "state", "account_status"))
	message := metricString(obj, "message", "msg", "detail")
	if message == "" {
		message = "synced via /api/accounts/tree-settlements"
	}
	return &UsageSnapshot{ChannelID: channelID, TotalConsumedUSD: total, Status: status, Message: message}, nil
}

func (a *Starcalc004Adapter) RecallResource(ctx context.Context, up *model.Upstream, cred string, channelID string) error {
	session, err := a.ensureSession(ctx, up, cred)
	if err != nil {
		return err
	}
	path := "/api/onboard/accounts/" + url.PathEscape(channelID)
	request, err := http.NewRequestWithContext(ctx, http.MethodDelete, strings.TrimRight(up.Endpoint, "/")+path, nil)
	if err != nil {
		return err
	}
	if session.token != "" {
		request.Header.Set("Authorization", "Bearer "+session.token)
	}
	response, err := session.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode >= 300 && response.StatusCode != http.StatusNotFound {
		return fmt.Errorf("004 recall http %d", response.StatusCode)
	}
	return nil
}

func (a *Starcalc004Adapter) ensureSession(ctx context.Context, up *model.Upstream, cred string) (*starSession, error) {
	keyHash := sha256.Sum256([]byte(cred))
	key := strings.TrimRight(up.Endpoint, "/") + ":" + hex.EncodeToString(keyHash[:])
	a.mu.Lock()
	session := a.sessions[key]
	if session == nil {
		jar, _ := cookiejar.New(nil)
		session = &starSession{client: &http.Client{Timeout: 12 * time.Second, Jar: jar}}
		a.sessions[key] = session
	}
	valid := session.token != "" && (session.expiresAt.IsZero() || time.Until(session.expiresAt) > 2*time.Minute)
	a.mu.Unlock()
	if valid || strings.TrimSpace(cred) == "" {
		return session, nil
	}

	obj, isObject := decodeCredentialObject(cred)
	if !isObject {
		session.token = strings.TrimSpace(cred)
		session.expiresAt = time.Now().Add(24 * time.Hour)
		return session, nil
	}
	if token := credentialString(obj, "token", "access_token", "api_token"); token != "" {
		session.token = token
		session.expiresAt = time.Now().Add(24 * time.Hour)
		return session, nil
	}
	username := credentialString(obj, "username", "email", "user")
	password := credentialString(obj, "password", "passwd")
	if username == "" || password == "" {
		return session, nil
	}
	loginPayload := map[string]any{"username": username, "email": username, "password": password}
	var result struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	var err error
	for _, loginPath := range []string{"/starcalc/auth/login", "/api/auth/login", "/api/login"} {
		err = a.doJSON(ctx, session, up, http.MethodPost, loginPath, loginPayload, &result)
		if err == nil {
			break
		}
		if !strings.Contains(err.Error(), "http 404") && !strings.Contains(err.Error(), "http 405") {
			return nil, err
		}
	}
	if err != nil {
		return nil, err
	}
	session.token = result.Token
	if session.token == "" {
		session.token = result.AccessToken
	}
	if result.ExpiresIn > 0 {
		session.expiresAt = time.Now().Add(time.Duration(result.ExpiresIn) * time.Second)
	} else {
		session.expiresAt = time.Now().Add(24 * time.Hour)
	}
	return session, nil
}

func (a *Starcalc004Adapter) doJSON(ctx context.Context, session *starSession, up *model.Upstream, method, path string, payload any, out any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	var raw json.RawMessage
	if err := a.doRaw(ctx, session, up, method, path, bytes.NewReader(data), &raw); err != nil {
		return err
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

func (a *Starcalc004Adapter) doRaw(ctx context.Context, session *starSession, up *model.Upstream, method, path string, payload any, out *json.RawMessage) error {
	var body io.Reader
	if payload != nil {
		switch v := payload.(type) {
		case io.Reader:
			body = v
		default:
			data, err := json.Marshal(payload)
			if err != nil {
				return err
			}
			body = bytes.NewReader(data)
		}
	}
	request, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(up.Endpoint, "/")+path, body)
	if err != nil {
		return err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if session.token != "" {
		request.Header.Set("Authorization", "Bearer "+session.token)
	}
	response, err := session.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode >= 300 {
		return fmt.Errorf("004 %s http %d", path, response.StatusCode)
	}
	if out != nil {
		data, err := io.ReadAll(response.Body)
		if err != nil {
			return err
		}
		*out = append((*out)[:0], data...)
	}
	return nil
}

func firstAnyString(values ...any) string {
	for _, value := range values {
		if value != nil && fmt.Sprint(value) != "<nil>" && fmt.Sprint(value) != "" {
			return fmt.Sprint(value)
		}
	}
	return ""
}
