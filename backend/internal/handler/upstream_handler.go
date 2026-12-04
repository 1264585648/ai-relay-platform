package handler

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"ai-relay-platform/internal/config"
	"ai-relay-platform/internal/crypto"
	"ai-relay-platform/internal/model"
	"ai-relay-platform/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type UpstreamHandler struct {
	db        *gorm.DB
	cfg       *config.Config
	routerSvc *service.RouterService
	pollerSvc *service.PollerService
}

func NewUpstreamHandler(db *gorm.DB, cfg *config.Config, routerSvc *service.RouterService, pollerSvc *service.PollerService) *UpstreamHandler {
	return &UpstreamHandler{db: db, cfg: cfg, routerSvc: routerSvc, pollerSvc: pollerSvc}
}

func (h *UpstreamHandler) List(c *gin.Context) {
	var upstreams []model.Upstream
	h.db.Order("id asc").Find(&upstreams)
	for i := range upstreams {
		upstreams[i].HasCredential = upstreams[i].EncryptedCredential != ""
	}
	var quotes []model.UpstreamQuote
	h.db.Order("resource_type asc, buy_price desc").Find(&quotes)
	c.JSON(http.StatusOK, gin.H{
		"upstreams": upstreams,
		"quotes":    quotes,
	})
}

func (h *UpstreamHandler) Create(c *gin.Context) {
	var req struct {
		Name                string  `json:"name" binding:"required"`
		AdapterType         string  `json:"adapter_type" binding:"required"`
		SyncMode            string  `json:"sync_mode"`
		Endpoint            string  `json:"endpoint" binding:"required"`
		Credential          string  `json:"credential"`
		CreditLimit         float64 `json:"credit_limit"`
		CreditScore         float64 `json:"credit_score"`
		SettlementCycleDays int     `json:"settlement_cycle_days"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	enc := ""
	if req.Credential != "" {
		enc, _ = crypto.EncryptAESGCM(h.cfg.MasterEncryptKey, req.Credential)
	}
	if req.SyncMode == "" {
		req.SyncMode = "proxy"
	}
	if req.CreditLimit <= 0 {
		req.CreditLimit = 10000
	}
	if req.CreditScore <= 0 {
		req.CreditScore = 85
	}
	if req.SettlementCycleDays <= 0 {
		req.SettlementCycleDays = 1
	}
	up := model.Upstream{
		Name:                req.Name,
		AdapterType:         req.AdapterType,
		SyncMode:            req.SyncMode,
		Endpoint:            req.Endpoint,
		EncryptedCredential: enc,
		CreditLimit:         req.CreditLimit,
		CreditScore:         req.CreditScore,
		SettlementCycleDays: req.SettlementCycleDays,
		Status:              "active",
	}
	if err := h.db.Create(&up).Error; err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "创建失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"upstream": up})
}

// Update lets an admin fill in real endpoint/credential for the seeded
// standby templates (LK999 / G1 / 004 ...). Empty credential keeps the old one.
func (h *UpstreamHandler) Update(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	var up model.Upstream
	if err := h.db.First(&up, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "上游不存在"})
		return
	}
	var req struct {
		Name                *string  `json:"name"`
		Endpoint            *string  `json:"endpoint"`
		Credential          *string  `json:"credential"`
		SyncMode            *string  `json:"sync_mode"`
		CreditLimit         *float64 `json:"credit_limit"`
		CreditScore         *float64 `json:"credit_score"`
		SettlementCycleDays *int     `json:"settlement_cycle_days"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	updates := map[string]any{}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		updates["name"] = strings.TrimSpace(*req.Name)
	}
	if req.Endpoint != nil {
		ep := strings.TrimRight(strings.TrimSpace(*req.Endpoint), "/")
		if ep == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Endpoint 不能为空"})
			return
		}
		updates["endpoint"] = ep
	}
	if req.Credential != nil && strings.TrimSpace(*req.Credential) != "" {
		enc, err := crypto.EncryptAESGCM(h.cfg.MasterEncryptKey, strings.TrimSpace(*req.Credential))
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "凭证加密失败"})
			return
		}
		updates["encrypted_credential"] = enc
	}
	if req.SyncMode != nil && (*req.SyncMode == "proxy" || *req.SyncMode == "push") {
		updates["sync_mode"] = *req.SyncMode
	}
	if req.CreditLimit != nil && *req.CreditLimit > 0 {
		updates["credit_limit"] = *req.CreditLimit
	}
	if req.CreditScore != nil && *req.CreditScore > 0 && *req.CreditScore <= 100 {
		updates["credit_score"] = *req.CreditScore
	}
	if req.SettlementCycleDays != nil && *req.SettlementCycleDays >= 0 {
		updates["settlement_cycle_days"] = *req.SettlementCycleDays
	}
	if len(updates) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "没有需要更新的字段"})
		return
	}
	if err := h.db.Model(&up).Updates(updates).Error; err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "更新失败: " + err.Error()})
		return
	}
	h.db.First(&up, id)
	c.JSON(http.StatusOK, gin.H{"upstream": up, "has_credential": up.EncryptedCredential != ""})
}

// TestConnection performs a live call to the upstream (quote/slot fetch) to
// verify endpoint reachability and credential validity before enabling it.
func (h *UpstreamHandler) TestConnection(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	n, err := h.routerSvc.TestUpstream(c.Request.Context(), uint(id))
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"ok": false, "error": "连通性测试失败: " + err.Error()})
		return
	}
	msg := fmt.Sprintf("连通正常，同步到 %d 条报价", n)
	if n == 0 {
		msg = "连通正常（该上游不提供报价接口，报价需在后台维护）"
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "quotes": n, "message": msg})
}

func (h *UpstreamHandler) ToggleStatus(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	var up model.Upstream
	if err := h.db.First(&up, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "上游不存在"})
		return
	}
	next := "active"
	if up.Status == "active" {
		next = "paused"
	}
	h.db.Model(&up).Update("status", next)
	c.JSON(http.StatusOK, gin.H{"status": next})
}

func (h *UpstreamHandler) TriggerRefreshQuotes(c *gin.Context) {
	n, err := h.routerSvc.RefreshAllQuotes(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"updated_quotes": n})
}

func (h *UpstreamHandler) TriggerPollUsage(c *gin.Context) {
	n, err := h.pollerSvc.PollAllRunningResources(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"polled_resources": n})
}
