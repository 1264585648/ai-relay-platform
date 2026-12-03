package service

import (
	"errors"
	"fmt"
	"math"
	"time"

	"ai-relay-platform/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type LedgerService struct {
	db      *gorm.DB
	authSvc *AuthService
}

type TokenUsage struct {
	InputTokens  int64
	OutputTokens int64
	CacheTokens  int64
}

func NewLedgerService(db *gorm.DB, authSvc *AuthService) *LedgerService {
	return &LedgerService{db: db, authSvc: authSvc}
}

// RecordUsageAndSplit settles incremental USD consumption idempotently into pending accounts
// along the user -> agent spread hierarchy -> platform profit.
func (s *LedgerService) RecordUsageAndSplit(res *model.Resource, idempotencyKey string, prevUSD, currUSD float64) (*model.UsageRecord, error) {
	if res.CurrentUpstreamID == nil {
		return nil, errors.New("资源尚未绑定上游，无法记账")
	}
	deltaUSD := round6(currUSD - prevUSD)
	if deltaUSD <= 0 {
		return nil, nil
	}

	var existing model.UsageRecord
	if err := s.db.Where("idempotency_key = ?", idempotencyKey).First(&existing).Error; err == nil {
		return &existing, nil // Idempotent skip
	}

	var supplier model.User
	if err := s.db.First(&supplier, res.UserID).Error; err != nil {
		return nil, err
	}

	var pp model.PlatformPricing
	platformBasePrice := 0.45
	if err := s.db.Where("resource_type = ?", res.ResourceType).First(&pp).Error; err == nil {
		platformBasePrice = pp.BaseBuyPrice
	}

	upPrice := res.MatchedUpPrice
	if upPrice <= 0 {
		upPrice = platformBasePrice + 0.06
	}

	// Calculate spread along ancestor chain
	type agentCut struct {
		AgentID uint
		Amount  float64
		Spread  float64
	}
	var cuts []agentCut
	currentPrice := platformBasePrice
	ancestors := ParseAncestorIDs(supplier.AncestorPath)
	for _, aid := range ancestors {
		var rule model.AgentPricingRule
		if err := s.db.Where("agent_id = ? AND resource_type = ?", aid, res.ResourceType).First(&rule).Error; err == nil {
			if rule.SubPrice > 0 && rule.SubPrice < currentPrice {
				spread := round6(currentPrice - rule.SubPrice)
				cuts = append(cuts, agentCut{
					AgentID: aid,
					Spread:  spread,
					Amount:  round6(deltaUSD * spread),
				})
				currentPrice = rule.SubPrice
			}
		}
	}

	supplierPrice := currentPrice
	grossCNY := round6(deltaUSD * upPrice)
	supplierCNY := round6(deltaUSD * supplierPrice)
	var totalAgentCNY float64
	for _, c := range cuts {
		totalAgentCNY = round6(totalAgentCNY + c.Amount)
	}
	platformProfit := round6(grossCNY - supplierCNY - totalAgentCNY)

	var record model.UsageRecord
	err := s.db.Transaction(func(tx *gorm.DB) error {
		record = model.UsageRecord{
			ResourceID:       res.ID,
			UserID:           res.UserID,
			UpstreamID:       *res.CurrentUpstreamID,
			IdempotencyKey:   idempotencyKey,
			PrevTotalUSD:     prevUSD,
			CurrTotalUSD:     currUSD,
			DeltaUSD:         deltaUSD,
			UpstreamPrice:    upPrice,
			GrossCNY:         grossCNY,
			SupplierCNY:      supplierCNY,
			AgentCommission:  totalAgentCNY,
			PlatformProfit:   platformProfit,
			SettlementStatus: "pending",
		}
		if err := tx.Create(&record).Error; err != nil {
			return err
		}

		refID := fmt.Sprintf("usage_%d", record.ID)
		// Credit supplier pending balance (T+N freeze)
		if err := s.creditAccount(tx, res.UserID, model.AccTypePending, supplierCNY, "usage_earn", refID,
			fmt.Sprintf("资源#%d 跑量 $%.2f @ %.3f元/刀 (冻结待结算)", res.ID, deltaUSD, supplierPrice)); err != nil {
			return err
		}
		// Credit each agent's spread commission to pending balance
		for _, c := range cuts {
			if c.Amount > 0 {
				if err := s.creditAccount(tx, c.AgentID, model.AccTypePending, c.Amount, "agent_spread", refID,
					fmt.Sprintf("下级 %s 资源#%d 级差佣金 $%.2f × %.3f", supplier.Username, res.ID, deltaUSD, c.Spread)); err != nil {
					return err
				}
			}
		}
		// Credit platform profit
		if platformProfit > 0 {
			if err := s.creditAccount(tx, 0, model.AccTypePlatform, platformProfit, "platform_profit", refID,
				fmt.Sprintf("资源#%d 上游差价毛利", res.ID)); err != nil {
				return err
			}
		}

		// Increase upstream unsettled exposure
		if err := tx.Model(&model.Upstream{}).Where("id = ?", *res.CurrentUpstreamID).
			Update("unsettled_amount", gorm.Expr("unsettled_amount + ?", grossCNY)).Error; err != nil {
			return err
		}

		// Update resource totals
		now := time.Now()
		return tx.Model(&model.Resource{}).Where("id = ?", res.ID).Updates(map[string]any{
			"total_consumed_usd": currUSD,
			"total_earned_cny":   gorm.Expr("total_earned_cny + ?", supplierCNY),
			"last_polled_at":     &now,
		}).Error
	})
	return &record, err
}

func (s *LedgerService) RecordUsageAndSplitWithTokens(res *model.Resource, idempotencyKey string, prevUSD, currUSD float64, usage TokenUsage) (*model.UsageRecord, error) {
	record, err := s.RecordUsageAndSplit(res, idempotencyKey, prevUSD, currUSD)
	if err != nil || record == nil {
		return record, err
	}
	if usage.InputTokens == 0 && usage.OutputTokens == 0 && usage.CacheTokens == 0 {
		return record, nil
	}
	err = s.db.Model(&model.UsageRecord{}).Where("id = ?", record.ID).Updates(map[string]any{
		"input_tokens":  usage.InputTokens,
		"output_tokens": usage.OutputTokens,
		"cache_tokens":  usage.CacheTokens,
	}).Error
	if err == nil {
		record.InputTokens = usage.InputTokens
		record.OutputTokens = usage.OutputTokens
		record.CacheTokens = usage.CacheTokens
	}
	return record, err
}

// SettlePendingBalances moves only usage records whose upstream settlement
// cycle has elapsed. It leaves newer pending records and their exposure intact.
func (s *LedgerService) SettlePendingBalances() (int, float64, error) {
	return s.SettlePendingBalancesWithOption(false)
}

// SettlePendingBalancesWithOption settles pending usage records. When forceAll is true
// (admin manual demo/override), settlement cycle checks are bypassed.
func (s *LedgerService) SettlePendingBalancesWithOption(forceAll bool) (int, float64, error) {
	count := 0
	total := 0.0
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var records []model.UsageRecord
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("settlement_status = ?", "pending").Order("id asc").Find(&records).Error; err != nil {
			return err
		}
		now := time.Now()
		for _, record := range records {
			if !forceAll {
				var upstream model.Upstream
				if err := tx.First(&upstream, record.UpstreamID).Error; err != nil {
					return err
				}
				cycleDays := upstream.SettlementCycleDays
				if cycleDays < 0 {
					cycleDays = 0
				}
				if record.CreatedAt.Add(time.Duration(cycleDays) * 24 * time.Hour).After(now) {
					continue
				}
			}
			var entries []model.LedgerEntry
			if err := tx.Where("ref_id = ? AND direction = ? AND account_type = ?", fmt.Sprintf("usage_%d", record.ID), "credit", model.AccTypePending).Find(&entries).Error; err != nil {
				return err
			}
			settledAmount := 0.0
			for _, entry := range entries {
				moved, err := s.movePendingToAvailable(tx, entry.UserID, entry.Amount, fmt.Sprintf("settle_usage_%d", record.ID))
				if err != nil {
					return err
				}
				settledAmount = round6(settledAmount + moved)
			}
			if err := tx.Model(&record).Updates(map[string]any{"settlement_status": "settled"}).Error; err != nil {
				return err
			}
			if record.GrossCNY > 0 {
				if err := tx.Model(&model.Upstream{}).Where("id = ?", record.UpstreamID).Update("unsettled_amount", gorm.Expr("CASE WHEN unsettled_amount > ? THEN unsettled_amount - ? ELSE 0 END", record.GrossCNY, record.GrossCNY)).Error; err != nil {
					return err
				}
			}
			count++
			total = round6(total + settledAmount)
		}
		return nil
	})
	return count, total, err
}

func (s *LedgerService) movePendingToAvailable(tx *gorm.DB, userID uint, amount float64, refID string) (float64, error) {
	amount = round6(amount)
	if amount <= 0 {
		return 0, nil
	}
	var pending model.LedgerAccount
	if err := tx.Where("user_id = ? AND account_type = ?", userID, model.AccTypePending).First(&pending).Error; err != nil {
		return 0, err
	}
	move := math.Min(amount, round6(pending.Balance))
	if move <= 0 {
		return 0, nil
	}
	if err := s.debitAccount(tx, userID, model.AccTypePending, move, "settle_unfreeze", refID, "T+N 对账确认，冻结收益转可提现"); err != nil {
		return 0, err
	}
	if err := s.creditAccount(tx, userID, model.AccTypeAvailable, move, "settle_unfreeze", refID, "T+N 对账确认，可提现余额到账"); err != nil {
		return 0, err
	}
	return move, nil
}

// ClawbackUsage applies a cumulative target reduction to a usage record. It
// consumes frozen balance first and then available balance, all in one
// transaction. Repeating the same target is idempotent.
func (s *LedgerService) ClawbackUsage(usageID uint, amount float64, reason string) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		var record model.UsageRecord
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&record, usageID).Error; err != nil {
			return errors.New("用量记录不存在")
		}
		maxAmount := round6(record.SupplierCNY + record.AgentCommission)
		if amount <= 0 || amount > maxAmount {
			amount = maxAmount
		}
		amount = round6(amount)
		if amount <= record.ClawbackCNY {
			return nil
		}
		remaining := round6(amount - record.ClawbackCNY)
		var credits []model.LedgerEntry
		if err := tx.Where("ref_id = ? AND direction = ? AND account_type = ?", fmt.Sprintf("usage_%d", record.ID), "credit", model.AccTypePending).Find(&credits).Error; err != nil {
			return err
		}
		for _, credit := range credits {
			if remaining <= 0 {
				break
			}
			debit := math.Min(remaining, credit.Amount)
			moved, err := s.debitAvailableBalances(tx, credit.UserID, debit, fmt.Sprintf("clawback_usage_%d", record.ID), reason)
			if err != nil {
				return err
			}
			remaining = round6(remaining - moved)
		}
		if remaining > 0 {
			return errors.New("冻结和可提现余额不足，无法完成冲正")
		}
		if err := tx.Model(&record).Update("clawback_cny", gorm.Expr("clawback_cny + ?", amount-record.ClawbackCNY)).Error; err != nil {
			return err
		}
		if amount >= maxAmount {
			if err := tx.Model(&record).Update("settlement_status", "clawed_back").Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *LedgerService) debitAvailableBalances(tx *gorm.DB, userID uint, amount float64, refID, reason string) (float64, error) {
	amount = round6(amount)
	if amount <= 0 {
		return 0, nil
	}
	remaining := amount
	var pending model.LedgerAccount
	if err := tx.Where("user_id = ? AND account_type = ?", userID, model.AccTypePending).First(&pending).Error; err == nil {
		move := math.Min(remaining, pending.Balance)
		if move > 0 {
			if err := s.debitAccount(tx, userID, model.AccTypePending, move, "clawback", refID, reason); err != nil {
				return 0, err
			}
			remaining = round6(remaining - move)
		}
	}
	if remaining > 0 {
		if err := s.debitAccount(tx, userID, model.AccTypeAvailable, remaining, "clawback", refID, reason); err != nil {
			return 0, err
		}
	}
	return amount, nil
}

func (s *LedgerService) CreateWithdrawal(user *model.User, amount float64, channel, address string) (*model.Withdrawal, error) {
	amount = round6(amount)
	if amount < 1 {
		return nil, errors.New("最低提现金额为 1.00 元")
	}
	var w model.Withdrawal
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var avail model.LedgerAccount
		if err := tx.Where("user_id = ? AND account_type = ?", user.ID, model.AccTypeAvailable).First(&avail).Error; err != nil {
			return errors.New("未找到资金账户")
		}
		if avail.Balance < amount {
			return fmt.Errorf("可提现余额不足 (当前 %.2f 元)", avail.Balance)
		}
		w = model.Withdrawal{
			UserID:        user.ID,
			Username:      user.Username,
			Amount:        amount,
			Channel:       channel,
			PayoutAddress: address,
			Status:        "pending",
		}
		if err := tx.Create(&w).Error; err != nil {
			return err
		}
		refID := fmt.Sprintf("wd_%d", w.ID)
		if err := s.debitAccount(tx, user.ID, model.AccTypeAvailable, amount, "withdraw_lock", refID, "发起提现，锁定可用余额"); err != nil {
			return err
		}
		return s.creditAccount(tx, user.ID, model.AccTypeWithdrawing, amount, "withdraw_lock", refID, "提现审批锁定中")
	})
	return &w, err
}

func (s *LedgerService) ReviewWithdrawal(adminID, withdrawalID uint, approve bool, txHash, remark string) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		var w model.Withdrawal
		if err := tx.First(&w, withdrawalID).Error; err != nil {
			return errors.New("提现单不存在")
		}
		if w.Status != "pending" {
			return errors.New("该提现单已处理")
		}
		now := time.Now()
		refID := fmt.Sprintf("wd_%d", w.ID)
		if approve {
			if err := s.debitAccount(tx, w.UserID, model.AccTypeWithdrawing, w.Amount, "withdraw_paid", refID, "提现审核通过已打款 "+txHash); err != nil {
				return err
			}
			return tx.Model(&w).Updates(map[string]any{
				"status":      "paid",
				"tx_hash":     txHash,
				"remark":      remark,
				"reviewed_by": adminID,
				"reviewed_at": &now,
			}).Error
		}
		// Reject: return funds from withdrawing back to available
		if err := s.debitAccount(tx, w.UserID, model.AccTypeWithdrawing, w.Amount, "withdraw_reject", refID, "提现驳回解锁"); err != nil {
			return err
		}
		if err := s.creditAccount(tx, w.UserID, model.AccTypeAvailable, w.Amount, "withdraw_reject", refID, "提现驳回退回可用余额: "+remark); err != nil {
			return err
		}
		return tx.Model(&w).Updates(map[string]any{
			"status":      "rejected",
			"remark":      remark,
			"reviewed_by": adminID,
			"reviewed_at": &now,
		}).Error
	})
}

func (s *LedgerService) GetUserAccounts(userID uint) (map[string]float64, error) {
	var accounts []model.LedgerAccount
	if err := s.db.Where("user_id = ?", userID).Find(&accounts).Error; err != nil {
		return nil, err
	}
	res := map[string]float64{
		model.AccTypePending:     0,
		model.AccTypeAvailable:   0,
		model.AccTypeWithdrawing: 0,
	}
	for _, a := range accounts {
		res[a.AccountType] = round6(a.Balance)
	}
	return res, nil
}

func (s *LedgerService) creditAccount(tx *gorm.DB, userID uint, accType string, amount float64, bizType, refID, remark string) error {
	var acc model.LedgerAccount
	if err := tx.Where("user_id = ? AND account_type = ?", userID, accType).First(&acc).Error; err != nil {
		acc = model.LedgerAccount{UserID: userID, AccountType: accType, Balance: 0}
		if err := tx.Create(&acc).Error; err != nil {
			return err
		}
	}
	newBal := round6(acc.Balance + amount)
	if err := tx.Model(&acc).Update("balance", newBal).Error; err != nil {
		return err
	}
	return tx.Create(&model.LedgerEntry{
		UserID:       userID,
		AccountType:  accType,
		Direction:    "credit",
		Amount:       amount,
		BalanceAfter: newBal,
		BizType:      bizType,
		RefID:        refID,
		Remark:       remark,
	}).Error
}

func (s *LedgerService) debitAccount(tx *gorm.DB, userID uint, accType string, amount float64, bizType, refID, remark string) error {
	var acc model.LedgerAccount
	if err := tx.Where("user_id = ? AND account_type = ?", userID, accType).First(&acc).Error; err != nil {
		return errors.New("资金账户不存在")
	}
	newBal := round6(acc.Balance - amount)
	if newBal < -0.0001 {
		return errors.New("账户余额不足")
	}
	if newBal < 0 {
		newBal = 0
	}
	if err := tx.Model(&acc).Update("balance", newBal).Error; err != nil {
		return err
	}
	return tx.Create(&model.LedgerEntry{
		UserID:       userID,
		AccountType:  accType,
		Direction:    "debit",
		Amount:       amount,
		BalanceAfter: newBal,
		BizType:      bizType,
		RefID:        refID,
		Remark:       remark,
	}).Error
}

func round6(v float64) float64 {
	return math.Round(v*1e6) / 1e6
}
