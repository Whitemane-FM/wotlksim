package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const discordDefaultAPIBase = "https://discord.com/api"

type discordOAuth struct {
	clientID     string
	clientSecret string
	publicURL    string
	apiBase      string
	httpClient   *http.Client
}

func newDiscordOAuth(cfg Config) DiscordOAuthClient {
	if cfg.DiscordClientID == "" || cfg.DiscordClientSecret == "" {
		return nil
	}
	return newDiscordOAuthWithBase(cfg, discordDefaultAPIBase)
}

func newDiscordOAuthWithBase(cfg Config, apiBase string) *discordOAuth {
	return &discordOAuth{
		clientID:     cfg.DiscordClientID,
		clientSecret: cfg.DiscordClientSecret,
		publicURL:    strings.TrimRight(cfg.PublicURL, "/"),
		apiBase:      strings.TrimRight(apiBase, "/"),
		httpClient:   &http.Client{Timeout: 15 * time.Second},
	}
}

func (d *discordOAuth) redirectURI() string {
	return d.publicURL + "/auth/discord/callback"
}

func (d *discordOAuth) AuthCodeURL(state string) string {
	return "https://discord.com/oauth2/authorize?" + strings.Join([]string{
		"client_id=" + url.QueryEscape(d.clientID),
		"redirect_uri=" + url.QueryEscape(d.redirectURI()),
		"response_type=code",
		"scope=identify%20guilds",
		"state=" + url.QueryEscape(state),
	}, "&")
}

type discordTokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int64  `json:"expires_in"`
	Scope       string `json:"scope"`
}

type discordUserResponse struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Avatar   string `json:"avatar"`
}

type discordGuildResponse struct {
	ID string `json:"id"`
}

func (d *discordOAuth) Exchange(ctx context.Context, code string) (DiscordIdentity, []string, error) {
	form := url.Values{}
	form.Set("client_id", d.clientID)
	form.Set("client_secret", d.clientSecret)
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", d.redirectURI())

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.apiBase+"/oauth2/token", strings.NewReader(form.Encode()))
	if err != nil {
		return DiscordIdentity{}, nil, fmt.Errorf("create discord token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := d.httpClient.Do(req)
	if err != nil {
		return DiscordIdentity{}, nil, fmt.Errorf("discord token request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return DiscordIdentity{}, nil, fmt.Errorf("discord token exchange failed: %s", responseSnippet(resp))
	}
	var tokenResp discordTokenResponse
	if err := json.NewDecoder(resp.Body).Decode(&tokenResp); err != nil {
		return DiscordIdentity{}, nil, fmt.Errorf("decode discord token response: %w", err)
	}
	if tokenResp.AccessToken == "" {
		return DiscordIdentity{}, nil, errors.New("discord token response missing access_token")
	}

	var user discordUserResponse
	if err := d.getJSON(ctx, tokenResp.AccessToken, "/users/@me", &user); err != nil {
		return DiscordIdentity{}, nil, err
	}
	if user.ID == "" {
		return DiscordIdentity{}, nil, errors.New("discord user response missing id")
	}

	var guildsResp []discordGuildResponse
	if err := d.getJSON(ctx, tokenResp.AccessToken, "/users/@me/guilds", &guildsResp); err != nil {
		return DiscordIdentity{}, nil, err
	}
	guildIDs := make([]string, 0, len(guildsResp))
	for _, g := range guildsResp {
		if g.ID != "" {
			guildIDs = append(guildIDs, g.ID)
		}
	}

	return DiscordIdentity{
		ID:       user.ID,
		Username: user.Username,
		Avatar:   user.Avatar,
	}, guildIDs, nil
}

func (d *discordOAuth) getJSON(ctx context.Context, accessToken, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.apiBase+path, nil)
	if err != nil {
		return fmt.Errorf("create discord %s request: %w", path, err)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")

	resp, err := d.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("discord %s request: %w", path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("discord %s failed: %s", path, responseSnippet(resp))
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("decode discord %s response: %w", path, err)
	}
	return nil
}

func responseSnippet(resp *http.Response) string {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	text := strings.TrimSpace(string(body))
	if text == "" {
		return resp.Status
	}
	return fmt.Sprintf("%s: %s", resp.Status, text)
}
