package handler

import (
	"net/http"

	"ai-relay-platform/internal/model"
	"ai-relay-platform/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type AuthHandler struct {
	db        *gorm.DB
	authSvc   *service.AuthService
	ledgerSvc *service.LedgerService
}

func NewAuthHandler(db *gorm.DB, authSvc *service.AuthService, ledgerSvc *service.LedgerService) *AuthHandler {
	return &AuthHandler{db: db, authSvc: authSvc, ledgerSvc: ledgerSvc}
}

func (h *AuthHandler) Register(c *gin.Context) {
	var req service.RegisterReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数格式错误: " + err.Error()})
		return
	}
	user, token, err := h.authSvc.Register(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"token": token, "user": user})
}

func (h *AuthHandler) Login(c *gin.Context) {
	var req struct {
		Username string `json:"username" binding:"required"`
		Password string `json:"password" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请输入用户名和密码"})
		return
	}
	user, token, err := h.authSvc.Login(req.Username, req.Password)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"token": token, "user": user})
}

func (h *AuthHandler) Me(c *gin.Context) {
	u := CurrentUser(c)
	accounts, _ := h.ledgerSvc.GetUserAccounts(u.ID)

	var pricings []model.PlatformPricing
	h.db.Order("id asc").Find(&pricings)
	myPrices := make([]gin.H, 0, len(pricings))
	for _, p := range pricings {
		row := gin.H{
			"resource_type": p.ResourceType,
			"display_name":  p.DisplayName,
			"category":      p.Category,
			"pricing_mode":  p.PricingMode,
			"my_buy_price":  h.authSvc.GetEffectiveBuyPrice(u, p.ResourceType),
		}
		// Platform base price / discount reveal the spread taken by uplines.
		if u.Role == model.RoleAdmin {
			row["discount_pct"] = p.DiscountPct
			row["exchange_rate"] = p.ExchangeRate
			row["platform_price"] = p.BaseBuyPrice
		}
		myPrices = append(myPrices, row)
	}

	c.JSON(http.StatusOK, gin.H{
		"user":     u,
		"accounts": accounts,
		"pricing":  myPrices,
	})
}

func (h *AuthHandler) TeamAndPricing(c *gin.Context) {
	u := CurrentUser(c)
	subs, _ := h.authSvc.GetSubordinates(u.ID)

	var rules []model.AgentPricingRule
	h.db.Where("agent_id = ?", u.ID).Find(&rules)
	ruleMap := map[string]float64{}
	for _, r := range rules {
		ruleMap[r.ResourceType] = r.SubPrice
	}

	var pricings []model.PlatformPricing
	h.db.Order("id asc").Find(&pricings)
	rows := make([]gin.H, 0, len(pricings))
	for _, p := range pricings {
		myPrice := h.authSvc.GetEffectiveBuyPrice(u, p.ResourceType)
		subPrice, ok := ruleMap[p.ResourceType]
		if !ok {
			subPrice = myPrice
		}
		rows = append(rows, gin.H{
			"resource_type": p.ResourceType,
			"display_name":  p.DisplayName,
			"my_buy_price":  myPrice,
			"sub_price":     subPrice,
			"my_spread":     myPrice - subPrice,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"invite_code":  u.InviteCode,
		"subordinates": subs,
		"pricing_rows": rows,
	})
}

func (h *AuthHandler) UpdateAgentPricing(c *gin.Context) {
	u := CurrentUser(c)
	var req struct {
		ResourceType string  `json:"resource_type" binding:"required"`
		SubPrice     float64 `json:"sub_price" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := h.authSvc.SetAgentPricingRule(u, req.ResourceType, req.SubPrice); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}
