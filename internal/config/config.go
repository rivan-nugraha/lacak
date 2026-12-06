package config

import (
	"encoding/base64"
	"fmt"
	"net"
	"os"
	"strings"
	"time"
)

type Config struct {
	Environment string
	Timezone    *time.Location
	HTTPAddr    string
	DBPath      string
}

func Load() (Config, error) {
	environment := value("APP_ENV", "development")
	if environment != "development" && environment != "production" {
		return Config{}, fmt.Errorf("APP_ENV must be development or production")
	}

	timezoneName := value("APP_TIMEZONE", "Asia/Jakarta")
	timezone, err := time.LoadLocation(timezoneName)
	if err != nil {
		return Config{}, fmt.Errorf("invalid APP_TIMEZONE: %w", err)
	}

	addr := value("HTTP_ADDR", "127.0.0.1:8080")
	if _, _, err := net.SplitHostPort(addr); err != nil {
		return Config{}, fmt.Errorf("invalid HTTP_ADDR: %w", err)
	}

	dbPath := value("APP_DB_PATH", "./data/lacak.db")
	if strings.TrimSpace(dbPath) == "" || dbPath == ":memory:" {
		return Config{}, fmt.Errorf("APP_DB_PATH must be a persistent file path")
	}

	return Config{
		Environment: environment,
		Timezone:    timezone,
		HTTPAddr:    addr,
		DBPath:      dbPath,
	}, nil
}

func LoadSyncAPIKey() (string, error) {
	key := os.Getenv("SYNC_API_KEY")
	decoded, err := base64.RawURLEncoding.DecodeString(key)
	if err != nil || len(decoded) != 32 || base64.RawURLEncoding.EncodeToString(decoded) != key {
		return "", fmt.Errorf("SYNC_API_KEY must be an unpadded base64url-encoded 32-byte key")
	}
	return key, nil
}

func value(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return fallback
}
