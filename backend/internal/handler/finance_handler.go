package handler

import (
	"net/http"
	"strconv"

	"ai-relay-platform/internal/model"
	"ai-relay-platform/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type FinanceHandler struct {
	db        *gorm.DB
	ledgerSvc *service.LedgerService
}

func NewFinanceHandler(db *gorm.DB, ledgerSvc *service.LedgerService) *FinanceHandler {
	return &FinanceHandler{db: db, ledgerSvc: ledgerSvc}
}

func (h *FinanceHandler) Overview(c *gin.Context) {
	u := CurrentUser(c)
	accounts, _ := h.ledgerSvc.GetUserAccounts(u.ID)

	var entries []model.LedgerEntry
	q := h.db.Order("id desc").Limit(60)
	if u.Role != model.RoleAdmin {
		q = q.Where("user_id = ?", u.ID)
	}
	q.Find(&entries)

	var withdrawals []model.Withdrawal
	wq := h.db.Order("id desc").Limit(40)
	if u.Role != model.RoleAdmin {
		wq = wq.Where("user_id = ?", u.ID)
	}
	wq.Find(&withdrawals)

	var usageRecords []model.UsageRecord
	uq := h.db.Order("id desc").Limit(50)
	if u.Role != model.RoleAdmin {
		uq = uq.Where("user_id = ?", u.ID)
	}
	uq.Find(&usageRecords)
	if u.Role != model.RoleAdmin {
		// Upstream price, gross and platform/agent cuts reveal margins.
		for i := range usageRecords {
			usageRecords[i].UpstreamID = 0
			usageRecords[i].UpstreamPrice = 0
			usageRecords[i].GrossCNY = 0
			usageRecords[i].AgentCommission = 0
			usageRecords[i].PlatformProfit = 0
		}
	}

	var platformProfit float64
	if u.Role == model.RoleAdmin {
		var pAcc model.LedgerAccount
		if err := h.db.Where("user_id = 0 AND account_type = ?", model.AccTypePlatform).First(&pAcc).Error; err == nil {
			platformProfit = pAcc.Balance
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"accounts":        accounts,
		"platform_profit": platformProfit,
		"ledger_entries":  entries,
		"withdrawals":     withdrawals,
		"usage_records":   usageRecords,
	})
}

func (h *FinanceHandler) TriggerSettlement(c *gin.Context) {
	var req struct {
		ForceAll bool `json:"force_all"`
	}
	_ = c.ShouldBindJSON(&req)
	count, total, err := h.ledgerSvc.SettlePendingBalancesWithOption(req.ForceAll)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"settled_accounts": count,
		"settled_amount":   total,
	})
}

func (h *FinanceHandler) Clawback(c *gin.Context) {
	var req struct {
		UsageID uint    `json:"usage_id" binding:"required"`
		Amount  float64 `json:"amount"`
		Reason  string  `json:"reason" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请填写完整的风控冲正参数"})
		return
	}
	if err := h.ledgerSvc.ClawbackUsage(req.UsageID, req.Amount, req.Reason); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *FinanceHandler) RequestWithdrawal(c *gin.Context) {
	u := CurrentUser(c)
	var req struct {
		Amount        float64 `json:"amount" binding:"required"`
		Channel       string  `json:"channel" binding:"required"`
		PayoutAddress string  `json:"payout_address" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请填写完整的提现信息"})
		return
	}
	w, err := h.ledgerSvc.CreateWithdrawal(u, req.Amount, req.Channel, req.PayoutAddress)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"withdrawal": w})
}

func (h *FinanceHandler) ReviewWithdrawal(c *gin.Context) {
	u := CurrentUser(c)
	id, _ := strconv.Atoi(c.Param("id"))
	var req struct {
		Approve bool   `json:"approve"`
		TxHash  string `json:"tx_hash"`
		Remark  string `json:"remark"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := h.ledgerSvc.ReviewWithdrawal(u.ID, uint(id), req.Approve, req.TxHash, req.Remark); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *FinanceHandler) DashboardStats(c *gin.Context) {
	u := CurrentUser(c)
	var totalRes, runningRes, totalUsers int64
	if u.Role == model.RoleAdmin {
		h.db.Model(&model.Resource{}).Count(&totalRes)
		h.db.Model(&model.Resource{}).Where("status = ?", model.ResStatusRunning).Count(&runningRes)
		h.db.Model(&model.User{}).Count(&totalUsers)
	} else {
		h.db.Model(&model.Resource{}).Where("user_id = ?", u.ID).Count(&totalRes)
		h.db.Model(&model.Resource{}).Where("user_id = ? AND status = ?", u.ID, model.ResStatusRunning).Count(&runningRes)
	}

	var totalUSD float64
	if u.Role == model.RoleAdmin {
		h.db.Model(&model.Resource{}).Select("COALESCE(SUM(total_consumed_usd), 0)").Scan(&totalUSD)
	} else {
		h.db.Model(&model.Resource{}).Where("user_id = ?", u.ID).Select("COALESCE(SUM(total_consumed_usd), 0)").Scan(&totalUSD)
	}

	accounts, _ := h.ledgerSvc.GetUserAccounts(u.ID)
	var reconcileAlerts int64
	aq := h.db.Model(&model.Resource{}).Where("reconcile_alert = ?", true)
	if u.Role != model.RoleAdmin {
		aq = aq.Where("user_id = ?", u.ID)
	}
	aq.Count(&reconcileAlerts)
	var platformProfit float64
	if u.Role == model.RoleAdmin {
		var pAcc model.LedgerAccount
		if err := h.db.Where("user_id = 0 AND account_type = ?", model.AccTypePlatform).First(&pAcc).Error; err == nil {
			platformProfit = pAcc.Balance
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"total_resources":   totalRes,
		"running_resources": runningRes,
		"total_users":       totalUsers,
		"total_usd":         totalUSD,
		"accounts":          accounts,
		"platform_profit":   platformProfit,
		"reconcile_alerts":  reconcileAlerts,
	})
}
