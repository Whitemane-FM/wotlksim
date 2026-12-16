package main

import (
	"path/filepath"
	"testing"
	"time"
)

func envMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadConfigDefaults(t *testing.T) {
	cfg, err := LoadConfig(envMap(map[string]string{}))
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.PublicURL != "http://localhost:3333" {
		t.Errorf("PublicURL = %q, want %q", cfg.PublicURL, "http://localhost:3333")
	}
	if cfg.Host != "localhost:3333" {
		t.Errorf("Host = %q, want %q", cfg.Host, "localhost:3333")
	}
	if cfg.DataDir != "./data" {
		t.Errorf("DataDir = %q, want %q", cfg.DataDir, "./data")
	}
	if cfg.SimWorkers != 1 {
		t.Errorf("SimWorkers = %d, want 1", cfg.SimWorkers)
	}
	if cfg.SessionTTL != 720*time.Hour {
		t.Errorf("SessionTTL = %v, want %v", cfg.SessionTTL, 720*time.Hour)
	}
	if cfg.SecureCookies {
		t.Errorf("SecureCookies = true, want false")
	}
	wantDB := filepath.Join("./data", "wotlksim.db")
	if cfg.DBPath() != wantDB {
		t.Errorf("DBPath() = %q, want %q", cfg.DBPath(), wantDB)
	}
}

func TestLoadConfigValidation(t *testing.T) {
	bad := []struct {
		name string
		env  map[string]string
	}{
		{"public url missing scheme", map[string]string{"PUBLIC_URL": "localhost:3333"}},
		{"public url bad scheme", map[string]string{"PUBLIC_URL": "ftp://x"}},
		{"sim workers zero", map[string]string{"SIM_WORKERS": "0"}},
		{"sim workers not int", map[string]string{"SIM_WORKERS": "abc"}},
		{"session ttl not int", map[string]string{"SESSION_TTL_HOURS": "abc"}},
		{"session ttl zero", map[string]string{"SESSION_TTL_HOURS": "0"}},
		{"bot token without guild", map[string]string{"DISCORD_BOT_TOKEN": "tok"}},
		{"guild without bot token", map[string]string{"DISCORD_GUILD_ID": "123"}},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := LoadConfig(envMap(tc.env)); err == nil {
				t.Fatalf("LoadConfig(%v) succeeded, want error", tc.env)
			}
		})
	}

	cfg, err := LoadConfig(envMap(map[string]string{"PUBLIC_URL": "https://sim.example.com/"}))
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if !cfg.SecureCookies {
		t.Errorf("SecureCookies = false, want true for https")
	}
	if cfg.PublicURL != "https://sim.example.com" {
		t.Errorf("PublicURL = %q, want %q", cfg.PublicURL, "https://sim.example.com")
	}

	cfg, err = LoadConfig(envMap(map[string]string{
		"DISCORD_BOT_TOKEN": "tok",
		"DISCORD_GUILD_ID":  "123",
		"SIM_WORKERS":       "4",
		"SESSION_TTL_HOURS": "24",
		"DATA_DIR":          "/var/lib/wotlksim",
	}))
	if err != nil {
		t.Fatalf("LoadConfig with bot token+guild: %v", err)
	}
	if cfg.SimWorkers != 4 || cfg.SessionTTL != 24*time.Hour {
		t.Errorf("SimWorkers=%d SessionTTL=%v, want 4 and 24h", cfg.SimWorkers, cfg.SessionTTL)
	}
	wantDB := filepath.Join("/var/lib/wotlksim", "wotlksim.db")
	if got := cfg.DBPath(); got != wantDB {
		t.Errorf("DBPath() = %q, want %q", got, wantDB)
	}
}
