package service

import (
	"errors"
	"fmt"
	"math"
	"time"

	"ai-relay-platform/internal/model"

	"gorm.io/gorm"
)

type LedgerService struct {
	db      *gorm.DB
	authSvc *AuthService
}

func NewLedgerService(db *gorm.DB, authSvc *AuthService) *LedgerService {
	return &LedgerService{db: db, authSvc: authSvc}
}

// RecordUsageAndSplit settles incremental USD consumption idempotently into pending accounts
// along the user -> agent spread hierarchy -> platform profit.
func (s *LedgerService) RecordUsageAndSplit(res *model.Resource, idempotencyKey string, prevUSD, currUSD float64) (*model.UsageRecord, error) {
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

// SettlePendingBalances unfreezes all pending balances into available balances (simulates T+N upstream reconciliation)
func (s *LedgerService) SettlePendingBalances() (int, float64, error) {
	var pendingAccounts []model.LedgerAccount
	if err := s.db.Where("account_type = ? AND balance > 0", model.AccTypePending).Find(&pendingAccounts).Error; err != nil {
		return 0, 0, err
	}
	count := 0
	total := 0.0
	err := s.db.Transaction(func(tx *gorm.DB) error {
		for _, acc := range pendingAccounts {
			amt := round6(acc.Balance)
			if amt <= 0 {
				continue
			}
			refID := fmt.Sprintf("settle_%d_%d", acc.UserID, time.Now().Unix())
			if err := s.debitAccount(tx, acc.UserID, model.AccTypePending, amt, "settle_unfreeze", refID, "T+N 对账确认，冻结收益转可提现"); err != nil {
				return err
			}
			if err := s.creditAccount(tx, acc.UserID, model.AccTypeAvailable, amt, "settle_unfreeze", refID, "T+N 对账确认，可提现余额到账"); err != nil {
				return err
			}
			count++
			total = round6(total + amt)
		}
		// Mark pending usage records as settled & reset upstream unsettled exposure
		tx.Model(&model.UsageRecord{}).Where("settlement_status = ?", "pending").Update("settlement_status", "settled")
		tx.Model(&model.Upstream{}).Where("unsettled_amount > 0").Update("unsettled_amount", 0)
		return nil
	})
	return count, total, err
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
