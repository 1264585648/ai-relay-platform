package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"ai-relay-platform/internal/adapter"
	"ai-relay-platform/internal/config"
	"ai-relay-platform/internal/crypto"
	"ai-relay-platform/internal/model"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type ResourceService struct {
	db        *gorm.DB
	cfg       *config.Config
	registry  *adapter.Registry
	routerSvc *RouterService
	probe     *CredentialProbe
}

func NewResourceService(db *gorm.DB, cfg *config.Config, registry *adapter.Registry, routerSvc *RouterService) *ResourceService {
	return &ResourceService{
		db:        db,
		cfg:       cfg,
		registry:  registry,
		routerSvc: routerSvc,
		probe:     NewCredentialProbe(cfg),
	}
}

type SubmitResourceReq struct {
	ResourceType       string  `json:"resource_type" binding:"required"`
	Credential         string  `json:"credential" binding:"required,min=8"`
	CredentialFileName string  `json:"credential_file_name"`
	DeclaredQuotaUSD   float64 `json:"declared_quota_usd"`
	Tier               string  `json:"tier"`
	TPM                int     `json:"tpm"`
	RPM                int     `json:"rpm"`
	Concurrency        int     `json:"concurrency"`
	AccountMode        string  `json:"account_mode"` // normal | fast
	ProxyType          string  `json:"proxy_type"`   // bind_multi | bind_single | bind_custom
	ProxyRegion        string  `json:"proxy_region"` // US | JP | SG
	ProxyURL           string  `json:"proxy_url"`
	UpstreamMethod     string  `json:"upstream_method"` // direct | cli | cli2
	Remark             string  `json:"remark"`
	AutoDispatch       bool    `json:"auto_dispatch"`
}

type BatchSubmitResult struct {
	SuccessCount int               `json:"success_count"`
	FailCount    int               `json:"fail_count"`
	Items        []BatchSubmitItem `json:"items"`
}

type BatchSubmitItem struct {
	Line       int    `json:"line"`
	Masked     string `json:"masked"`
	OK         bool   `json:"ok"`
	ResourceID uint   `json:"resource_id,omitempty"`
	Upstream   string `json:"upstream,omitempty"`
	Error      string `json:"error,omitempty"`
}

func (s *ResourceService) Submit(ctx context.Context, user *model.User, req SubmitResourceReq) (*model.Resource, error) {
	rawCred := strings.TrimSpace(req.Credential)

	category, err := validateCredentialFormat(req.ResourceType, rawCred)
	if err != nil {
		return nil, err
	}

	fp := crypto.Fingerprint(s.cfg.FingerprintSecret, req.ResourceType+":"+rawCred)
	var dup int64
	s.db.Model(&model.Resource{}).Where("fingerprint_hash = ?", fp).Count(&dup)
	if dup > 0 {
		return nil, errors.New("该 Key 或账号已在平台提交过，禁止重复上号")
	}
	probeResult := s.probe.Probe(ctx, req.ResourceType, rawCred, strings.TrimSpace(req.ProxyURL))
	if !probeResult.Valid {
		return nil, errors.New(probeResult.StatusMessage)
	}

	encPayload, err := crypto.EncryptAESGCM(s.cfg.MasterEncryptKey, rawCred)
	if err != nil {
		return nil, err
	}

	quota := req.DeclaredQuotaUSD
	if quota <= 0 {
		quota = 120
	}
	tpm := req.TPM
	if tpm <= 0 {
		tpm = 100000
	}
	rpm := req.RPM
	if rpm <= 0 {
		rpm = 60
	}
	conc := req.Concurrency
	if conc <= 0 {
		conc = 8
	}
	accMode := req.AccountMode
	if accMode == "" {
		accMode = "normal"
	}
	proxyType := req.ProxyType
	if proxyType == "" {
		proxyType = "bind_multi"
	}
	proxyRegion := req.ProxyRegion
	if proxyRegion == "" {
		proxyRegion = "US"
	}
	upMethod := req.UpstreamMethod
	if upMethod == "" {
		upMethod = "direct"
	}
	tier := req.Tier
	if probeResult.Tier != "" {
		tier = probeResult.Tier
	}
	if tier == "" {
		if category == "api_key" {
			tier = "Tier3"
		} else if category == "cloud_iam" {
			tier = "Enterprise"
		} else {
			tier = "Pro/Max"
		}
	}

	// Auto-bind idle exclusive proxy from pool if bind_single is requested and no custom proxy given
	proxyURL := strings.TrimSpace(req.ProxyURL)
	var boundProxyID *uint
	if proxyType == "bind_single" && proxyURL == "" {
		var px model.ProxyNode
		q := s.db.Where("status = ?", "idle")
		if req.ResourceType == model.ResTypeClaudeSK {
			q = q.Where("protocol = ?", "http") // 004 rejects socks5
		}
		if err := q.First(&px).Error; err == nil {
			proxyURL = px.Address
			boundProxyID = &px.ID
		}
	}

	res := model.Resource{
		UserID:             user.ID,
		Username:           user.Username,
		ResourceType:       req.ResourceType,
		Category:           category,
		MaskedCredential:   crypto.MaskSecret(rawCred),
		FingerprintHash:    fp,
		EncryptedPayload:   encPayload,
		CredentialFileName: strings.TrimSpace(req.CredentialFileName),
		DeclaredQuotaUSD:   quota,
		Tier:               tier,
		TPM:                tpm,
		RPM:                rpm,
		Concurrency:        conc,
		AccountMode:        accMode,
		ProxyType:          proxyType,
		ProxyRegion:        proxyRegion,
		ProxyURL:           proxyURL,
		UpstreamMethod:     upMethod,
		Remark:             req.Remark,
		Status:             model.ResStatusIdlePool,
		StatusMessage:      probeResult.StatusMessage + "，已进入待分配资源池",
	}
	if err := s.db.Create(&res).Error; err != nil {
		return nil, err
	}

	if boundProxyID != nil {
		s.db.Model(&model.ProxyNode{}).Where("id = ?", *boundProxyID).Updates(map[string]any{
			"status":            "bound",
			"bound_resource_id": res.ID,
		})
	}

	if req.AutoDispatch {
		if err := s.DispatchResource(ctx, &res); err != nil {
			s.db.Model(&res).Update("status_message", "验活通过，待分配: "+err.Error())
		}
	}
	return &res, nil
}

// SubmitBatch parses multi-line credentials (one per line, e.g. sk-... or email----sk-ant-...)
func (s *ResourceService) SubmitBatch(ctx context.Context, user *model.User, baseReq SubmitResourceReq, linesRaw string) *BatchSubmitResult {
	lines := strings.Split(linesRaw, "\n")
	out := &BatchSubmitResult{}
	lineNo := 0
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		lineNo++
		req := baseReq
		req.Credential = line
		res, err := s.Submit(ctx, user, req)
		if err != nil {
			out.FailCount++
			out.Items = append(out.Items, BatchSubmitItem{
				Line:   lineNo,
				Masked: crypto.MaskSecret(line),
				OK:     false,
				Error:  err.Error(),
			})
			continue
		}
		out.SuccessCount++
		out.Items = append(out.Items, BatchSubmitItem{
			Line:       lineNo,
			Masked:     res.MaskedCredential,
			OK:         true,
			ResourceID: res.ID,
			Upstream:   res.UpstreamName,
		})
	}
	return out
}

func (s *ResourceService) DispatchResource(ctx context.Context, res *model.Resource) error {
	return s.dispatchResource(ctx, res, nil)
}

func (s *ResourceService) dispatchResource(ctx context.Context, res *model.Resource, excludedUpstreamID *uint) error {
	candidate, err := s.routerSvc.SelectBestUpstreamExcluding(res.ResourceType, excludedUpstreamID)
	if err != nil {
		return err
	}

	adp, err := s.registry.Get(candidate.Upstream.AdapterType)
	if err != nil {
		return err
	}

	credToPush := ""
	virtualKey := ""
	if candidate.Upstream.SyncMode == "proxy" && res.Category == "api_key" {
		virtualKey = "sk-relay-" + strings.ReplaceAll(uuid.New().String(), "-", "")[:24]
		credToPush = virtualKey
	} else {
		raw, err := crypto.DecryptAESGCM(s.cfg.MasterEncryptKey, res.EncryptedPayload)
		if err != nil {
			return err
		}
		credToPush = raw
	}

	upCred := ""
	if candidate.Upstream.EncryptedCredential != "" {
		upCred, _ = crypto.DecryptAESGCM(s.cfg.MasterEncryptKey, candidate.Upstream.EncryptedCredential)
	}

	pushResult, err := adp.PushResource(ctx, candidate.Upstream, upCred, adapter.PushRequest{
		ResourceID:         res.ID,
		ResourceType:       res.ResourceType,
		Category:           res.Category,
		CredentialToPush:   credToPush,
		CredentialFileName: res.CredentialFileName,
		DeclaredQuotaUSD:   res.DeclaredQuotaUSD,
		Tier:               res.Tier,
		TPM:                res.TPM,
		RPM:                res.RPM,
		Concurrency:        res.Concurrency,
		AccountMode:        res.AccountMode,
		ProxyType:          res.ProxyType,
		ProxyRegion:        res.ProxyRegion,
		ProxyURL:           res.ProxyURL,
		UpstreamMethod:     res.UpstreamMethod,
		DiscountPct:        candidate.Quote.DiscountPct,
		Remark:             res.Remark,
	})
	if err != nil {
		return fmt.Errorf("同步到上游 %s 失败: %w", candidate.Upstream.Name, err)
	}

	return s.db.Transaction(func(tx *gorm.DB) error {
		updates := map[string]any{
			"status":                model.ResStatusRunning,
			"status_message":        fmt.Sprintf("已比价分发至 %s (%s)", candidate.Upstream.Name, candidate.Reason),
			"current_upstream_id":   candidate.Upstream.ID,
			"upstream_name":         candidate.Upstream.Name,
			"upstream_channel_id":   pushResult.ChannelID,
			"virtual_key":           virtualKey,
			"sync_mode":             candidate.Upstream.SyncMode,
			"matched_up_price":      candidate.Quote.BuyPrice,
			"reconcile_base_usd":    res.TotalConsumedUSD,
			"upstream_reported_usd": 0,
			"reconcile_alert":       false,
		}
		if err := tx.Model(res).Updates(updates).Error; err != nil {
			return err
		}
		res.Status = model.ResStatusRunning
		res.CurrentUpstreamID = &candidate.Upstream.ID
		res.UpstreamName = candidate.Upstream.Name
		res.UpstreamChannelID = pushResult.ChannelID
		res.VirtualKey = virtualKey
		res.SyncMode = candidate.Upstream.SyncMode
		res.MatchedUpPrice = candidate.Quote.BuyPrice

		return tx.Create(&model.ResourceDispatchLog{
			ResourceID:   res.ID,
			UpstreamID:   candidate.Upstream.ID,
			UpstreamName: candidate.Upstream.Name,
			Action:       "dispatch",
			MatchedPrice: candidate.Quote.BuyPrice,
			RouterScore:  candidate.Score,
			Reason:       candidate.Reason,
		}).Error
	})
}

// RerouteResource recalls a running resource, preserves its historical
// consumption and dispatches it to the next eligible upstream.
func (s *ResourceService) RerouteResource(ctx context.Context, resID uint, reason string) error {
	var res model.Resource
	if err := s.db.First(&res, resID).Error; err != nil {
		return err
	}
	oldUpstreamID := res.CurrentUpstreamID
	if oldUpstreamID != nil && res.UpstreamChannelID != "" {
		var up model.Upstream
		if err := s.db.First(&up, *oldUpstreamID).Error; err == nil {
			if adp, err := s.registry.Get(up.AdapterType); err == nil {
				upCred, _ := crypto.DecryptAESGCM(s.cfg.MasterEncryptKey, up.EncryptedCredential)
				_ = adp.RecallResource(ctx, &up, upCred, res.UpstreamChannelID)
			}
		}
	}
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		updates := map[string]any{
			"status":              model.ResStatusIdlePool,
			"status_message":      reason,
			"current_upstream_id": nil,
			"upstream_name":       "",
			"upstream_channel_id": "",
			"virtual_key":         "",
			"sync_mode":           "",
		}
		if err := tx.Model(&res).Updates(updates).Error; err != nil {
			return err
		}
		if oldUpstreamID != nil {
			return tx.Create(&model.ResourceDispatchLog{
				ResourceID:   res.ID,
				UpstreamID:   *oldUpstreamID,
				UpstreamName: res.UpstreamName,
				Action:       "recall",
				Reason:       reason,
			}).Error
		}
		return nil
	}); err != nil {
		return err
	}
	res.Status = model.ResStatusIdlePool
	res.CurrentUpstreamID = nil
	res.UpstreamChannelID = ""
	return s.dispatchResource(ctx, &res, oldUpstreamID)
}

// RecallResource retires the resource from upstream while preserving historical consumption for settlement
func (s *ResourceService) RecallResource(ctx context.Context, resID uint, user *model.User) error {
	var res model.Resource
	if err := s.db.First(&res, resID).Error; err != nil {
		return errors.New("资源不存在")
	}
	if user.Role != model.RoleAdmin && res.UserID != user.ID {
		return errors.New("无权操作该资源")
	}
	if res.CurrentUpstreamID != nil && res.UpstreamChannelID != "" {
		var up model.Upstream
		if err := s.db.First(&up, *res.CurrentUpstreamID).Error; err == nil {
			if adp, err := s.registry.Get(up.AdapterType); err == nil {
				upCred, _ := crypto.DecryptAESGCM(s.cfg.MasterEncryptKey, up.EncryptedCredential)
				_ = adp.RecallResource(ctx, &up, upCred, res.UpstreamChannelID)
			}
		}
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		// Release bound exclusive proxy back to idle pool
		tx.Model(&model.ProxyNode{}).Where("bound_resource_id = ?", res.ID).Updates(map[string]any{
			"status":            "idle",
			"bound_resource_id": nil,
		})
		if err := tx.Model(&res).Updates(map[string]any{
			"status":         model.ResStatusRetired,
			"status_message": "已退役下架（历史产值永久保留计入结算）",
		}).Error; err != nil {
			return err
		}
		if res.CurrentUpstreamID != nil {
			tx.Create(&model.ResourceDispatchLog{
				ResourceID:   res.ID,
				UpstreamID:   *res.CurrentUpstreamID,
				UpstreamName: res.UpstreamName,
				Action:       "retire",
				Reason:       "用户/管理员主动转空位退役",
			})
		}
		return nil
	})
}

func validateCredentialFormat(resType, cred string) (string, error) {
	switch resType {
	case model.ResTypeOpenAIKey:
		if !strings.HasPrefix(cred, "sk-") {
			return "", errors.New("OpenAI 官Key 必须以 sk- 开头")
		}
		return "api_key", nil
	case model.ResTypeAnthropicKey:
		if !strings.HasPrefix(cred, "sk-ant-") {
			return "", errors.New("Anthropic 官Key 必须以 sk-ant- 开头")
		}
		return "api_key", nil
	case model.ResTypeGoogleAIKey:
		if !strings.HasPrefix(cred, "AIza") {
			return "", errors.New("Google AI Studio Key 必须以 AIza 开头")
		}
		return "api_key", nil
	case model.ResTypeOpenRouterKey:
		if !strings.HasPrefix(cred, "sk-or-") && len(cred) < 16 {
			return "", errors.New("OpenRouter Key 格式无效 (建议 sk-or- 开头)")
		}
		return "api_key", nil
	case model.ResTypeVertexADC, model.ResTypeAWSBedrock, model.ResTypeAzureAI:
		if len(cred) < 12 {
			return "", errors.New("云厂商 IAM / ADC JSON / URL+Key 凭证长度过短")
		}
		return "cloud_iam", nil
	case model.ResTypeClaudeSK:
		if !strings.Contains(cred, "sk-ant-") {
			return "", errors.New("Claude Console SK 需为 邮箱----sk-ant-... 或 sk-ant-...")
		}
		return "sub_account", nil
	case model.ResTypeGoogleAGRT, model.ResTypeChatGPTCodexRT, model.ResTypeKiroAccount:
		if len(cred) < 10 {
			return "", errors.New("订阅号 Refresh Token / 凭证长度过短")
		}
		return "sub_account", nil
	default:
		return "", errors.New("不支持的资源类型")
	}
}
