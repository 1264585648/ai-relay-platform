package handler

import (
	"net/http"
	"strconv"
	"strings"

	"ai-relay-platform/internal/model"
	"ai-relay-platform/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type ResourceHandler struct {
	db          *gorm.DB
	resourceSvc *service.ResourceService
}

func NewResourceHandler(db *gorm.DB, resourceSvc *service.ResourceService) *ResourceHandler {
	return &ResourceHandler{db: db, resourceSvc: resourceSvc}
}

func (h *ResourceHandler) Submit(c *gin.Context) {
	u := CurrentUser(c)
	var req service.SubmitResourceReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数错误: " + err.Error()})
		return
	}
	res, err := h.resourceSvc.Submit(c.Request.Context(), u, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if u.Role != model.RoleAdmin {
		SanitizeResourceForSupplier(res)
	}
	c.JSON(http.StatusOK, gin.H{"resource": res})
}

func (h *ResourceHandler) SubmitBatch(c *gin.Context) {
	u := CurrentUser(c)
	var req struct {
		ResourceType       string  `json:"resource_type" binding:"required"`
		CredentialsText    string  `json:"credentials_text" binding:"required"`
		CredentialFileName string  `json:"credential_file_name"`
		DeclaredQuotaUSD   float64 `json:"declared_quota_usd"`
		Tier               string  `json:"tier"`
		TPM                int     `json:"tpm"`
		RPM                int     `json:"rpm"`
		Concurrency        int     `json:"concurrency"`
		AccountMode        string  `json:"account_mode"`
		ProxyType          string  `json:"proxy_type"`
		ProxyRegion        string  `json:"proxy_region"`
		ProxyURL           string  `json:"proxy_url"`
		UpstreamMethod     string  `json:"upstream_method"`
		Remark             string  `json:"remark"`
		AutoDispatch       bool    `json:"auto_dispatch"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数错误: " + err.Error()})
		return
	}
	base := service.SubmitResourceReq{
		ResourceType:       req.ResourceType,
		CredentialFileName: req.CredentialFileName,
		DeclaredQuotaUSD:   req.DeclaredQuotaUSD,
		Tier:               req.Tier,
		TPM:                req.TPM,
		RPM:                req.RPM,
		Concurrency:        req.Concurrency,
		AccountMode:        req.AccountMode,
		ProxyType:          req.ProxyType,
		ProxyRegion:        req.ProxyRegion,
		ProxyURL:           req.ProxyURL,
		UpstreamMethod:     req.UpstreamMethod,
		Remark:             req.Remark,
		AutoDispatch:       req.AutoDispatch,
	}
	result := h.resourceSvc.SubmitBatch(c.Request.Context(), u, base, req.CredentialsText)
	if u.Role != model.RoleAdmin {
		for i := range result.Items {
			result.Items[i].Upstream = ""
			if result.Items[i].Error != "" && strings.Contains(result.Items[i].Error, "上游") {
				result.Items[i].Error = "暂无可用的收货缺口，已放入待分配池"
			}
		}
	}
	c.JSON(http.StatusOK, result)
}

func (h *ResourceHandler) List(c *gin.Context) {
	u := CurrentUser(c)
	var list []model.Resource
	q := h.db.Order("id desc")
	if u.Role != model.RoleAdmin {
		q = q.Where("user_id = ?", u.ID)
	}
	q.Find(&list)
	if u.Role != model.RoleAdmin {
		for i := range list {
			SanitizeResourceForSupplier(&list[i])
		}
	}
	c.JSON(http.StatusOK, gin.H{"resources": list})
}

func (h *ResourceHandler) Dispatch(c *gin.Context) {
	u := CurrentUser(c)
	id, _ := strconv.Atoi(c.Param("id"))
	var res model.Resource
	if err := h.db.First(&res, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "资源不存在"})
		return
	}
	if u.Role != model.RoleAdmin && res.UserID != u.ID {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权操作"})
		return
	}
	if err := h.resourceSvc.DispatchResource(c.Request.Context(), &res); err != nil {
		if u.Role != model.RoleAdmin {
			c.JSON(http.StatusBadRequest, gin.H{"error": "暂无可用的收货缺口，请稍后重试"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if u.Role != model.RoleAdmin {
		SanitizeResourceForSupplier(&res)
	}
	c.JSON(http.StatusOK, gin.H{"resource": res})
}

func (h *ResourceHandler) Recall(c *gin.Context) {
	u := CurrentUser(c)
	id, _ := strconv.Atoi(c.Param("id"))
	if err := h.resourceSvc.RecallResource(c.Request.Context(), uint(id), u); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *ResourceHandler) DispatchLogs(c *gin.Context) {
	var logs []model.ResourceDispatchLog
	h.db.Order("id desc").Limit(50).Find(&logs)
	c.JSON(http.StatusOK, gin.H{"logs": logs})
}
