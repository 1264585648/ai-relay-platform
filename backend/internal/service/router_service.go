package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"sort"
	"time"

	"ai-relay-platform/internal/adapter"
	"ai-relay-platform/internal/config"
	"ai-relay-platform/internal/crypto"
	"ai-relay-platform/internal/model"

	"gorm.io/gorm"
)

type RouterService struct {
	db       *gorm.DB
	cfg      *config.Config
	registry *adapter.Registry
}

func NewRouterService(db *gorm.DB, cfg *config.Config, registry *adapter.Registry) *RouterService {
	return &RouterService{db: db, cfg: cfg, registry: registry}
}

type RouteCandidate struct {
	Upstream *model.Upstream
	Quote    *model.UpstreamQuote
	Score    float64
	Reason   string
}

func (s *RouterService) RefreshAllQuotes(ctx context.Context) (int, error) {
	var upstreams []model.Upstream
	if err := s.db.Where("status = ?", "active").Find(&upstreams).Error; err != nil {
		return 0, err
	}
	updated := 0
	for i := range upstreams {
		n, err := s.refreshUpstream(ctx, &upstreams[i])
		if err != nil {
			log.Printf("[RFQ] Upstream %s quote fetch error: %v", upstreams[i].Name, err)
			continue
		}
		updated += n
	}
	return updated, nil
}

// TestUpstream performs a live connectivity/auth check against one upstream
// (regardless of its status) by fetching its quotes, and stores any results.
func (s *RouterService) TestUpstream(ctx context.Context, upstreamID uint) (int, error) {
	var up model.Upstream
	if err := s.db.First(&up, upstreamID).Error; err != nil {
		return 0, errors.New("上游不存在")
	}
	return s.refreshUpstream(ctx, &up)
}

func (s *RouterService) refreshUpstream(ctx context.Context, upPtr *model.Upstream) (int, error) {
	up := *upPtr
	updated := 0
	{
		adp, err := s.registry.Get(up.AdapterType)
		if err != nil {
			return 0, err
		}
		cred := ""
		if up.EncryptedCredential != "" {
			cred, _ = crypto.DecryptAESGCM(s.cfg.MasterEncryptKey, up.EncryptedCredential)
		}
		quotes, err := adp.FetchQuotes(ctx, &up, cred)
		if err != nil {
			return 0, err
		}
		for _, q := range quotes {
			pricingMode := q.PricingMode
			if pricingMode == "" {
				pricingMode = "cny_per_usd"
			}
			fx := q.ExchangeRate
			if fx <= 0 {
				fx = 6.72
			}
			buyPrice := q.BuyPrice
			if buyPrice <= 0 && pricingMode == "discount" && q.DiscountPct > 0 {
				buyPrice = math.Round((q.DiscountPct/100.0)*fx*1000) / 1000
			}

			var existing model.UpstreamQuote
			err := s.db.Where("upstream_id = ? AND resource_type = ?", up.ID, q.ResourceType).First(&existing).Error
			if err != nil {
				s.db.Create(&model.UpstreamQuote{
					UpstreamID:   up.ID,
					UpstreamName: up.Name,
					ResourceType: q.ResourceType,
					PricingMode:  pricingMode,
					DiscountPct:  q.DiscountPct,
					ExchangeRate: fx,
					BuyPrice:     buyPrice,
					DemandQuota:  q.DemandQuota,
					FilledQuota:  q.FilledQuota,
					UpdatedAt:    time.Now(),
				})
			} else {
				s.db.Model(&existing).Updates(map[string]any{
					"upstream_name": up.Name,
					"pricing_mode":  pricingMode,
					"discount_pct":  q.DiscountPct,
					"exchange_rate": fx,
					"buy_price":     buyPrice,
					"demand_quota":  q.DemandQuota,
					"filled_quota":  q.FilledQuota,
					"updated_at":    time.Now(),
				})
			}
			updated++
		}
	}
	return updated, nil
}

func (s *RouterService) SelectBestUpstream(resourceType string) (*RouteCandidate, error) {
	return s.SelectBestUpstreamExcluding(resourceType, nil)
}

func (s *RouterService) SelectBestUpstreamExcluding(resourceType string, excludedUpstreamID *uint) (*RouteCandidate, error) {
	var quotes []model.UpstreamQuote
	if err := s.db.Where("resource_type = ? AND demand_quota > filled_quota", resourceType).Find(&quotes).Error; err != nil {
		return nil, err
	}
	if len(quotes) == 0 {
		return nil, errors.New("当前所有上游均无该资源类型的收货缺口")
	}

	var maxPrice float64
	for _, q := range quotes {
		if q.BuyPrice > maxPrice {
			maxPrice = q.BuyPrice
		}
	}

	var candidates []RouteCandidate
	for i := range quotes {
		q := quotes[i]
		if excludedUpstreamID != nil && q.UpstreamID == *excludedUpstreamID {
			continue
		}
		var up model.Upstream
		if err := s.db.First(&up, q.UpstreamID).Error; err != nil || up.Status != "active" {
			continue
		}
		if up.CreditLimit > 0 && up.UnsettledAmount >= up.CreditLimit {
			continue
		}

		priceNorm := q.BuyPrice / maxPrice
		creditNorm := up.CreditScore / 100.0
		remainRatio := float64(q.DemandQuota-q.FilledQuota) / float64(q.DemandQuota)
		exposurePressure := 0.0
		if up.CreditLimit > 0 {
			exposurePressure = up.UnsettledAmount / up.CreditLimit
		}

		score := 0.55*priceNorm + 0.25*creditNorm + 0.15*remainRatio - 0.20*exposurePressure
		score = math.Round(score*10000) / 10000

		priceDesc := fmt.Sprintf("¥%.3f/刀", q.BuyPrice)
		if q.PricingMode == "discount" {
			priceDesc = fmt.Sprintf("%.1f%%折扣≈¥%.3f/刀", q.DiscountPct, q.BuyPrice)
		}

		candidates = append(candidates, RouteCandidate{
			Upstream: &up,
			Quote:    &q,
			Score:    score,
			Reason:   fmt.Sprintf("%s, 信用分 %.0f, 剩余缺口 %d", priceDesc, up.CreditScore, q.DemandQuota-q.FilledQuota),
		})
	}

	if len(candidates) == 0 {
		return nil, errors.New("没有满足风控敞口与活跃状态的可用上游")
	}

	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].Score > candidates[j].Score
	})
	return &candidates[0], nil
}
