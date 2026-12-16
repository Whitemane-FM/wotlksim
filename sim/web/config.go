package main

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	PublicURL           string
	Host                string
	DataDir             string
	DiscordClientID     string
	DiscordClientSecret string
	DiscordBotToken     string
	DiscordGuildID      string
	SimWorkers          int
	SecureCookies       bool
	SessionTTL          time.Duration
}

func LoadConfig(getenv func(string) string) (Config, error) {
	var c Config

	get := func(key, def string) string {
		if v := getenv(key); v != "" {
			return v
		}
		return def
	}

	c.PublicURL = get("PUBLIC_URL", "http://localhost:3333")
	u, err := url.Parse(c.PublicURL)
	if err != nil || !u.IsAbs() || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return Config{}, fmt.Errorf("PUBLIC_URL must be an absolute http/https URL, got %q", c.PublicURL)
	}
	c.PublicURL = strings.TrimRight(c.PublicURL, "/")
	c.SecureCookies = strings.HasPrefix(c.PublicURL, "https://")

	c.Host = get("HOST", "localhost:3333")
	c.DataDir = get("DATA_DIR", "./data")

	c.DiscordClientID = getenv("DISCORD_CLIENT_ID")
	c.DiscordClientSecret = getenv("DISCORD_CLIENT_SECRET")
	c.DiscordBotToken = getenv("DISCORD_BOT_TOKEN")
	c.DiscordGuildID = getenv("DISCORD_GUILD_ID")
	if (c.DiscordBotToken == "") != (c.DiscordGuildID == "") {
		return Config{}, fmt.Errorf("DISCORD_BOT_TOKEN and DISCORD_GUILD_ID must be set together or both empty")
	}

	workers, err := strconv.Atoi(get("SIM_WORKERS", "1"))
	if err != nil || workers < 1 {
		return Config{}, fmt.Errorf("SIM_WORKERS must be an integer >= 1, got %q", getenv("SIM_WORKERS"))
	}
	c.SimWorkers = workers

	ttlHours, err := strconv.Atoi(get("SESSION_TTL_HOURS", "720"))
	if err != nil || ttlHours < 1 {
		return Config{}, fmt.Errorf("SESSION_TTL_HOURS must be an integer >= 1, got %q", getenv("SESSION_TTL_HOURS"))
	}
	c.SessionTTL = time.Duration(ttlHours) * time.Hour

	return c, nil
}

func (c Config) DBPath() string {
	return filepath.Join(c.DataDir, "wotlksim.db")
}
