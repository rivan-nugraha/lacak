package config

import "testing"

func TestLoad(t *testing.T) {
	t.Setenv("APP_ENV", "development")
	t.Setenv("APP_TIMEZONE", "Asia/Jakarta")
	t.Setenv("HTTP_ADDR", "127.0.0.1:8080")
	t.Setenv("APP_DB_PATH", "./data/lacak.db")
	t.Setenv("WA_SESSION_DB_PATH", "./data/whatsapp.db")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddr != "127.0.0.1:8080" || cfg.Timezone.String() != "Asia/Jakarta" {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}

func TestLoadRejectsInvalidConfig(t *testing.T) {
	for _, tt := range []struct {
		key   string
		value string
	}{
		{"APP_ENV", "staging"},
		{"APP_TIMEZONE", "invalid/timezone"},
		{"HTTP_ADDR", "localhost"},
		{"APP_DB_PATH", ":memory:"},
		{"APP_DB_PATH", ""},
		{"WA_SESSION_DB_PATH", ":memory:"},
	} {
		t.Run(tt.key+"_"+tt.value, func(t *testing.T) {
			t.Setenv(tt.key, tt.value)
			if _, err := Load(); err == nil {
				t.Fatal("expected invalid configuration to fail")
			}
		})
	}
}

func TestLoadAPIKeys(t *testing.T) {
	const owner = "MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDE"
	const syncKey = "MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDA"
	for _, tt := range []struct {
		name  string
		owner string
		sync  string
		ok    bool
	}{
		{"valid", owner, syncKey, true},
		{"missing owner", "", syncKey, false},
		{"missing sync", owner, "", false},
		{"short", "c2hvcnQ", syncKey, false},
		{"bad encoding", "!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!", syncKey, false},
		{"same keys", owner, owner, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("OWNER_API_KEY", tt.owner)
			t.Setenv("SYNC_API_KEY", tt.sync)
			_, err := LoadAPIKeys()
			if (err == nil) != tt.ok {
				t.Fatalf("unexpected validation result: %v", err)
			}
		})
	}
}

func TestSessionDatabaseMustBeSeparate(t *testing.T) {
	t.Setenv("APP_DB_PATH", "./data/lacak.db")
	t.Setenv("WA_SESSION_DB_PATH", "./data/../data/lacak.db")
	if _, err := Load(); err == nil {
		t.Fatal("expected same database paths to be rejected")
	}
}
