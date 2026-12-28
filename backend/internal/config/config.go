package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Port                       string
	DBDriver                   string // sqlite | postgres
	DBDsn                      string
	JWTSecret                  string
	MasterEncryptKey           string // 32-byte key for AES-256-GCM
	FingerprintSecret          string // HMAC-SHA256 secret for deduplication
	PollIntervalSec            int
	QuoteIntervalSec           int
	SettleFreezeHours          int
	EnableMockServers          bool
	AppEnv                     string
	EnableCredentialProbe      bool
	CredentialProbeTimeoutSec  int
	CredentialProbeBaseURL     string
	EnableProxyHealthCheck     bool
	ProxyHealthIntervalSec     int
	ProxyFailureThreshold      int
	ProxyProbeURL              string
	LoginRateLimitPerMinute    int
	RegisterRateLimitPerMinute int
	UsageTokenUSDPer1K         float64
	RelayProxyBaseURL          string
	// RelayUseMockLLM routes gateway traffic to the built-in mock LLM when
	// mock servers are enabled and no RELAY_PROXY_BASE_URL is configured.
	RelayUseMockLLM bool
	// Reconciliation: alert when upstream-reported usage is lower than our
	// own gateway metering by more than max(USD, Pct% of local usage).
	ReconcileTolerancePct float64
	ReconcileToleranceUSD float64
	SettleFX              float64 // Reference CNY/USDT settlement exchange rate
}

func Load() *Config {
	loadDotEnv(".env")
	return &Config{
		Port:                       getEnv("PORT", "8080"),
		DBDriver:                   getEnv("DB_DRIVER", "sqlite"),
		DBDsn:                      getEnv("DB_DSN", "ai_relay.db"),
		JWTSecret:                  getEnv("JWT_SECRET", "dev-jwt-secret-change-in-production-2026"),
		MasterEncryptKey:           getEnv("MASTER_ENCRYPT_KEY", "0123456789abcdef0123456789abcdef"), // 32 bytes
		FingerprintSecret:          getEnv("FINGERPRINT_SECRET", "dev-hmac-fingerprint-secret-2026"),
		PollIntervalSec:            getEnvInt("POLL_INTERVAL_SEC", 20),
		QuoteIntervalSec:           getEnvInt("QUOTE_INTERVAL_SEC", 30),
		SettleFreezeHours:          getEnvInt("SETTLE_FREEZE_HOURS", 24),
		EnableMockServers:          getEnv("ENABLE_MOCK_SERVERS", "true") == "true",
		AppEnv:                     getEnv("APP_ENV", getEnv("ENV", "development")),
		EnableCredentialProbe:      getEnv("ENABLE_CREDENTIAL_PROBE", "false") == "true",
		CredentialProbeTimeoutSec:  getEnvInt("CREDENTIAL_PROBE_TIMEOUT_SEC", 8),
		CredentialProbeBaseURL:     getEnv("CREDENTIAL_PROBE_BASE_URL", ""),
		EnableProxyHealthCheck:     getEnv("ENABLE_PROXY_HEALTH_CHECK", "false") == "true",
		ProxyHealthIntervalSec:     getEnvInt("PROXY_HEALTH_INTERVAL_SEC", 60),
		ProxyFailureThreshold:      getEnvInt("PROXY_FAILURE_THRESHOLD", 3),
		ProxyProbeURL:              getEnv("PROXY_PROBE_URL", "https://api.ipify.org?format=json"),
		LoginRateLimitPerMinute:    getEnvInt("LOGIN_RATE_LIMIT_PER_MINUTE", 30),
		RegisterRateLimitPerMinute: getEnvInt("REGISTER_RATE_LIMIT_PER_MINUTE", 10),
		UsageTokenUSDPer1K:         getEnvFloat("USAGE_TOKEN_USD_PER_1K", 0.002),
		RelayProxyBaseURL:          getEnv("RELAY_PROXY_BASE_URL", ""),
		RelayUseMockLLM:            getEnv("RELAY_USE_MOCK_LLM", "true") == "true",
		ReconcileTolerancePct:      getEnvFloat("RECONCILE_TOLERANCE_PCT", 3),
		ReconcileToleranceUSD:      getEnvFloat("RECONCILE_TOLERANCE_USD", 0.5),
		SettleFX:                   getEnvFloat("SETTLE_FX", 6.72),
	}
}

// Validate enforces strong secrets only for production. Development keeps the
// documented defaults so a zero-config local SQLite launch remains available.
func (c *Config) Validate() error {
	if c.Port == "" || c.DBDriver == "" || c.DBDsn == "" {
		return errors.New("PORT、DB_DRIVER、DB_DSN 不能为空")
	}
	if c.CredentialProbeTimeoutSec <= 0 || c.ProxyHealthIntervalSec <= 0 || c.ProxyFailureThreshold <= 0 {
		return errors.New("探活超时、代理健康周期和失败阈值必须为正数")
	}
	if c.LoginRateLimitPerMinute <= 0 || c.RegisterRateLimitPerMinute <= 0 {
		return errors.New("登录和注册限流阈值必须为正数")
	}
	if strings.EqualFold(c.AppEnv, "production") {
		if len(c.JWTSecret) < 32 || len(c.MasterEncryptKey) != 32 || len(c.FingerprintSecret) < 32 {
			return fmt.Errorf("生产环境密钥强度不足，JWT/FINGERPRINT 至少 32 字符，MASTER_ENCRYPT_KEY 必须 32 字节")
		}
		for _, secret := range []string{c.JWTSecret, c.MasterEncryptKey, c.FingerprintSecret} {
			if strings.Contains(strings.ToLower(secret), "change-in-production") || strings.HasPrefix(secret, "dev-") {
				return errors.New("生产环境禁止使用开发默认密钥")
			}
		}
	}
	return nil
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}

func getEnvFloat(key string, fallback float64) float64 {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.ParseFloat(v, 64); err == nil {
			return n
		}
	}
	return fallback
}

func loadDotEnv(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.TrimSpace(parts[0])
		value := strings.Trim(strings.TrimSpace(parts[1]), "\"'")
		if key != "" && os.Getenv(key) == "" {
			_ = os.Setenv(key, value)
		}
	}
}
