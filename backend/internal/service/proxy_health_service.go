package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"ai-relay-platform/internal/config"
	"ai-relay-platform/internal/model"

	"gorm.io/gorm"
)

type ProxyHealthService struct {
	db  *gorm.DB
	cfg *config.Config
}

func NewProxyHealthService(db *gorm.DB, cfg *config.Config) *ProxyHealthService {
	return &ProxyHealthService{db: db, cfg: cfg}
}

// CheckAll probes every configured proxy when background health checking is enabled.
func (s *ProxyHealthService) CheckAll(ctx context.Context) (checked, unhealthy, migrated int, err error) {
	if s == nil || s.cfg == nil || !s.cfg.EnableProxyHealthCheck {
		return 0, 0, 0, nil
	}
	return s.CheckAllForce(ctx)
}

// CheckAllForce probes every configured proxy regardless of background toggle (for manual admin checks).
func (s *ProxyHealthService) CheckAllForce(ctx context.Context) (checked, unhealthy, migrated int, err error) {
	if s == nil || s.cfg == nil {
		return 0, 0, 0, nil
	}
	var nodes []model.ProxyNode
	if err := s.db.Find(&nodes).Error; err != nil {
		return 0, 0, 0, err
	}
	for i := range nodes {
		node := nodes[i]
		checked++
		checkErr := s.probe(ctx, node.Address)
		now := time.Now()
		if checkErr == nil {
			updates := map[string]any{"failure_count": 0, "last_error": "", "last_checked_at": &now}
			if node.Status == "unhealthy" && node.BoundResourceID == nil {
				updates["status"] = "idle"
			}
			if err := s.db.Model(&node).Updates(updates).Error; err != nil {
				return checked, unhealthy, migrated, err
			}
			continue
		}

		nextFailures := node.FailureCount + 1
		updates := map[string]any{"failure_count": nextFailures, "last_error": checkErr.Error(), "last_checked_at": &now}
		if nextFailures >= s.cfg.ProxyFailureThreshold {
			updates["status"] = "unhealthy"
			unhealthy++
		}
		if err := s.db.Model(&node).Updates(updates).Error; err != nil {
			return checked, unhealthy, migrated, err
		}
		if nextFailures >= s.cfg.ProxyFailureThreshold && node.BoundResourceID != nil {
			moved, err := s.migrateBoundResource(ctx, &node)
			if err != nil {
				return checked, unhealthy, migrated, err
			}
			if moved {
				migrated++
			}
		}
	}
	return checked, unhealthy, migrated, nil
}

func (s *ProxyHealthService) probe(ctx context.Context, address string) error {
	client, err := NewProxyHTTPClient(address, time.Duration(s.cfg.CredentialProbeTimeoutSec)*time.Second)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, s.cfg.ProxyProbeURL, nil)
	if err != nil {
		return err
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
	if response.StatusCode >= 400 {
		return fmt.Errorf("probe HTTP %d", response.StatusCode)
	}
	return nil
}

func (s *ProxyHealthService) migrateBoundResource(ctx context.Context, node *model.ProxyNode) (bool, error) {
	_ = ctx
	var candidate model.ProxyNode
	query := s.db.Where("status = ? AND bound_resource_id IS NULL", "idle")
	if node.Protocol != "" {
		query = query.Where("protocol = ?", node.Protocol)
	}
	if node.Region != "" {
		query = query.Where("region = ?", node.Region)
	}
	if err := query.Order("id asc").First(&candidate).Error; err != nil {
		return false, nil
	}
	if node.BoundResourceID == nil {
		return false, nil
	}
	resourceID := *node.BoundResourceID
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var resource model.Resource
		if err := tx.First(&resource, resourceID).Error; err != nil {
			return err
		}
		if err := tx.Model(node).Updates(map[string]any{"status": "unhealthy", "bound_resource_id": nil}).Error; err != nil {
			return err
		}
		if err := tx.Model(&candidate).Updates(map[string]any{"status": "bound", "bound_resource_id": resourceID}).Error; err != nil {
			return err
		}
		return tx.Model(&resource).Updates(map[string]any{
			"proxy_url":      candidate.Address,
			"status_message": strings.TrimSpace(resource.StatusMessage + "; 已从不健康代理迁移至 " + candidate.Address),
		}).Error
	})
	return err == nil, err
}
