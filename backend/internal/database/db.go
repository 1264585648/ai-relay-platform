package database

import (
	"fmt"
	"log"
	"time"

	"ai-relay-platform/internal/config"
	"ai-relay-platform/internal/crypto"
	"ai-relay-platform/internal/model"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func Init(cfg *config.Config) (*gorm.DB, error) {
	var dialector gorm.Dialector
	switch cfg.DBDriver {
	case "postgres":
		dialector = postgres.Open(cfg.DBDsn)
	default:
		dialector = sqlite.Open(cfg.DBDsn)
	}

	db, err := gorm.Open(dialector, &gorm.Config{
		Logger: logger.New(log.Default(), logger.Config{
			SlowThreshold:             500 * time.Millisecond,
			LogLevel:                  logger.Warn,
			IgnoreRecordNotFoundError: true,
		}),
	})
	if err != nil {
		return nil, err
	}
	if cfg.DBDriver != "postgres" {
		// SQLite has a single writer. Serialising connections makes ledger
		// transactions (read balance -> write balance) safe under concurrent
		// gateway traffic and avoids "database is locked" errors.
		if sqlDB, err := db.DB(); err == nil {
			sqlDB.SetMaxOpenConns(1)
		}
	}

	if err := db.AutoMigrate(
		&model.User{},
		&model.PlatformPricing{},
		&model.AgentPricingRule{},
		&model.Upstream{},
		&model.UpstreamQuote{},
		&model.ProxyNode{},
		&model.Resource{},
		&model.ResourceDispatchLog{},
		&model.UsageRecord{},
		&model.LedgerAccount{},
		&model.LedgerEntry{},
		&model.Withdrawal{},
	); err != nil {
		return nil, err
	}

	if err := seed(db, cfg); err != nil {
		return nil, err
	}
	return db, nil
}

func seed(db *gorm.DB, cfg *config.Config) error {
	var userCount int64
	db.Model(&model.User{}).Count(&userCount)
	if userCount == 0 {
		adminHash, _ := crypto.HashPassword("admin123")
		agentHash, _ := crypto.HashPassword("agent123")
		userHash, _ := crypto.HashPassword("user123")

		admin := model.User{
			Username:     "admin",
			PasswordHash: adminHash,
			Role:         model.RoleAdmin,
			AncestorPath: "0/",
			InviteCode:   "ADMIN001",
			Status:       "active",
		}
		db.Create(&admin)

		agent := model.User{
			Username:     "agent_alpha",
			PasswordHash: agentHash,
			Role:         model.RoleAgent,
			ParentID:     &admin.ID,
			AncestorPath: fmt.Sprintf("0/%d/", admin.ID),
			InviteCode:   "AGENT888",
			Status:       "active",
		}
		db.Create(&agent)

		supplier := model.User{
			Username:     "supplier_demo",
			PasswordHash: userHash,
			Role:         model.RoleSupplier,
			ParentID:     &agent.ID,
			AncestorPath: fmt.Sprintf("0/%d/%d/", admin.ID, agent.ID),
			InviteCode:   "SUP001",
			Status:       "active",
		}
		db.Create(&supplier)

		ensureAccount(db, 0, model.AccTypePlatform)
		for _, uid := range []uint{admin.ID, agent.ID, supplier.ID} {
			ensureAccount(db, uid, model.AccTypePending)
			ensureAccount(db, uid, model.AccTypeAvailable)
			ensureAccount(db, uid, model.AccTypeWithdrawing)
		}

		// Real-world market pricing catalog (aligned with lk999 discount % + 004/G1 CNY per USD)
		pricings := []model.PlatformPricing{
			{ResourceType: model.ResTypeAnthropicKey, DisplayName: "Anthropic 官Key (普通/速刷)", Category: "api_key", PricingMode: "discount", DiscountPct: 80, ExchangeRate: 6.72, BaseBuyPrice: 5.376},
			{ResourceType: model.ResTypeOpenAIKey, DisplayName: "OpenAI 官Key (Tier3+)", Category: "api_key", PricingMode: "discount", DiscountPct: 55, ExchangeRate: 6.72, BaseBuyPrice: 3.696},
			{ResourceType: model.ResTypeGoogleAIKey, DisplayName: "Google AI Studio Key", Category: "api_key", PricingMode: "discount", DiscountPct: 60, ExchangeRate: 6.72, BaseBuyPrice: 4.032},
			{ResourceType: model.ResTypeOpenRouterKey, DisplayName: "OpenRouter API Key", Category: "api_key", PricingMode: "discount", DiscountPct: 70, ExchangeRate: 6.72, BaseBuyPrice: 4.704},
			{ResourceType: model.ResTypeVertexADC, DisplayName: "Google Vertex (ADC JSON)", Category: "cloud_iam", PricingMode: "discount", DiscountPct: 50, ExchangeRate: 6.72, BaseBuyPrice: 3.360},
			{ResourceType: model.ResTypeAWSBedrock, DisplayName: "AWS Bedrock (ARN / AKSK)", Category: "cloud_iam", PricingMode: "discount", DiscountPct: 80, ExchangeRate: 6.72, BaseBuyPrice: 5.376},
			{ResourceType: model.ResTypeAzureAI, DisplayName: "Azure OpenAI / Claude", Category: "cloud_iam", PricingMode: "discount", DiscountPct: 48, ExchangeRate: 6.72, BaseBuyPrice: 3.226},
			{ResourceType: model.ResTypeClaudeSK, DisplayName: "Claude Console SK 跑付号", Category: "sub_account", PricingMode: "cny_per_usd", DiscountPct: 0, ExchangeRate: 6.70, BaseBuyPrice: 1.400},
			{ResourceType: model.ResTypeGoogleAGRT, DisplayName: "Google AG 订阅号 (1// RT)", Category: "sub_account", PricingMode: "cny_per_usd", DiscountPct: 0, ExchangeRate: 6.72, BaseBuyPrice: 2.200},
			{ResourceType: model.ResTypeChatGPTCodexRT, DisplayName: "ChatGPT Plus/Codex 订阅号", Category: "sub_account", PricingMode: "cny_per_usd", DiscountPct: 0, ExchangeRate: 6.72, BaseBuyPrice: 1.950},
			{ResourceType: model.ResTypeKiroAccount, DisplayName: "Kiro (BuilderID / ksk_)", Category: "sub_account", PricingMode: "cny_per_usd", DiscountPct: 0, ExchangeRate: 6.72, BaseBuyPrice: 1.750},
		}
		for _, p := range pricings {
			db.Create(&p)
		}

		// Agent spread rules (retain ~0.20 CNY/USD margin for agent_alpha)
		agentRules := []model.AgentPricingRule{
			{AgentID: agent.ID, ResourceType: model.ResTypeAnthropicKey, SubPrice: 5.100},
			{AgentID: agent.ID, ResourceType: model.ResTypeOpenAIKey, SubPrice: 3.450},
			{AgentID: agent.ID, ResourceType: model.ResTypeClaudeSK, SubPrice: 1.280},
			{AgentID: agent.ID, ResourceType: model.ResTypeGoogleAGRT, SubPrice: 2.000},
			{AgentID: agent.ID, ResourceType: model.ResTypeChatGPTCodexRT, SubPrice: 1.800},
		}
		for _, r := range agentRules {
			db.Create(&r)
		}

		// Seed shared proxy pool nodes
		proxies := []model.ProxyNode{
			{UserID: admin.ID, Protocol: "http", Address: "http://us-res-01.proxy.local:8080", Region: "US", Status: "idle"},
			{UserID: admin.ID, Protocol: "http", Address: "http://us-res-02.proxy.local:8080", Region: "US", Status: "idle"},
			{UserID: admin.ID, Protocol: "socks5", Address: "socks5://jp-res-01.proxy.local:1080", Region: "JP", Status: "idle"},
			{UserID: admin.ID, Protocol: "socks5", Address: "socks5://sg-res-01.proxy.local:1080", Region: "SG", Status: "idle"},
		}
		for _, px := range proxies {
			db.Create(&px)
		}

		log.Println("[Seed] Created v2.0 users, 11-type real-world pricing catalog, and proxy pool")
	}

	var upCount int64
	db.Model(&model.Upstream{}).Count(&upCount)
	if upCount == 0 {
		encCredA, _ := crypto.EncryptAESGCM(cfg.MasterEncryptKey, "mock-lk999-token")
		encCredB, _ := crypto.EncryptAESGCM(cfg.MasterEncryptKey, "mock-g1-004-token")
		upstreams := []model.Upstream{
			{
				Name:                "LK999 仿真台 (官Key/云IAM折扣制)",
				AdapterType:         model.AdapterMockHTTP,
				SyncMode:            "proxy",
				Endpoint:            fmt.Sprintf("http://127.0.0.1:%s/mock-upstream/a", cfg.Port),
				EncryptedCredential: encCredA,
				CreditLimit:         50000,
				CreditScore:         96,
				SettlementCycleDays: 1,
				Status:              "active",
			},
			{
				Name:                "G1/004 仿真号池 (订阅/RT/SK跑付)",
				AdapterType:         model.AdapterMockHTTP,
				SyncMode:            "push",
				Endpoint:            fmt.Sprintf("http://127.0.0.1:%s/mock-upstream/b", cfg.Port),
				EncryptedCredential: encCredB,
				CreditLimit:         30000,
				CreditScore:         91,
				SettlementCycleDays: 1,
				Status:              "active",
			},
			{
				Name:                "token.lk999.ai (真实 OpenAPI 模板)",
				AdapterType:         model.AdapterLK999,
				SyncMode:            "push",
				Endpoint:            "https://token.lk999.ai",
				CreditLimit:         100000,
				CreditScore:         95,
				SettlementCycleDays: 1,
				Status:              "standby",
			},
			{
				Name:                "gm.agentdata.vip (真实 G1 供应商 API)",
				AdapterType:         model.AdapterG1Supplier,
				SyncMode:            "push",
				Endpoint:            "https://gm.agentdata.vip",
				CreditLimit:         80000,
				CreditScore:         92,
				SettlementCycleDays: 1,
				Status:              "standby",
			},
			{
				Name:                "004.console.gold (真实 004号池模板)",
				AdapterType:         model.AdapterStarcalc004,
				SyncMode:            "push",
				Endpoint:            "https://004.console.gold",
				CreditLimit:         60000,
				CreditScore:         89,
				SettlementCycleDays: 1,
				Status:              "standby",
			},
			{
				Name:                "自营号池网关 (阶段二直连大厂)",
				AdapterType:         model.AdapterLocalProxy,
				SyncMode:            "proxy",
				Endpoint:            "local://pool-gateway",
				CreditLimit:         1000000,
				CreditScore:         100,
				SettlementCycleDays: 1,
				Status:              "standby",
			},
		}
		for _, u := range upstreams {
			db.Create(&u)
		}
		log.Println("[Seed] Created 6 upstream templates (2 active mocks + 3 real adapters + local pool)")
	}
	return nil
}

func ensureAccount(db *gorm.DB, userID uint, accType string) {
	var acc model.LedgerAccount
	if err := db.Where("user_id = ? AND account_type = ?", userID, accType).First(&acc).Error; err != nil {
		db.Create(&model.LedgerAccount{UserID: userID, AccountType: accType, Balance: 0})
	}
}
