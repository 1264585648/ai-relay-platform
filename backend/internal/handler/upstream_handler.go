package handler

import (
	"net/http"
	"strconv"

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
