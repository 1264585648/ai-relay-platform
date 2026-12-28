package model

import "time"

const (
	RoleAdmin    = "admin"
	RoleAgent    = "agent"
	RoleSupplier = "supplier"
)

// Real-world resource types aligned with lk999 (API Keys + Cloud IAM), G1 (AG/Codex/Kiro), and 004 (Claude Console SK)
const (
	ResTypeOpenAIKey      = "openai_key"
	ResTypeAnthropicKey   = "anthropic_key"
	ResTypeGoogleAIKey    = "google_ai_key"
	ResTypeOpenRouterKey  = "openrouter_key"
	ResTypeVertexADC      = "vertex_adc"
	ResTypeAWSBedrock     = "aws_bedrock"
	ResTypeAzureAI        = "azure_ai"
	ResTypeGoogleAGRT     = "google_ag_rt"
	ResTypeChatGPTCodexRT = "chatgpt_codex_rt"
	ResTypeClaudeSK       = "claude_console_sk"
	ResTypeKiroAccount    = "kiro_account"
)

const (
	ResStatusSubmitted   = "submitted"
	ResStatusValidating  = "validating"
	ResStatusInvalid     = "invalid"
	ResStatusIdlePool    = "idle_pool"
	ResStatusDispatching = "dispatching"
	ResStatusRunning     = "running"
	ResStatusCooldown    = "cooldown"
	ResStatusExhausted   = "exhausted"
	ResStatusBanned      = "banned"
	ResStatusRetired     = "retired" // 退役保留历史产值计入整树结算
	ResStatusSettled     = "settled"
)

const (
	AdapterMockHTTP    = "mock_http"
	AdapterNewAPI      = "new_api"
	AdapterLocalProxy  = "local_proxy"
	AdapterLK999       = "lk999_openapi"
	AdapterG1Supplier  = "g1_supplier"
	AdapterStarcalc004 = "starcalc_004"
)

const (
	AccTypePending     = "pending"
	AccTypeAvailable   = "available"
	AccTypeWithdrawing = "withdrawing"
	AccTypePlatform    = "platform"
)

type User struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	Username     string    `gorm:"uniqueIndex;size:64;not null" json:"username"`
	PasswordHash string    `gorm:"size:255;not null" json:"-"`
	Role         string    `gorm:"size:24;not null;default:supplier" json:"role"`
	ParentID     *uint     `gorm:"index" json:"parent_id"`
	AncestorPath string    `gorm:"size:255;index" json:"ancestor_path"`
	InviteCode   string    `gorm:"uniqueIndex;size:32;not null" json:"invite_code"`
	Status       string    `gorm:"size:24;not null;default:active" json:"status"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type AgentPricingRule struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	AgentID      uint      `gorm:"uniqueIndex:idx_agent_restype;not null" json:"agent_id"`
	ResourceType string    `gorm:"uniqueIndex:idx_agent_restype;size:32;not null" json:"resource_type"`
	SubPrice     float64   `gorm:"not null" json:"sub_price"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type PlatformPricing struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	ResourceType string    `gorm:"uniqueIndex;size:32;not null" json:"resource_type"`
	DisplayName  string    `gorm:"size:64;not null" json:"display_name"`
	Category     string    `gorm:"size:24;not null" json:"category"`                         // api_key | cloud_iam | sub_account
	PricingMode  string    `gorm:"size:24;not null;default:cny_per_usd" json:"pricing_mode"` // discount | cny_per_usd
	DiscountPct  float64   `gorm:"not null;default:0" json:"discount_pct"`                   // e.g. 85.0 for 85%
	ExchangeRate float64   `gorm:"not null;default:6.72" json:"exchange_rate"`               // e.g. 6.72
	BaseBuyPrice float64   `gorm:"not null" json:"base_buy_price"`                           // Unified effective CNY per $1 USD
	Guide        string    `gorm:"type:text" json:"guide"`                                   // 上号须知：格式、代理、并发建议
	UpdatedAt    time.Time `json:"updated_at"`
}

// PriceChangeLog records platform or agent price adjustments for audit & supplier feed.
type PriceChangeLog struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	Scope        string    `gorm:"size:24;not null;default:platform" json:"scope"` // platform | agent
	AgentID      *uint     `gorm:"index" json:"agent_id"`
	ResourceType string    `gorm:"index;size:32;not null" json:"resource_type"`
	OldPrice     float64   `gorm:"not null" json:"old_price"`
	NewPrice     float64   `gorm:"not null" json:"new_price"`
	Reason       string    `gorm:"size:255" json:"reason"`
	CreatedAt    time.Time `json:"created_at"`
}

// Announcement stores admin-published notices shown on the supplier overview sidebar.
type Announcement struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Title     string    `gorm:"size:128;not null" json:"title"`
	Content   string    `gorm:"type:text;not null" json:"content"`
	Level     string    `gorm:"size:16;not null;default:info" json:"level"` // info | warning | urgent
	Active    bool      `gorm:"not null;default:true" json:"active"`
	CreatedAt time.Time `json:"created_at"`
}

type Upstream struct {
	ID                  uint      `gorm:"primaryKey" json:"id"`
	Name                string    `gorm:"uniqueIndex;size:64;not null" json:"name"`
	AdapterType         string    `gorm:"size:32;not null" json:"adapter_type"`
	SyncMode            string    `gorm:"size:24;not null;default:proxy" json:"sync_mode"` // proxy | push
	Endpoint            string    `gorm:"size:255;not null" json:"endpoint"`
	EncryptedCredential string    `gorm:"type:text" json:"-"`
	HasCredential       bool      `gorm:"-" json:"has_credential"`
	CreditLimit         float64   `gorm:"not null;default:10000" json:"credit_limit"`
	UnsettledAmount     float64   `gorm:"not null;default:0" json:"unsettled_amount"`
	CreditScore         float64   `gorm:"not null;default:90" json:"credit_score"`
	SettlementCycleDays int       `gorm:"not null;default:1" json:"settlement_cycle_days"`
	Status              string    `gorm:"size:24;not null;default:active" json:"status"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
}

type UpstreamQuote struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	UpstreamID   uint      `gorm:"uniqueIndex:idx_up_restype;not null" json:"upstream_id"`
	UpstreamName string    `gorm:"size:64" json:"upstream_name"`
	ResourceType string    `gorm:"uniqueIndex:idx_up_restype;size:32;not null" json:"resource_type"`
	PricingMode  string    `gorm:"size:24;not null;default:cny_per_usd" json:"pricing_mode"` // discount | cny_per_usd
	DiscountPct  float64   `gorm:"not null;default:0" json:"discount_pct"`
	ExchangeRate float64   `gorm:"not null;default:6.72" json:"exchange_rate"`
	BuyPrice     float64   `gorm:"not null" json:"buy_price"` // Effective CNY per $1 USD
	DemandQuota  int       `gorm:"not null;default:0" json:"demand_quota"`
	FilledQuota  int       `gorm:"not null;default:0" json:"filled_quota"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type ProxyNode struct {
	ID              uint       `gorm:"primaryKey" json:"id"`
	UserID          uint       `gorm:"index;not null" json:"user_id"`
	Protocol        string     `gorm:"size:16;not null;default:socks5" json:"protocol"` // http | socks5
	Address         string     `gorm:"uniqueIndex;size:255;not null" json:"address"`
	Region          string     `gorm:"size:32;not null;default:US" json:"region"`
	Status          string     `gorm:"size:24;not null;default:idle" json:"status"` // idle | bound | unhealthy
	BoundResourceID *uint      `gorm:"index" json:"bound_resource_id"`
	LastCheckedAt   *time.Time `json:"last_checked_at"`
	FailureCount    int        `gorm:"not null;default:0" json:"failure_count"`
	LastError       string     `gorm:"size:255" json:"last_error"`
	CreatedAt       time.Time  `json:"created_at"`
}

type Resource struct {
	ID                 uint    `gorm:"primaryKey" json:"id"`
	UserID             uint    `gorm:"index;not null" json:"user_id"`
	Username           string  `gorm:"size:64" json:"username"`
	ResourceType       string  `gorm:"index;size:32;not null" json:"resource_type"`
	Category           string  `gorm:"size:24;not null" json:"category"` // api_key | cloud_iam | sub_account
	MaskedCredential   string  `gorm:"size:64;not null" json:"masked_credential"`
	FingerprintHash    string  `gorm:"uniqueIndex;size:64;not null" json:"-"`
	EncryptedPayload   string  `gorm:"type:text;not null" json:"-"`
	CredentialFileName string  `gorm:"size:255" json:"-"`
	DeclaredQuotaUSD   float64 `gorm:"not null;default:0" json:"declared_quota_usd"`
	Tier               string  `gorm:"size:32" json:"tier"`
	TPM                int     `gorm:"not null;default:100000" json:"tpm"`
	RPM                int     `gorm:"not null;default:60" json:"rpm"`
	Concurrency        int     `gorm:"not null;default:8" json:"concurrency"`
	AccountMode        string  `gorm:"size:24;not null;default:normal" json:"account_mode"`   // normal | fast
	ProxyType          string  `gorm:"size:24;not null;default:bind_multi" json:"proxy_type"` // bind_multi | bind_single | bind_custom
	ProxyRegion        string  `gorm:"size:32;default:US" json:"proxy_region"`
	ProxyURL           string  `gorm:"size:255" json:"proxy_url"`
	UpstreamMethod     string  `gorm:"size:24;default:direct" json:"upstream_method"` // direct | cli | cli2
	Remark             string  `gorm:"size:255" json:"remark"`
	Status             string  `gorm:"index;size:24;not null;default:submitted" json:"status"`
	StatusMessage      string  `gorm:"size:255" json:"status_message"`
	CurrentUpstreamID  *uint   `gorm:"index" json:"current_upstream_id"`
	UpstreamName       string  `gorm:"size:64" json:"upstream_name"`
	UpstreamChannelID  string  `gorm:"size:128" json:"upstream_channel_id"`
	VirtualKey         string  `gorm:"size:128" json:"virtual_key"`
	SyncMode           string  `gorm:"size:24" json:"sync_mode"`
	MatchedUpPrice     float64 `gorm:"not null;default:0" json:"matched_up_price"`
	TotalConsumedUSD   float64 `gorm:"not null;default:0" json:"total_consumed_usd"`
	TotalEarnedCNY     float64 `gorm:"not null;default:0" json:"total_earned_cny"`
	// Proxy-mode reconciliation: TotalConsumedUSD is our own gateway metering;
	// UpstreamReportedUSD is what the upstream claims it consumed.
	UpstreamReportedUSD float64    `gorm:"not null;default:0" json:"upstream_reported_usd"`
	ReconcileBaseUSD    float64    `gorm:"not null;default:0" json:"reconcile_base_usd"` // local total when bound to current upstream
	ReconcileAlert      bool       `gorm:"not null;default:false" json:"reconcile_alert"`
	LastPolledAt        *time.Time `json:"last_polled_at"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

type ResourceDispatchLog struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	ResourceID   uint      `gorm:"index;not null" json:"resource_id"`
	UpstreamID   uint      `gorm:"index;not null" json:"upstream_id"`
	UpstreamName string    `gorm:"size:64" json:"upstream_name"`
	Action       string    `gorm:"size:24;not null" json:"action"`
	MatchedPrice float64   `json:"matched_price"`
	RouterScore  float64   `json:"router_score"`
	Reason       string    `gorm:"size:255" json:"reason"`
	CreatedAt    time.Time `json:"created_at"`
}

type UsageRecord struct {
	ID               uint      `gorm:"primaryKey" json:"id"`
	ResourceID       uint      `gorm:"index;not null" json:"resource_id"`
	UserID           uint      `gorm:"index;not null" json:"user_id"`
	UpstreamID       uint      `gorm:"index;not null" json:"upstream_id"`
	IdempotencyKey   string    `gorm:"uniqueIndex;size:128;not null" json:"idempotency_key"`
	PrevTotalUSD     float64   `gorm:"not null" json:"prev_total_usd"`
	CurrTotalUSD     float64   `gorm:"not null" json:"curr_total_usd"`
	DeltaUSD         float64   `gorm:"not null" json:"delta_usd"`
	UpstreamPrice    float64   `gorm:"not null" json:"upstream_price"`
	GrossCNY         float64   `gorm:"not null" json:"gross_cny"`
	SupplierCNY      float64   `gorm:"not null" json:"supplier_cny"`
	AgentCommission  float64   `gorm:"not null" json:"agent_commission"`
	PlatformProfit   float64   `gorm:"not null" json:"platform_profit"`
	InputTokens      int64     `gorm:"not null;default:0" json:"input_tokens"`
	OutputTokens     int64     `gorm:"not null;default:0" json:"output_tokens"`
	CacheTokens      int64     `gorm:"not null;default:0" json:"cache_tokens"`
	ClawbackCNY      float64   `gorm:"not null;default:0" json:"clawback_cny"`
	SettlementStatus string    `gorm:"size:24;not null;default:pending" json:"settlement_status"`
	CreatedAt        time.Time `json:"created_at"`
}

type LedgerAccount struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	UserID      uint      `gorm:"uniqueIndex:idx_user_acctype;not null" json:"user_id"`
	AccountType string    `gorm:"uniqueIndex:idx_user_acctype;size:24;not null" json:"account_type"`
	Balance     float64   `gorm:"not null;default:0" json:"balance"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type LedgerEntry struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	UserID       uint      `gorm:"index;not null" json:"user_id"`
	AccountType  string    `gorm:"size:24;not null" json:"account_type"`
	Direction    string    `gorm:"size:12;not null" json:"direction"`
	Amount       float64   `gorm:"not null" json:"amount"`
	BalanceAfter float64   `gorm:"not null" json:"balance_after"`
	BizType      string    `gorm:"size:32;not null" json:"biz_type"`
	RefID        string    `gorm:"size:64;index" json:"ref_id"`
	Remark       string    `gorm:"size:255" json:"remark"`
	CreatedAt    time.Time `json:"created_at"`
}

type Withdrawal struct {
	ID            uint       `gorm:"primaryKey" json:"id"`
	UserID        uint       `gorm:"index;not null" json:"user_id"`
	Username      string     `gorm:"size:64" json:"username"`
	Amount        float64    `gorm:"not null" json:"amount"`
	Channel       string     `gorm:"size:32;not null" json:"channel"` // usdt_trc20 | usdt_erc20 | binance_uid | alipay
	PayoutAddress string     `gorm:"size:255;not null" json:"payout_address"`
	Status        string     `gorm:"size:24;not null;default:pending" json:"status"`
	TxHash        string     `gorm:"size:128" json:"tx_hash"`
	Remark        string     `gorm:"size:255" json:"remark"`
	ReviewedBy    *uint      `json:"reviewed_by"`
	ReviewedAt    *time.Time `json:"reviewed_at"`
	CreatedAt     time.Time  `json:"created_at"`
}
