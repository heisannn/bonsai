// Package officialosu is a read-only client for the official osu! API v2
// (osu.ppy.sh). It only ever issues POST /oauth/token (client_credentials,
// public scope) and GET /api/v2/... requests, so nothing on osu.ppy.sh is
// ever written.
package officialosu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/heisannn/bonsai/internal/cache"
	"github.com/heisannn/bonsai/internal/config"
)

const (
	requestTimeout     = 5 * time.Second
	tokenRefreshMargin = time.Minute
	maxResponseBytes   = 4 << 20
	maxReplayBytes     = 16 << 20
)

// ErrNotFound is returned for an HTTP 404 from the API.
var ErrNotFound = errors.New("officialosu: not found")

// ErrNotConfigured is returned when no API credentials are configured.
var ErrNotConfigured = errors.New("officialosu: OSU_API_CLIENT_ID and OSU_API_CLIENT_SECRET are not configured")

// ModeNames maps a vanilla game mode (0-3) to its API v2 ruleset name.
var ModeNames = [...]string{0: "osu", 1: "taiko", 2: "fruits", 3: "mania"}

// ModeName returns the ruleset name of a vanilla mode; ok is false otherwise.
func ModeName(mode int16) (string, bool) {
	if mode < 0 || int(mode) >= len(ModeNames) {
		return "", false
	}
	return ModeNames[mode], true
}

// Client talks to the official API. A nil *Client is a valid, unconfigured client.
type Client struct {
	baseURL      string
	clientID     string
	clientSecret string
	http         *http.Client
	cache        cache.Store
	logger       *slog.Logger

	mu      sync.Mutex
	token   string
	expires time.Time
}

// New builds a Client from cfg. httpClient nil means http.DefaultClient;
// store nil disables caching of ranking pages.
func New(cfg config.Config, httpClient *http.Client, store cache.Store, logger *slog.Logger) *Client {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &Client{
		baseURL:      strings.TrimRight(cfg.OfficialOsuURL, "/"),
		clientID:     cfg.OsuAPIClientID,
		clientSecret: cfg.OsuAPIClientSecret,
		http:         httpClient,
		cache:        store,
		logger:       logger,
	}
}

// Configured reports whether the client has a URL and credentials.
func (c *Client) Configured() bool {
	return c != nil && c.baseURL != "" && c.clientID != "" && c.clientSecret != ""
}

// Get fetches /api/v2{path}. A revoked token (401) is refreshed once.
func (c *Client) Get(ctx context.Context, path string) ([]byte, error) {
	return c.get(ctx, path, maxResponseBytes)
}

func (c *Client) get(ctx context.Context, path string, maxBytes int64) ([]byte, error) {
	if !c.Configured() {
		return nil, ErrNotConfigured
	}
	for attempt := range 2 {
		token, err := c.accessToken(ctx)
		if err != nil {
			return nil, err
		}
		raw, status, err := c.getWithToken(ctx, path, token, maxBytes)
		if err == nil {
			return raw, nil
		}
		if status == http.StatusUnauthorized && attempt == 0 {
			c.invalidateToken(token)
			continue
		}
		return nil, err
	}
	return nil, errors.New("officialosu: unauthorized")
}

func (c *Client) getWithToken(ctx context.Context, path, token string, maxBytes int64) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/v2"+path, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "bonsai")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return nil, resp.StatusCode, ErrNotFound
	default:
		return nil, resp.StatusCode, fmt.Errorf("officialosu: GET %s: status %d", path, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if int64(len(body)) > maxBytes {
		return nil, resp.StatusCode, fmt.Errorf("officialosu: GET %s: response larger than %d bytes", path, maxBytes)
	}
	return body, resp.StatusCode, nil
}

func (c *Client) invalidateToken(token string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token == token {
		c.token = ""
		c.expires = time.Time{}
	}
}

func (c *Client) accessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && time.Now().Add(tokenRefreshMargin).Before(c.expires) {
		return c.token, nil
	}

	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	form := url.Values{
		"client_id":     {c.clientID},
		"client_secret": {c.clientSecret},
		"grant_type":    {"client_credentials"},
		"scope":         {"public"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/oauth/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "bonsai")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("officialosu: oauth token status %d", resp.StatusCode)
	}
	var payload struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload); err != nil {
		return "", err
	}
	if payload.AccessToken == "" {
		return "", errors.New("officialosu: oauth token response missing access_token")
	}
	c.token = payload.AccessToken
	c.expires = time.Now().Add(time.Duration(payload.ExpiresIn) * time.Second)
	return c.token, nil
}

func (c *Client) getJSON(ctx context.Context, path string, dst any) error {
	raw, err := c.Get(ctx, path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}

// GetUser looks a user up by username in mode.
func (c *Client) GetUser(ctx context.Context, username, mode string) (User, error) {
	var u User
	err := c.getJSON(ctx, fmt.Sprintf("/users/%s/%s?key=username", url.PathEscape(username), mode), &u)
	return u, err
}

// GetUserByID looks a user up by id in mode.
func (c *Client) GetUserByID(ctx context.Context, userID int32, mode string) (User, error) {
	var u User
	err := c.getJSON(ctx, fmt.Sprintf("/users/%d/%s?key=id", userID, mode), &u)
	return u, err
}

// GetUserBestScores returns up to limit of the user's best (pp) scores in mode.
func (c *Client) GetUserBestScores(ctx context.Context, userID int32, mode string, limit int) ([]Score, error) {
	q := url.Values{"mode": {mode}, "limit": {fmt.Sprint(limit)}, "legacy_only": {"1"}}
	var scores []Score
	err := c.getJSON(ctx, fmt.Sprintf("/users/%d/scores/best?%s", userID, q.Encode()), &scores)
	return scores, err
}

// GetScoreReplay downloads the full .osr file of a score in mode.
func (c *Client) GetScoreReplay(ctx context.Context, mode string, scoreID int64) ([]byte, error) {
	return c.get(ctx, fmt.Sprintf("/scores/%s/%d/download", mode, scoreID), maxReplayBytes)
}
