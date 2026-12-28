package service

import (
	"errors"
	"fmt"
	"strings"

	"ai-relay-platform/internal/config"
	"ai-relay-platform/internal/crypto"
	"ai-relay-platform/internal/model"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type AuthService struct {
	db  *gorm.DB
	cfg *config.Config
}

func NewAuthService(db *gorm.DB, cfg *config.Config) *AuthService {
	return &AuthService{db: db, cfg: cfg}
}

type RegisterReq struct {
	Username   string `json:"username" binding:"required,min=3,max=32"`
	Password   string `json:"password" binding:"required,min=6,max=64"`
	InviteCode string `json:"invite_code"`
	Role       string `json:"role"` // supplier | agent
}

func (s *AuthService) Register(req RegisterReq) (*model.User, string, error) {
	role := model.RoleSupplier
	if req.Role == model.RoleAgent {
		role = model.RoleAgent
	}

	var parent *model.User
	ancestorPath := "0/"
	if strings.TrimSpace(req.InviteCode) != "" {
		var p model.User
		if err := s.db.Where("invite_code = ?", strings.TrimSpace(req.InviteCode)).First(&p).Error; err != nil {
			return nil, "", errors.New("邀请码无效")
		}
		parent = &p
		ancestorPath = fmt.Sprintf("%s%d/", p.AncestorPath, p.ID)
	}

	hash, err := crypto.HashPassword(req.Password)
	if err != nil {
		return nil, "", err
	}

	inviteCode := strings.ToUpper(strings.ReplaceAll(uuid.New().String(), "-", "")[:8])
	user := model.User{
		Username:     strings.TrimSpace(req.Username),
		PasswordHash: hash,
		Role:         role,
		AncestorPath: ancestorPath,
		InviteCode:   inviteCode,
		Status:       "active",
	}
	if parent != nil {
		user.ParentID = &parent.ID
	}

	err = s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&user).Error; err != nil {
			return errors.New("用户名已存在")
		}
		for _, accType := range []string{model.AccTypePending, model.AccTypeAvailable, model.AccTypeWithdrawing} {
			if err := tx.Create(&model.LedgerAccount{UserID: user.ID, AccountType: accType, Balance: 0}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}

	token, err := crypto.GenerateJWT(s.cfg.JWTSecret, user.ID, user.Username, user.Role)
	return &user, token, err
}

func (s *AuthService) Login(username, password string) (*model.User, string, error) {
	var user model.User
	if err := s.db.Where("username = ?", strings.TrimSpace(username)).First(&user).Error; err != nil {
		return nil, "", errors.New("用户名或密码错误")
	}
	if !crypto.CheckPassword(user.PasswordHash, password) {
		return nil, "", errors.New("用户名或密码错误")
	}
	if user.Status != "active" {
		return nil, "", errors.New("账号已被禁用")
	}
	token, err := crypto.GenerateJWT(s.cfg.JWTSecret, user.ID, user.Username, user.Role)
	return &user, token, err
}

func (s *AuthService) GetUserByID(id uint) (*model.User, error) {
	var u model.User
	if err := s.db.First(&u, id).Error; err != nil {
		return nil, err
	}
	return &u, nil
}

// GetEffectiveBuyPrice calculates the buy price a user receives based on ancestor spread rules
func (s *AuthService) GetEffectiveBuyPrice(user *model.User, resourceType string) float64 {
	var pp model.PlatformPricing
	if err := s.db.Where("resource_type = ?", resourceType).First(&pp).Error; err != nil {
		return 0.40
	}
	price := pp.BaseBuyPrice
	// Traverse ancestors from root to immediate parent; each agent can lower price to earn spread
	ancestors := ParseAncestorIDs(user.AncestorPath)
	for _, aid := range ancestors {
		var rule model.AgentPricingRule
		if err := s.db.Where("agent_id = ? AND resource_type = ?", aid, resourceType).First(&rule).Error; err == nil {
			if rule.SubPrice > 0 && rule.SubPrice < price {
				price = rule.SubPrice
			}
		}
	}
	return price
}

// SetAgentPricingRule lets an agent configure spread pricing for their direct & indirect subordinates
func (s *AuthService) SetAgentPricingRule(agent *model.User, resourceType string, subPrice float64) error {
	if agent.Role != model.RoleAgent && agent.Role != model.RoleAdmin {
		return errors.New("仅代理商或管理员可配置下级单价")
	}
	myBuyPrice := s.GetEffectiveBuyPrice(agent, resourceType)
	if subPrice <= 0 || subPrice > myBuyPrice {
		return fmt.Errorf("下级单价必须在 (0, %.4f] 范围内，防止分润穿仓", myBuyPrice)
	}
	var rule model.AgentPricingRule
	err := s.db.Where("agent_id = ? AND resource_type = ?", agent.ID, resourceType).First(&rule).Error
	if err != nil {
		if err := s.db.Create(&model.AgentPricingRule{
			AgentID:      agent.ID,
			ResourceType: resourceType,
			SubPrice:     subPrice,
		}).Error; err != nil {
			return err
		}
		aid := agent.ID
		s.db.Create(&model.PriceChangeLog{
			Scope:        "agent",
			AgentID:      &aid,
			ResourceType: resourceType,
			OldPrice:     myBuyPrice,
			NewPrice:     subPrice,
			Reason:       "代理商设置下级结算价",
		})
		return nil
	}
	oldPrice := rule.SubPrice
	if err := s.db.Model(&rule).Update("sub_price", subPrice).Error; err != nil {
		return err
	}
	if oldPrice != subPrice {
		aid := agent.ID
		s.db.Create(&model.PriceChangeLog{
			Scope:        "agent",
			AgentID:      &aid,
			ResourceType: resourceType,
			OldPrice:     oldPrice,
			NewPrice:     subPrice,
			Reason:       "代理商调整下级结算价",
		})
	}
	return nil
}

func (s *AuthService) GetSubordinates(agentID uint) ([]model.User, error) {
	var users []model.User
	pattern := fmt.Sprintf("%%/%d/%%", agentID)
	err := s.db.Where("ancestor_path LIKE ?", pattern).Order("id desc").Find(&users).Error
	return users, err
}

func ParseAncestorIDs(path string) []uint {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	var ids []uint
	for _, p := range parts {
		if p == "" || p == "0" {
			continue
		}
		var id uint
		if _, err := fmt.Sscanf(p, "%d", &id); err == nil && id > 0 {
			ids = append(ids, id)
		}
	}
	return ids
}
