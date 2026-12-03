package config

import (
	"os"
	"strconv"
)

type Config struct {
	Port              string
	DBDriver          string // sqlite | postgres
	DBDsn             string
	JWTSecret         string
	MasterEncryptKey  string // 32-byte key for AES-256-GCM
	FingerprintSecret string // HMAC-SHA256 secret for deduplication
	PollIntervalSec   int
	QuoteIntervalSec  int
	SettleFreezeHours int
	EnableMockServers bool
}

func Load() *Config {
	return &Config{
		Port:              getEnv("PORT", "8080"),
		DBDriver:          getEnv("DB_DRIVER", "sqlite"),
		DBDsn:             getEnv("DB_DSN", "ai_relay.db"),
		JWTSecret:         getEnv("JWT_SECRET", "dev-jwt-secret-change-in-production-2026"),
		MasterEncryptKey:  getEnv("MASTER_ENCRYPT_KEY", "0123456789abcdef0123456789abcdef"), // 32 bytes
		FingerprintSecret: getEnv("FINGERPRINT_SECRET", "dev-hmac-fingerprint-secret-2026"),
		PollIntervalSec:   getEnvInt("POLL_INTERVAL_SEC", 20),
		QuoteIntervalSec:  getEnvInt("QUOTE_INTERVAL_SEC", 30),
		SettleFreezeHours: getEnvInt("SETTLE_FREEZE_HOURS", 24),
		EnableMockServers: getEnv("ENABLE_MOCK_SERVERS", "true") == "true",
	}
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
