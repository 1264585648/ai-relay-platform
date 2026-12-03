package handler

import (
	"net/http"
	"strconv"
	"strings"

	"ai-relay-platform/internal/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type ProxyHandler struct {
	db *gorm.DB
}

func NewProxyHandler(db *gorm.DB) *ProxyHandler {
	return &ProxyHandler{db: db}
}

func (h *ProxyHandler) List(c *gin.Context) {
	var list []model.ProxyNode
	h.db.Order("id desc").Find(&list)
	c.JSON(http.StatusOK, gin.H{"proxies": list})
}

func (h *ProxyHandler) BatchImport(c *gin.Context) {
	u := CurrentUser(c)
	var req struct {
		ProxiesText string `json:"proxies_text" binding:"required"`
		DefaultProto string `json:"default_protocol"`
		Region      string `json:"region"`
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
	id, _ := strconv.Atoi(c.Param("id"))
	h.db.Delete(&model.ProxyNode{}, id)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}
