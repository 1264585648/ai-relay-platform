package handler

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ai-relay-platform/internal/config"
	"ai-relay-platform/internal/crypto"
	"ai-relay-platform/internal/model"
	"ai-relay-platform/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type ProxyHandler struct {
	db             *gorm.DB
	cfg            *config.Config
	ledgerSvc      *service.LedgerService
	proxyHealthSvc *service.ProxyHealthService
	client         *http.Client
}

func NewProxyHandler(db *gorm.DB) *ProxyHandler {
	return &ProxyHandler{db: db, client: &http.Client{Timeout: 90 * time.Second}}
}

func (h *ProxyHandler) SetRelayDependencies(cfg *config.Config, ledgerSvc *service.LedgerService, healthSvc *service.ProxyHealthService) {
	h.cfg = cfg
	h.ledgerSvc = ledgerSvc
	h.proxyHealthSvc = healthSvc
}

func (h *ProxyHandler) List(c *gin.Context) {
	u := CurrentUser(c)
	var list []model.ProxyNode
	q := h.db.Order("id desc")
	if u != nil && u.Role != model.RoleAdmin {
		q = q.Where("user_id = ?", u.ID) // shared pool addresses/credentials are admin-only
	}
	q.Find(&list)
	c.JSON(http.StatusOK, gin.H{"proxies": list})
}

func (h *ProxyHandler) CheckAll(c *gin.Context) {
	if h.proxyHealthSvc == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "代理探活服务未初始化"})
		return
	}
	checked, unhealthy, migrated, err := h.proxyHealthSvc.CheckAllForce(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"checked":   checked,
		"unhealthy": unhealthy,
		"migrated":  migrated,
	})
}

func (h *ProxyHandler) BatchImport(c *gin.Context) {
	u := CurrentUser(c)
	var req struct {
		ProxiesText  string `json:"proxies_text" binding:"required"`
		DefaultProto string `json:"default_protocol"`
		Region       string `json:"region"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请输入代理地址列表"})
		return
	}
	proto := req.DefaultProto
	if proto == "" {
		proto = "socks5"
	}
	region := req.Region
	if region == "" {
		region = "US"
	}

	added := 0
	for _, raw := range strings.Split(req.ProxiesText, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		p := proto
		addr := line
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
			p = "http"
		} else if strings.HasPrefix(lower, "socks5://") || strings.HasPrefix(lower, "socks5h://") {
			p = "socks5"
		} else {
			addr = p + "://" + line
		}
		node := model.ProxyNode{
			UserID:   u.ID,
			Protocol: p,
			Address:  addr,
			Region:   region,
			Status:   "idle",
		}
		if err := h.db.Create(&node).Error; err == nil {
			added++
		}
	}
	c.JSON(http.StatusOK, gin.H{"added": added})
}

func (h *ProxyHandler) Delete(c *gin.Context) {
	u := CurrentUser(c)
	id, _ := strconv.Atoi(c.Param("id"))
	q := h.db.Where("id = ? AND bound_resource_id IS NULL", id)
	if u != nil && u.Role != model.RoleAdmin {
		q = q.Where("user_id = ?", u.ID)
	}
	q.Delete(&model.ProxyNode{})
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// RelayGateway handles OpenAI (/v1/chat/completions, /v1/responses) and Anthropic (/v1/messages)
// requests presented with a platform virtual key (`sk-relay-...`). The real API key never
// leaves our host; usage tokens are metered locally into the double-entry ledger.
func (h *ProxyHandler) RelayGateway(c *gin.Context) {
	if h.cfg == nil || h.ledgerSvc == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": gin.H{"message": "relay gateway not configured"}})
		return
	}
	vkey := extractVirtualKey(c)
	if vkey == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"message": "missing virtual key"}})
		return
	}

	var res model.Resource
	if err := h.db.Where("virtual_key = ? AND status = ?", vkey, model.ResStatusRunning).First(&res).Error; err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"message": "invalid or inactive virtual key"}})
		return
	}

	realKey, err := crypto.DecryptAESGCM(h.cfg.MasterEncryptKey, res.EncryptedPayload)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{"message": "failed to decrypt bound credential"}})
		return
	}

	reqBody, err := io.ReadAll(io.LimitReader(c.Request.Body, 16<<20))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"message": "failed to read request body"}})
		return
	}

	var reqMeta struct {
		Model  string `json:"model"`
		Stream bool   `json:"stream"`
	}
	_ = json.Unmarshal(reqBody, &reqMeta)

	targetURL := h.resolveTargetURL(&res, c.Request.URL.Path)
	outReq, err := http.NewRequestWithContext(c.Request.Context(), http.MethodPost, targetURL, bytes.NewReader(reqBody))
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": gin.H{"message": err.Error()}})
		return
	}
	outReq.Header.Set("Content-Type", "application/json")
	applyProviderAuthHeader(outReq, res.ResourceType, realKey, c.GetHeader("anthropic-version"))

	httpClient := h.client
	if strings.TrimSpace(res.ProxyURL) != "" {
		if proxied, pErr := service.NewProxyHTTPClient(res.ProxyURL, 90*time.Second); pErr == nil {
			httpClient = proxied
		}
	}

	resp, err := httpClient.Do(outReq)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": gin.H{"message": "upstream request failed: " + err.Error()}})
		return
	}
	defer resp.Body.Close()

	contentType := resp.Header.Get("Content-Type")
	idemKey := relayIdempotencyKey(&res, c.GetHeader("Idempotency-Key"))
	if reqMeta.Stream && strings.Contains(strings.ToLower(contentType), "text/event-stream") {
		h.streamAndMeter(c, resp, &res, reqMeta.Model, idemKey)
		return
	}

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": gin.H{"message": "failed reading upstream response"}})
		return
	}

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		usage := extractTokenUsage(respBytes)
		if err := h.meterTokens(&res, reqMeta.Model, usage, idemKey); err != nil {
			c.Header("X-Relay-Ledger-Error", "usage record failed")
		}
	}

	if contentType != "" {
		c.Header("Content-Type", contentType)
	}
	c.Data(resp.StatusCode, contentType, respBytes)
}

func relayIdempotencyKey(res *model.Resource, clientKey string) string {
	clientKey = strings.TrimSpace(clientKey)
	if clientKey != "" && len(clientKey) <= 80 {
		return fmt.Sprintf("relay_%d_%s", res.ID, clientKey)
	}
	return "relay_" + uuid.NewString()
}

func (h *ProxyHandler) streamAndMeter(c *gin.Context, resp *http.Response, res *model.Resource, modelName, idemKey string) {
	c.Status(resp.StatusCode)
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")

	var usage service.TokenUsage
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64*1024), 4<<20)
	flusher, canFlush := c.Writer.(http.Flusher)

	for scanner.Scan() {
		line := scanner.Bytes()
		_, _ = c.Writer.Write(line)
		_, _ = c.Writer.Write([]byte("\n"))
		if canFlush {
			flusher.Flush()
		}
		trimmed := bytes.TrimSpace(line)
		if bytes.HasPrefix(trimmed, []byte("data:")) {
			payload := bytes.TrimSpace(bytes.TrimPrefix(trimmed, []byte("data:")))
			if len(payload) > 0 && !bytes.Equal(payload, []byte("[DONE]")) {
				// Anthropic reports input tokens in message_start and output
				// tokens in message_delta, so keep the max of each field.
				usage = mergeTokenUsage(usage, extractTokenUsage(payload))
			}
		}
	}

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		_ = h.meterTokens(res, modelName, usage, idemKey)
	}
}

func mergeTokenUsage(a, b service.TokenUsage) service.TokenUsage {
	if b.InputTokens > a.InputTokens {
		a.InputTokens = b.InputTokens
	}
	if b.OutputTokens > a.OutputTokens {
		a.OutputTokens = b.OutputTokens
	}
	if b.CacheTokens > a.CacheTokens {
		a.CacheTokens = b.CacheTokens
	}
	return a
}

func (h *ProxyHandler) meterTokens(res *model.Resource, modelName string, usage service.TokenUsage, idemKey string) error {
	if h.ledgerSvc == nil {
		return nil
	}
	costUSD := estimateUsageUSD(modelName, usage, h.cfg.UsageTokenUSDPer1K)
	if costUSD <= 0 {
		return nil
	}
	// The delta is applied inside a locked transaction, so concurrent requests
	// on the same virtual key never overwrite each other's totals.
	_, err := h.ledgerSvc.RecordIncrementalUsage(res.ID, idemKey, costUSD, usage)
	return err
}

func (h *ProxyHandler) resolveTargetURL(res *model.Resource, reqPath string) string {
	base := strings.TrimRight(h.cfg.RelayProxyBaseURL, "/")
	if base == "" {
		switch res.ResourceType {
		case model.ResTypeAnthropicKey, model.ResTypeClaudeSK:
			base = "https://api.anthropic.com"
		case model.ResTypeOpenRouterKey:
			base = "https://openrouter.ai/api"
		default:
			base = "https://api.openai.com"
		}
	}
	return base + reqPath
}

func applyProviderAuthHeader(req *http.Request, resType, realKey, anthropicVersion string) {
	switch resType {
	case model.ResTypeAnthropicKey, model.ResTypeClaudeSK:
		req.Header.Set("x-api-key", realKey)
		if anthropicVersion == "" {
			anthropicVersion = "2023-06-01"
		}
		req.Header.Set("anthropic-version", anthropicVersion)
	default:
		req.Header.Set("Authorization", "Bearer "+realKey)
	}
}

func extractVirtualKey(c *gin.Context) string {
	if auth := c.GetHeader("Authorization"); strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	if xKey := strings.TrimSpace(c.GetHeader("x-api-key")); xKey != "" {
		return xKey
	}
	return ""
}

func extractTokenUsage(raw []byte) service.TokenUsage {
	var envelope struct {
		Usage *struct {
			PromptTokens         int64 `json:"prompt_tokens"`
			CompletionTokens     int64 `json:"completion_tokens"`
			InputTokens          int64 `json:"input_tokens"`
			OutputTokens         int64 `json:"output_tokens"`
			CacheReadInputTokens int64 `json:"cache_read_input_tokens"`
			PromptTokensDetails  *struct {
				CachedTokens int64 `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
		} `json:"usage"`
		Message *struct {
			Usage *struct {
				InputTokens          int64 `json:"input_tokens"`
				OutputTokens         int64 `json:"output_tokens"`
				CacheReadInputTokens int64 `json:"cache_read_input_tokens"`
			} `json:"usage"`
		} `json:"message"`
	}
	if json.Unmarshal(raw, &envelope) != nil {
		return service.TokenUsage{}
	}
	var out service.TokenUsage
	if u := envelope.Usage; u != nil {
		out.InputTokens = u.InputTokens
		if out.InputTokens == 0 {
			out.InputTokens = u.PromptTokens
		}
		out.OutputTokens = u.OutputTokens
		if out.OutputTokens == 0 {
			out.OutputTokens = u.CompletionTokens
		}
		out.CacheTokens = u.CacheReadInputTokens
		if out.CacheTokens == 0 && u.PromptTokensDetails != nil {
			out.CacheTokens = u.PromptTokensDetails.CachedTokens
		}
	} else if envelope.Message != nil && envelope.Message.Usage != nil {
		u := envelope.Message.Usage
		out.InputTokens = u.InputTokens
		out.OutputTokens = u.OutputTokens
		out.CacheTokens = u.CacheReadInputTokens
	}
	return out
}

func estimateUsageUSD(modelName string, usage service.TokenUsage, fallbackPer1K float64) float64 {
	total := usage.InputTokens + usage.OutputTokens + usage.CacheTokens
	if total == 0 {
		return 0
	}
	lower := strings.ToLower(modelName)
	var inPer1M, outPer1M, cachePer1M float64
	switch {
	case strings.Contains(lower, "claude-opus"):
		inPer1M, outPer1M, cachePer1M = 15.0, 75.0, 1.5
	case strings.Contains(lower, "claude-sonnet"), strings.Contains(lower, "claude-fable"):
		inPer1M, outPer1M, cachePer1M = 3.0, 15.0, 0.3
	case strings.Contains(lower, "claude-haiku"):
		inPer1M, outPer1M, cachePer1M = 0.8, 4.0, 0.08
	case strings.Contains(lower, "gpt-4o-mini"), strings.Contains(lower, "o3-mini"):
		inPer1M, outPer1M, cachePer1M = 0.15, 0.60, 0.075
	case strings.Contains(lower, "gpt-4o"), strings.Contains(lower, "gpt-5"):
		inPer1M, outPer1M, cachePer1M = 2.5, 10.0, 1.25
	default:
		if fallbackPer1K <= 0 {
			fallbackPer1K = 0.002
		}
		return float64(total) / 1000.0 * fallbackPer1K
	}
	cost := (float64(usage.InputTokens)*inPer1M + float64(usage.OutputTokens)*outPer1M + float64(usage.CacheTokens)*cachePer1M) / 1_000_000.0
	if cost < 0.000001 {
		cost = 0.000001
	}
	return cost
}
