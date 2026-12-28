package handler

import (
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"ai-relay-platform/internal/config"
	"ai-relay-platform/internal/model"
	"ai-relay-platform/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// SupplierHandler serves the supplier-facing dashboard. Everything it returns
// is scoped to the current user and never exposes upstream identities,
// upstream prices, platform base prices or virtual keys.
type SupplierHandler struct {
	db      *gorm.DB
	cfg     *config.Config
	authSvc *service.AuthService
}

func NewSupplierHandler(db *gorm.DB, cfg *config.Config, authSvc *service.AuthService) *SupplierHandler {
	return &SupplierHandler{db: db, cfg: cfg, authSvc: authSvc}
}

const (
	HeatHot        = "hot"
	HeatNormal     = "normal"
	HeatNearlyFull = "nearly_full"
	HeatPaused     = "paused"
)

// ClassifyHeat maps aggregated remaining demand to a public label.
func ClassifyHeat(demand, remaining int) string {
	if demand <= 0 || remaining <= 0 {
		return HeatPaused
	}
	ratio := float64(remaining) / float64(demand)
	switch {
	case ratio >= 0.60:
		return HeatHot
	case ratio >= 0.15:
		return HeatNormal
	default:
		return HeatNearlyFull
	}
}

var friendlyStatus = map[string]string{
	model.ResStatusRunning:   "运行中，正在跑量",
	model.ResStatusIdlePool:  "已通过校验，等待分配（当前可能暂无收货缺口）",
	model.ResStatusCooldown:  "触发限流，冷却中，稍后自动恢复",
	model.ResStatusExhausted: "额度已耗尽，历史收益照常结算",
	model.ResStatusBanned:    "账号已被封禁或失效，历史收益照常结算",
	model.ResStatusRetired:   "已下架，历史收益照常结算",
	model.ResStatusInvalid:   "凭证无效，请检查后重新提交",
}

// FriendlyStatus returns a supplier-safe status description.
func FriendlyStatus(status string) string {
	if msg, ok := friendlyStatus[status]; ok {
		return msg
	}
	return "处理中"
}

// SanitizeResourceForSupplier strips upstream-identifying and gateway fields.
func SanitizeResourceForSupplier(r *model.Resource) {
	r.VirtualKey = ""
	r.UpstreamName = ""
	r.UpstreamChannelID = ""
	r.CurrentUpstreamID = nil
	r.MatchedUpPrice = 0
	r.SyncMode = ""
	r.UpstreamReportedUSD = 0
	r.ReconcileBaseUSD = 0
	r.ReconcileAlert = false
	r.StatusMessage = FriendlyStatus(r.Status)
}

type trendPoint struct {
	Date        string  `json:"date"`
	EarnedCNY   float64 `json:"earned_cny"`
	ConsumedUSD float64 `json:"consumed_usd"`
}

type recentItem struct {
	Time   time.Time `json:"time"`
	Kind   string    `json:"kind"` // earn | spread | unlock | withdraw | refund | clawback
	Text   string    `json:"text"`
	Amount float64   `json:"amount"`
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

func (h *SupplierHandler) Overview(c *gin.Context) {
	u := CurrentUser(c)
	now := time.Now()
	loc := now.Location()
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	yesterdayStart := todayStart.AddDate(0, 0, -1)
	trendStart := todayStart.AddDate(0, 0, -6)

	// ---- Onboarding flags
	var resCount, usageCount, wdCount int64
	h.db.Model(&model.Resource{}).Where("user_id = ?", u.ID).Count(&resCount)
	h.db.Model(&model.UsageRecord{}).Where("user_id = ?", u.ID).Count(&usageCount)
	h.db.Model(&model.Withdrawal{}).Where("user_id = ?", u.ID).Count(&wdCount)

	// ---- Usage in the last 7 days (aggregated in Go for driver-agnostic date bucketing)
	var usages []model.UsageRecord
	h.db.Select("supplier_cny", "delta_usd", "created_at").
		Where("user_id = ? AND created_at >= ?", u.ID, yesterdayStart.AddDate(0, 0, -6)).
		Find(&usages)
	buckets := map[string]*trendPoint{}
	trend := make([]trendPoint, 0, 7)
	for i := 0; i < 7; i++ {
		d := trendStart.AddDate(0, 0, i).Format("2006-01-02")
		trend = append(trend, trendPoint{Date: d})
	}
	for i := range trend {
		buckets[trend[i].Date] = &trend[i]
	}
	var todayEarned, yesterdayEarned float64
	for _, rec := range usages {
		t := rec.CreatedAt.In(loc)
		if b, ok := buckets[t.Format("2006-01-02")]; ok {
			b.EarnedCNY += rec.SupplierCNY
			b.ConsumedUSD += rec.DeltaUSD
		}
		if !t.Before(todayStart) {
			todayEarned += rec.SupplierCNY
		} else if !t.Before(yesterdayStart) {
			yesterdayEarned += rec.SupplierCNY
		}
	}
	for i := range trend {
		trend[i].EarnedCNY = round2(trend[i].EarnedCNY)
		trend[i].ConsumedUSD = round2(trend[i].ConsumedUSD)
	}

	// ---- Pool status
	type statusCount struct {
		Status string
		N      int64
	}
	var counts []statusCount
	h.db.Model(&model.Resource{}).Select("status, COUNT(*) AS n").Where("user_id = ?", u.ID).Group("status").Scan(&counts)
	pool := map[string]int64{
		model.ResStatusRunning: 0, model.ResStatusCooldown: 0, model.ResStatusIdlePool: 0,
		model.ResStatusExhausted: 0, model.ResStatusBanned: 0, model.ResStatusRetired: 0,
	}
	var total int64
	for _, sc := range counts {
		key := sc.Status
		if key == model.ResStatusInvalid {
			key = model.ResStatusBanned
		}
		if _, ok := pool[key]; ok {
			pool[key] += sc.N
		}
		total += sc.N
	}
	attentionStatuses := []string{model.ResStatusBanned, model.ResStatusInvalid, model.ResStatusIdlePool, model.ResStatusCooldown}
	var attentionRes []model.Resource
	h.db.Where("user_id = ? AND status IN ?", u.ID, attentionStatuses).Order("updated_at desc").Limit(10).Find(&attentionRes)
	var attentionTotal int64
	h.db.Model(&model.Resource{}).Where("user_id = ? AND status IN ?", u.ID, attentionStatuses).Count(&attentionTotal)
	attention := make([]gin.H, 0, len(attentionRes))
	for _, r := range attentionRes {
		attention = append(attention, gin.H{
			"id": r.ID, "resource_type": r.ResourceType, "masked_credential": r.MaskedCredential,
			"status": r.Status, "hint": FriendlyStatus(r.Status),
		})
	}

	// ---- Balances & next unlock
	accounts := map[string]float64{}
	var accs []model.LedgerAccount
	h.db.Where("user_id = ?", u.ID).Find(&accs)
	for _, a := range accs {
		accounts[a.AccountType] = round2(a.Balance)
	}
	var nextUnlock *time.Time
	var pendingRecs []model.UsageRecord
	h.db.Select("upstream_id", "created_at").Where("user_id = ? AND settlement_status = ?", u.ID, "pending").
		Order("created_at asc").Limit(50).Find(&pendingRecs)
	if len(pendingRecs) > 0 {
		cycles := map[uint]int{}
		for _, rec := range pendingRecs {
			cycle, ok := cycles[rec.UpstreamID]
			if !ok {
				var up model.Upstream
				if err := h.db.Select("settlement_cycle_days").First(&up, rec.UpstreamID).Error; err == nil {
					cycle = up.SettlementCycleDays
				}
				cycles[rec.UpstreamID] = cycle
			}
			t := rec.CreatedAt.Add(time.Duration(cycle) * 24 * time.Hour)
			if nextUnlock == nil || t.Before(*nextUnlock) {
				nextUnlock = &t
			}
		}
	}

	// ---- Market: my price + aggregated public demand heat + guide + settle_days
	var activeUps []model.Upstream
	h.db.Select("id", "settlement_cycle_days").Where("status = ?", "active").Find(&activeUps)
	activeIDs := make([]uint, 0, len(activeUps))
	upCycle := map[uint]int{}
	for _, up := range activeUps {
		activeIDs = append(activeIDs, up.ID)
		upCycle[up.ID] = up.SettlementCycleDays
	}
	type demand struct {
		total, remaining int
		minSettleDays    int
	}
	demands := map[string]*demand{}
	if len(activeIDs) > 0 {
		var quotes []model.UpstreamQuote
		h.db.Select("upstream_id", "resource_type", "demand_quota", "filled_quota").Where("upstream_id IN ?", activeIDs).Find(&quotes)
		for _, q := range quotes {
			d := demands[q.ResourceType]
			if d == nil {
				d = &demand{minSettleDays: 99}
				demands[q.ResourceType] = d
			}
			d.total += q.DemandQuota
			if rem := q.DemandQuota - q.FilledQuota; rem > 0 {
				d.remaining += rem
			}
			if cyc := upCycle[q.UpstreamID]; cyc >= 0 && cyc < d.minSettleDays {
				d.minSettleDays = cyc
			}
		}
	}
	var pricings []model.PlatformPricing
	h.db.Order("id asc").Find(&pricings)
	pricingMap := map[string]model.PlatformPricing{}
	myPriceMap := map[string]float64{}
	market := make([]gin.H, 0, len(pricings))
	for _, p := range pricings {
		pricingMap[p.ResourceType] = p
		myPrice := h.authSvc.GetEffectiveBuyPrice(u, p.ResourceType)
		myPriceMap[p.ResourceType] = myPrice
		heat := HeatPaused
		settleDays := 1
		if d := demands[p.ResourceType]; d != nil {
			heat = ClassifyHeat(d.total, d.remaining)
			if d.minSettleDays < 99 {
				settleDays = d.minSettleDays
			}
		}
		market = append(market, gin.H{
			"resource_type": p.ResourceType,
			"display_name":  p.DisplayName,
			"category":      p.Category,
			"my_price":      myPrice,
			"heat":          heat,
			"settle_days":   settleDays,
			"guide":         p.Guide,
		})
	}

	// ---- Price changes (adjusted to supplier's effective price; never leaks raw platform price)
	ancestorSet := map[uint]bool{}
	for _, aid := range service.ParseAncestorIDs(u.AncestorPath) {
		ancestorSet[aid] = true
	}
	var rawLogs []model.PriceChangeLog
	h.db.Order("id desc").Limit(30).Find(&rawLogs)
	priceChanges := make([]gin.H, 0, 10)
	for _, l := range rawLogs {
		if l.Scope == "agent" {
			if l.AgentID == nil || !ancestorSet[*l.AgentID] {
				continue
			}
		}
		p := pricingMap[l.ResourceType]
		displayName := p.DisplayName
		if displayName == "" {
			displayName = l.ResourceType
		}
		oldEff := l.OldPrice
		newEff := l.NewPrice
		if l.Scope == "platform" {
			// Shift by supplier's current spread so supplier only sees their effective price delta
			delta := l.NewPrice - l.OldPrice
			curEff := myPriceMap[l.ResourceType]
			if curEff > 0 {
				newEff = curEff
				oldEff = math.Max(0, math.Round((curEff-delta)*1000)/1000)
			}
		}
		priceChanges = append(priceChanges, gin.H{
			"id":            l.ID,
			"resource_type": l.ResourceType,
			"display_name":  displayName,
			"old_price":     oldEff,
			"new_price":     newEff,
			"reason":        l.Reason,
			"created_at":    l.CreatedAt,
		})
		if len(priceChanges) >= 8 {
			break
		}
	}

	// ---- Active announcements
	var anns []model.Announcement
	h.db.Where("active = ?", true).Order("id desc").Limit(6).Find(&anns)
	announcements := make([]gin.H, 0, len(anns))
	for _, a := range anns {
		announcements = append(announcements, gin.H{
			"id":         a.ID,
			"title":      a.Title,
			"content":    a.Content,
			"level":      a.Level,
			"created_at": a.CreatedAt,
		})
	}

	settleFX := 6.72
	if h.cfg != nil && h.cfg.SettleFX > 0 {
		settleFX = h.cfg.SettleFX
	}

	// ---- Recent activity (own ledger only, friendly wording)
	var entries []model.LedgerEntry
	h.db.Where("user_id = ? AND account_type IN ?", u.ID, []string{model.AccTypePending, model.AccTypeAvailable, model.AccTypeWithdrawing}).
		Order("id desc").Limit(40).Find(&entries)
	recent := make([]recentItem, 0, 10)
	for _, e := range entries {
		item, ok := toRecentItem(e)
		if !ok {
			continue
		}
		recent = append(recent, item)
		if len(recent) >= 10 {
			break
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"settle_fx":  settleFX,
		"onboarding": gin.H{"has_resource": resCount > 0, "has_earning": usageCount > 0, "has_withdrawal": wdCount > 0},
		"kpi": gin.H{
			"today_earned_cny":     round2(todayEarned),
			"yesterday_earned_cny": round2(yesterdayEarned),
			"running":              pool[model.ResStatusRunning],
			"total":                total,
			"attention":            attentionTotal,
			"pending_cny":          accounts[model.AccTypePending],
			"available_cny":        accounts[model.AccTypeAvailable],
			"withdrawing_cny":      accounts[model.AccTypeWithdrawing],
			"next_unlock_at":       nextUnlock,
		},
		"market":        market,
		"pool":          pool,
		"attention":     attention,
		"trend":         trend,
		"recent":        recent,
		"price_changes": priceChanges,
		"announcements": announcements,
	})
}

func (h *SupplierHandler) ListAnnouncements(c *gin.Context) {
	var list []model.Announcement
	h.db.Order("id desc").Limit(30).Find(&list)
	c.JSON(http.StatusOK, gin.H{"announcements": list})
}

func (h *SupplierHandler) CreateAnnouncement(c *gin.Context) {
	var req struct {
		Title   string `json:"title" binding:"required"`
		Content string `json:"content" binding:"required"`
		Level   string `json:"level"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请填写公告标题和内容"})
		return
	}
	level := req.Level
	if level != "warning" && level != "urgent" {
		level = "info"
	}
	ann := model.Announcement{
		Title:   strings.TrimSpace(req.Title),
		Content: strings.TrimSpace(req.Content),
		Level:   level,
		Active:  true,
	}
	if err := h.db.Create(&ann).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"announcement": ann})
}

func (h *SupplierHandler) DeleteAnnouncement(c *gin.Context) {
	id := c.Param("id")
	h.db.Delete(&model.Announcement{}, id)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *SupplierHandler) UpdatePlatformPricing(c *gin.Context) {
	var req struct {
		ResourceType string  `json:"resource_type" binding:"required"`
		BaseBuyPrice float64 `json:"base_buy_price" binding:"required"`
		Guide        *string `json:"guide"`
		Reason       string  `json:"reason"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.BaseBuyPrice <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数无效"})
		return
	}
	var p model.PlatformPricing
	if err := h.db.Where("resource_type = ?", req.ResourceType).First(&p).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "资源类型不存在"})
		return
	}
	oldPrice := p.BaseBuyPrice
	updates := map[string]any{"base_buy_price": req.BaseBuyPrice}
	if req.Guide != nil {
		updates["guide"] = strings.TrimSpace(*req.Guide)
	}
	if err := h.db.Model(&p).Updates(updates).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if oldPrice != req.BaseBuyPrice {
		reason := strings.TrimSpace(req.Reason)
		if reason == "" {
			reason = "平台调整收货基准价"
		}
		h.db.Create(&model.PriceChangeLog{
			Scope:        "platform",
			ResourceType: req.ResourceType,
			OldPrice:     oldPrice,
			NewPrice:     req.BaseBuyPrice,
			Reason:       reason,
		})
	}
	h.db.First(&p, p.ID)
	c.JSON(http.StatusOK, gin.H{"pricing": p})
}

// toRecentItem converts a ledger entry into supplier-friendly wording. Only the
// user-visible side of each movement is kept (e.g. the "unlock" credit, not
// the matching pending debit).
func toRecentItem(e model.LedgerEntry) (recentItem, bool) {
	item := recentItem{Time: e.CreatedAt, Amount: round2(e.Amount)}
	switch {
	case e.BizType == "usage_earn" && e.Direction == "credit":
		item.Kind, item.Text = "earn", strings.Replace(e.Remark, " (冻结待结算)", "", 1)+"（冻结中）"
	case e.BizType == "agent_spread" && e.Direction == "credit":
		item.Kind, item.Text = "spread", e.Remark
	case e.BizType == "settle_unfreeze" && e.AccountType == model.AccTypeAvailable:
		item.Kind, item.Text = "unlock", "T+N 对账完成，转入可提现"
	case e.BizType == "withdraw_lock" && e.AccountType == model.AccTypeWithdrawing:
		item.Kind, item.Text, item.Amount = "withdraw", "发起提现，审核中", -item.Amount
	case e.BizType == "withdraw_paid":
		item.Kind, item.Text, item.Amount = "withdraw", "提现已打款", -item.Amount
	case e.BizType == "withdraw_reject" && e.AccountType == model.AccTypeAvailable:
		item.Kind, item.Text = "refund", "提现被驳回，已退回可提现"
	case e.BizType == "clawback":
		item.Kind, item.Text, item.Amount = "clawback", fmt.Sprintf("风控冲正：%s", e.Remark), -item.Amount
	default:
		return item, false
	}
	return item, true
}
