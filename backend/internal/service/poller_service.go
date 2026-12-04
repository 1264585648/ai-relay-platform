package service

import (
	"context"
	"fmt"
	"log"
	"math"
	"time"

	"ai-relay-platform/internal/adapter"
	"ai-relay-platform/internal/config"
	"ai-relay-platform/internal/crypto"
	"ai-relay-platform/internal/model"

	"gorm.io/gorm"
)

type PollerService struct {
	db             *gorm.DB
	cfg            *config.Config
	registry       *adapter.Registry
	routerSvc      *RouterService
	ledgerSvc      *LedgerService
	resourceSvc    *ResourceService
	proxyHealthSvc *ProxyHealthService
}

func NewPollerService(db *gorm.DB, cfg *config.Config, registry *adapter.Registry, routerSvc *RouterService, ledgerSvc *LedgerService) *PollerService {
	return &PollerService{
		db:             db,
		cfg:            cfg,
		registry:       registry,
		routerSvc:      routerSvc,
		ledgerSvc:      ledgerSvc,
		proxyHealthSvc: NewProxyHealthService(db, cfg),
	}
}

func (s *PollerService) SetResourceService(resourceSvc *ResourceService) {
	s.resourceSvc = resourceSvc
}

func (s *PollerService) ProxyHealthService() *ProxyHealthService {
	return s.proxyHealthSvc
}

// StartBackgroundLoops launches periodic RFQ quote polling & usage metering polling
func (s *PollerService) StartBackgroundLoops(ctx context.Context) {
	// Initial quote sync shortly after HTTP server starts
	go func() {
		time.Sleep(1500 * time.Millisecond)
		if n, err := s.routerSvc.RefreshAllQuotes(ctx); err == nil {
			log.Printf("[Poller] Initial RFQ synced %d upstream quotes", n)
		}
	}()

	quoteTicker := time.NewTicker(time.Duration(s.cfg.QuoteIntervalSec) * time.Second)
	pollTicker := time.NewTicker(time.Duration(s.cfg.PollIntervalSec) * time.Second)
	healthInterval := time.Duration(s.cfg.ProxyHealthIntervalSec) * time.Second
	if healthInterval <= 0 {
		healthInterval = time.Minute
	}
	healthTicker := time.NewTicker(healthInterval)

	go func() {
		defer quoteTicker.Stop()
		defer pollTicker.Stop()
		defer healthTicker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-quoteTicker.C:
				_, _ = s.routerSvc.RefreshAllQuotes(ctx)
			case <-pollTicker.C:
				_, _ = s.PollAllRunningResources(ctx)
			case <-healthTicker.C:
				_, _, _, _ = s.proxyHealthSvc.CheckAll(ctx)
				_, _, _ = s.ledgerSvc.SettlePendingBalances()
			}
		}
	}()
}

// PollAllRunningResources queries each active resource's upstream for incremental USD usage and settles to ledger
func (s *PollerService) PollAllRunningResources(ctx context.Context) (int, error) {
	var resources []model.Resource
	if err := s.db.Where("status = ? AND current_upstream_id IS NOT NULL", model.ResStatusRunning).Find(&resources).Error; err != nil {
		return 0, err
	}
	polled := 0
	for i := range resources {
		res := resources[i]
		var up model.Upstream
		if err := s.db.First(&up, *res.CurrentUpstreamID).Error; err != nil {
			continue
		}
		adp, err := s.registry.Get(up.AdapterType)
		if err != nil {
			continue
		}
		upCred := ""
		if up.EncryptedCredential != "" {
			upCred, _ = crypto.DecryptAESGCM(s.cfg.MasterEncryptKey, up.EncryptedCredential)
		}
		snap, err := adp.PullUsage(ctx, &up, upCred, res.UpstreamChannelID)
		if err != nil {
			log.Printf("[Poller] Resource #%d poll error: %v", res.ID, err)
			continue
		}
		if res.SyncMode == "proxy" && res.VirtualKey != "" {
			// Proxy mode: our gateway is the authoritative meter. The upstream
			// figure is only used to detect under-reporting ("吃量").
			s.reconcileProxyResource(res.ID, snap.TotalConsumedUSD)
			polled++
		} else if snap.TotalConsumedUSD > res.TotalConsumedUSD {
			idemKey := fmt.Sprintf("res_%d_usd_%.6f", res.ID, snap.TotalConsumedUSD)
			if _, err := s.ledgerSvc.RecordUsageAndSplit(&res, idemKey, res.TotalConsumedUSD, snap.TotalConsumedUSD); err != nil {
				log.Printf("[Poller] Resource #%d ledger error: %v", res.ID, err)
				continue
			}
			polled++
		}
		if snap.Status != "" && snap.Status != model.ResStatusRunning {
			s.db.Model(&res).Updates(map[string]any{
				"status":         snap.Status,
				"status_message": "上游状态更新: " + snap.Status + " " + snap.Message,
			})
			if (snap.Status == model.ResStatusExhausted || snap.Status == model.ResStatusBanned || snap.Status == model.ResStatusRetired) && s.resourceSvc != nil {
				_ = s.resourceSvc.RerouteResource(ctx, res.ID, "上游状态触发自动召回: "+snap.Status)
			}
		} else if s.resourceSvc != nil && up.CreditLimit > 0 && up.UnsettledAmount >= up.CreditLimit*0.9 {
			_ = s.resourceSvc.RerouteResource(ctx, res.ID, "上游未结敞口接近信用上限")
		}
	}
	return polled, nil
}

// ReconcileResult describes the gap between local gateway metering and the
// usage figure reported by the upstream for a proxy-mode resource.
type ReconcileResult struct {
	LocalUSD    float64
	ReportedUSD float64
	GapUSD      float64
	GapPct      float64
	Alert       bool
}

func ComputeReconcile(localUSD, reportedUSD, tolerancePct, toleranceUSD float64) ReconcileResult {
	r := ReconcileResult{LocalUSD: round6(localUSD), ReportedUSD: round6(reportedUSD)}
	r.GapUSD = round6(localUSD - reportedUSD)
	if localUSD > 0 {
		r.GapPct = math.Round(r.GapUSD/localUSD*10000) / 100
	}
	threshold := math.Max(toleranceUSD, localUSD*tolerancePct/100)
	r.Alert = r.GapUSD > threshold
	return r
}

func (s *PollerService) reconcileProxyResource(resourceID uint, reportedUSD float64) {
	var fresh model.Resource
	if err := s.db.First(&fresh, resourceID).Error; err != nil {
		return
	}
	r := ComputeReconcile(fresh.TotalConsumedUSD-fresh.ReconcileBaseUSD, reportedUSD, s.cfg.ReconcileTolerancePct, s.cfg.ReconcileToleranceUSD)
	updates := map[string]any{
		"upstream_reported_usd": r.ReportedUSD,
		"reconcile_alert":       r.Alert,
	}
	if r.Alert {
		updates["status_message"] = fmt.Sprintf("对账告警: 本地网关计量 $%.2f / 上游上报 $%.2f, 少报 $%.2f (%.1f%%)", r.LocalUSD, r.ReportedUSD, r.GapUSD, r.GapPct)
		if !fresh.ReconcileAlert && fresh.CurrentUpstreamID != nil {
			s.db.Create(&model.ResourceDispatchLog{
				ResourceID:   fresh.ID,
				UpstreamID:   *fresh.CurrentUpstreamID,
				UpstreamName: fresh.UpstreamName,
				Action:       "reconcile_alert",
				Reason:       updates["status_message"].(string),
			})
		}
	}
	s.db.Model(&model.Resource{}).Where("id = ?", resourceID).Updates(updates)
}
