package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"ai-relay-platform/internal/config"
	"ai-relay-platform/internal/model"

	xproxy "golang.org/x/net/proxy"
)

type ProbeResult struct {
	Valid         bool
	Tier          string
	StatusMessage string
}

// CredentialProbe performs an opt-in, bounded provider request. Cloud IAM and
// subscription envelopes are structurally validated when their provider does
// not expose a safe generic balance endpoint.
type CredentialProbe struct {
	cfg *config.Config
}

func NewCredentialProbe(cfg *config.Config) *CredentialProbe {
	return &CredentialProbe{cfg: cfg}
}

func (p *CredentialProbe) Probe(ctx context.Context, resourceType, credential, proxyURL string) ProbeResult {
	result := ProbeResult{Valid: true, StatusMessage: "凭证格式有效，未启用远端探测"}
	if p == nil || p.cfg == nil || !p.cfg.EnableCredentialProbe {
		return result
	}
	if err := validateProbeEnvelope(resourceType, credential); err != nil {
		return ProbeResult{Valid: false, StatusMessage: err.Error()}
	}
	if resourceType == model.ResTypeVertexADC || resourceType == model.ResTypeAWSBedrock || resourceType == model.ResTypeAzureAI ||
		resourceType == model.ResTypeGoogleAGRT || resourceType == model.ResTypeChatGPTCodexRT || resourceType == model.ResTypeKiroAccount || resourceType == model.ResTypeClaudeSK {
		return result
	}

	endpoint, headers, err := p.endpointAndHeaders(resourceType, credential)
	if err != nil {
		return ProbeResult{Valid: false, StatusMessage: err.Error()}
	}
	client, err := NewProxyHTTPClient(proxyURL, time.Duration(p.cfg.CredentialProbeTimeoutSec)*time.Second)
	if err != nil {
		return ProbeResult{Valid: false, StatusMessage: "代理配置无效: " + err.Error()}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return ProbeResult{Valid: false, StatusMessage: "探测请求创建失败"}
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := client.Do(request)
	if err != nil {
		return ProbeResult{Valid: false, StatusMessage: "真实测活失败: " + err.Error()}
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 64*1024))
	statusMessage := probeMessage(body)
	if statusMessage == "" {
		statusMessage = fmt.Sprintf("provider probe HTTP %d", response.StatusCode)
	}
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		return ProbeResult{Valid: false, StatusMessage: "凭证无效或已封禁: " + statusMessage}
	}
	if response.StatusCode == http.StatusPaymentRequired {
		return ProbeResult{Valid: false, StatusMessage: "余额不足或账单受限: " + statusMessage}
	}
	if response.StatusCode >= 400 {
		return ProbeResult{Valid: false, StatusMessage: "上游探测失败: " + statusMessage}
	}
	tier := response.Header.Get("x-ratelimit-tier")
	if tier == "" {
		tier = response.Header.Get("x-tier")
	}
	return ProbeResult{Valid: true, Tier: tier, StatusMessage: "真实测活通过: " + statusMessage}
}

func (p *CredentialProbe) endpointAndHeaders(resourceType, credential string) (string, map[string]string, error) {
	base := strings.TrimRight(p.cfg.CredentialProbeBaseURL, "/")
	headers := map[string]string{"Accept": "application/json"}
	switch resourceType {
	case model.ResTypeAnthropicKey:
		if base == "" {
			base = "https://api.anthropic.com"
		}
		headers["x-api-key"] = credential
		headers["anthropic-version"] = "2023-06-01"
	case model.ResTypeOpenRouterKey:
		if base == "" {
			base = "https://openrouter.ai/api"
		}
		headers["Authorization"] = "Bearer " + credential
	default:
		if base == "" {
			base = "https://api.openai.com"
		}
		headers["Authorization"] = "Bearer " + credential
	}
	return base + "/v1/models", headers, nil
}

func validateProbeEnvelope(resourceType, credential string) error {
	if strings.TrimSpace(credential) == "" {
		return errors.New("凭证不能为空")
	}
	switch resourceType {
	case model.ResTypeVertexADC, model.ResTypeAWSBedrock, model.ResTypeAzureAI:
		var obj map[string]any
		if err := json.Unmarshal([]byte(credential), &obj); err != nil {
			return errors.New("云 IAM 凭证必须是合法 JSON")
		}
		if len(obj) == 0 {
			return errors.New("云 IAM 凭证 JSON 不能为空")
		}
	case model.ResTypeOpenAIKey:
		if !strings.HasPrefix(credential, "sk-") {
			return errors.New("OpenAI 官Key 格式无效")
		}
	case model.ResTypeAnthropicKey:
		if !strings.HasPrefix(credential, "sk-ant-") {
			return errors.New("Anthropic 官Key 格式无效")
		}
	case model.ResTypeGoogleAIKey:
		if !strings.HasPrefix(credential, "AIza") {
			return errors.New("Google AI Studio Key 格式无效")
		}
	}
	return nil
}

func NewProxyHTTPClient(proxyURL string, timeout time.Duration) (*http.Client, error) {
	transport := &http.Transport{Proxy: http.ProxyFromEnvironment}
	if strings.TrimSpace(proxyURL) != "" {
		parsed, err := url.Parse(proxyURL)
		if err != nil || parsed.Host == "" {
			return nil, errors.New("代理地址无效")
		}
		switch strings.ToLower(parsed.Scheme) {
		case "http", "https":
			transport.Proxy = http.ProxyURL(parsed)
		case "socks5", "socks5h":
			var auth *xproxy.Auth
			if parsed.User != nil {
				password, _ := parsed.User.Password()
				auth = &xproxy.Auth{User: parsed.User.Username(), Password: password}
			}
			dialer, err := xproxy.SOCKS5("tcp", parsed.Host, auth, &net.Dialer{Timeout: timeout})
			if err != nil {
				return nil, err
			}
			transport.Proxy = nil
			transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
				type contextDialer interface {
					DialContext(context.Context, string, string) (net.Conn, error)
				}
				if contextDial, ok := dialer.(contextDialer); ok {
					return contextDial.DialContext(ctx, network, address)
				}
				return dialer.Dial(network, address)
			}
		default:
			return nil, fmt.Errorf("不支持代理协议 %s", parsed.Scheme)
		}
	}
	return &http.Client{Transport: transport, Timeout: timeout}, nil
}

func probeMessage(body []byte) string {
	var payload map[string]any
	if json.Unmarshal(body, &payload) == nil {
		for _, key := range []string{"message", "error", "detail", "status"} {
			if value, ok := payload[key]; ok {
				if obj, ok := value.(map[string]any); ok {
					if message, ok := obj["message"].(string); ok {
						return message
					}
				}
				return fmt.Sprint(value)
			}
		}
	}
	return strings.TrimSpace(string(body))
}
