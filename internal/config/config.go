package config

import (
	"encoding/base64"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Config struct {
	Environment     string
	Timezone        *time.Location
	HTTPAddr        string
	DBPath          string
	WASessionDBPath string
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
	sessionPath := value("WA_SESSION_DB_PATH", "./data/whatsapp.db")
	if strings.TrimSpace(sessionPath) == "" || sessionPath == ":memory:" {
		return Config{}, fmt.Errorf("WA_SESSION_DB_PATH must be a persistent file path")
	}
	dbAbs, err := filepath.Abs(dbPath)
	if err != nil {
		return Config{}, fmt.Errorf("resolve APP_DB_PATH: %w", err)
	}
	sessionAbs, err := filepath.Abs(sessionPath)
	if err != nil {
		return Config{}, fmt.Errorf("resolve WA_SESSION_DB_PATH: %w", err)
	}
	if dbAbs == sessionAbs {
		return Config{}, fmt.Errorf("APP_DB_PATH and WA_SESSION_DB_PATH must be separate")
	}
	dbInfo, dbErr := os.Stat(dbPath)
	sessionInfo, sessionErr := os.Stat(sessionPath)
	if dbErr != nil && !os.IsNotExist(dbErr) {
		return Config{}, fmt.Errorf("inspect APP_DB_PATH: %w", dbErr)
	}
	if sessionErr != nil && !os.IsNotExist(sessionErr) {
		return Config{}, fmt.Errorf("inspect WA_SESSION_DB_PATH: %w", sessionErr)
	}
	if dbErr == nil && sessionErr == nil && os.SameFile(dbInfo, sessionInfo) {
		return Config{}, fmt.Errorf("APP_DB_PATH and WA_SESSION_DB_PATH must be separate")
	}

	return Config{
		Environment:     environment,
		Timezone:        timezone,
		HTTPAddr:        addr,
		DBPath:          dbPath,
		WASessionDBPath: sessionPath,
	}, nil
}

type APIKeys struct {
	Owner string
	Sync  string
}

func LoadAPIKeys() (APIKeys, error) {
	owner, err := loadAPIKey("OWNER_API_KEY")
	if err != nil {
		return APIKeys{}, err
	}
	syncKey, err := loadAPIKey("SYNC_API_KEY")
	if err != nil {
		return APIKeys{}, err
	}
	if owner == syncKey {
		return APIKeys{}, fmt.Errorf("OWNER_API_KEY and SYNC_API_KEY must be different")
	}
	return APIKeys{Owner: owner, Sync: syncKey}, nil
}

func loadAPIKey(name string) (string, error) {
	key := os.Getenv(name)
	decoded, err := base64.RawURLEncoding.DecodeString(key)
	if err != nil || len(decoded) != 32 || base64.RawURLEncoding.EncodeToString(decoded) != key {
		return "", fmt.Errorf("%s must be an unpadded base64url-encoded 32-byte key", name)
	}
	return key, nil
}

func value(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return fallback
}
