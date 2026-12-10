// Package config loads service configuration from environment variables.
package config

import (
	"fmt"
	"log/slog"
	"strconv"
	"strings"
)

// Config is shared by every bonsai service; each reads only the fields it needs.
type Config struct {
	ListenAddr  string     // LISTEN_ADDR
	Domain      string     // DOMAIN
	DatabaseURL string     // DATABASE_URL
	RedisURL    string     // REDIS_URL: empty disables caching
	DataDir     string     // DATA_DIR: replays, screenshots, avatars, .osu files
	LogLevel    slog.Level // LOG_LEVEL: debug, info, warn, error
	LogFormat   string     // LOG_FORMAT: json or text

	MirrorBeatmapURL  string // MIRROR_BEATMAP_URL
	MirrorSearchURL   string // MIRROR_SEARCH_URL
	MirrorDownloadURL string // MIRROR_DOWNLOAD_URL

	OfficialOsuURL      string // OFFICIAL_OSU_URL
	OfficialBeatmapsURL string // OFFICIAL_BEATMAPS_URL
	OfficialAvatarsURL  string // OFFICIAL_AVATARS_URL
	OsuAPIClientID      string // OSU_API_CLIENT_ID
	OsuAPIClientSecret  string // OSU_API_CLIENT_SECRET
	OsuSessionCookie    string // OSU_SESSION_COOKIE
	RedirectOsuURLs     bool   // REDIRECT_OSU_URLS

	DisallowIngameRegistration bool // DISALLOW_INGAME_REGISTRATION

	SeasonalBGs        []string // SEASONAL_BGS, comma-separated URLs
	MenuIconURL        string   // MENU_ICON_URL
	MenuIconOnclickURL string   // MENU_ICON_ONCLICK_URL
	WelcomeMessage     string   // WELCOME_MESSAGE

	CORSOrigins []string // CORS_ORIGINS, comma-separated origins allowed to call api.*
	// BanchoInternalURL is BANCHO_INTERNAL_URL, the base URL api.* reads live
	// bancho state from; empty falls back to the database.
	BanchoInternalURL string
	// CookieSecure is COOKIE_SECURE; unset means SecureCookies decides from Domain.
	CookieSecure *bool
}

// SecureCookies reports whether api.* session cookies carry the Secure flag:
// COOKIE_SECURE when set, otherwise every domain but localhost.
func (c Config) SecureCookies() bool {
	if c.CookieSecure != nil {
		return *c.CookieSecure
	}
	return c.Domain != "localhost"
}

// Default returns the configuration used for unset variables.
func Default() Config {
	return Config{
		ListenAddr:          ":8080",
		Domain:              "localhost",
		DataDir:             "data",
		LogLevel:            slog.LevelInfo,
		LogFormat:           "json",
		MirrorBeatmapURL:    "https://catboy.best/api/v2",
		MirrorSearchURL:     "https://catboy.best/api/search",
		MirrorDownloadURL:   "https://catboy.best/d",
		OfficialOsuURL:      "https://osu.ppy.sh",
		OfficialBeatmapsURL: "https://b.ppy.sh",
		OfficialAvatarsURL:  "https://a.ppy.sh",
		RedirectOsuURLs:     true,
	}
}

// LoadFromEnv reads the configuration through getenv (os.Getenv in production).
// Unset or empty variables keep their Default value.
func LoadFromEnv(getenv func(string) string) (Config, error) {
	c := Default()
	str := func(key string, dst *string) {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			*dst = v
		}
	}
	var errs []string
	boolean := func(key string, dst *bool) {
		v := strings.TrimSpace(getenv(key))
		if v == "" {
			return
		}
		b, err := strconv.ParseBool(v)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %q is not a boolean", key, v))
			return
		}
		*dst = b
	}

	str("LISTEN_ADDR", &c.ListenAddr)
	str("DOMAIN", &c.Domain)
	str("DATABASE_URL", &c.DatabaseURL)
	str("REDIS_URL", &c.RedisURL)
	str("DATA_DIR", &c.DataDir)
	if v := strings.TrimSpace(getenv("LOG_LEVEL")); v != "" {
		var lvl slog.Level
		if err := lvl.UnmarshalText([]byte(v)); err != nil {
			errs = append(errs, fmt.Sprintf("LOG_LEVEL: %q is not a valid log level", v))
		} else {
			c.LogLevel = lvl
		}
	}
	if v := strings.ToLower(strings.TrimSpace(getenv("LOG_FORMAT"))); v != "" {
		switch v {
		case "json", "text":
			c.LogFormat = v
		default:
			errs = append(errs, fmt.Sprintf("LOG_FORMAT: %q must be json or text", v))
		}
	}
	str("MIRROR_BEATMAP_URL", &c.MirrorBeatmapURL)
	str("MIRROR_SEARCH_URL", &c.MirrorSearchURL)
	str("MIRROR_DOWNLOAD_URL", &c.MirrorDownloadURL)
	str("OFFICIAL_OSU_URL", &c.OfficialOsuURL)
	str("OFFICIAL_BEATMAPS_URL", &c.OfficialBeatmapsURL)
	str("OFFICIAL_AVATARS_URL", &c.OfficialAvatarsURL)
	str("OSU_API_CLIENT_ID", &c.OsuAPIClientID)
	str("OSU_API_CLIENT_SECRET", &c.OsuAPIClientSecret)
	str("OSU_SESSION_COOKIE", &c.OsuSessionCookie)
	c.OsuSessionCookie = strings.TrimPrefix(c.OsuSessionCookie, "osu_session=")
	boolean("REDIRECT_OSU_URLS", &c.RedirectOsuURLs)
	boolean("DISALLOW_INGAME_REGISTRATION", &c.DisallowIngameRegistration)
	c.SeasonalBGs = list(getenv("SEASONAL_BGS"))
	c.CORSOrigins = list(getenv("CORS_ORIGINS"))
	if strings.TrimSpace(getenv("COOKIE_SECURE")) != "" {
		var secure bool
		boolean("COOKIE_SECURE", &secure)
		c.CookieSecure = &secure
	}
	str("BANCHO_INTERNAL_URL", &c.BanchoInternalURL)
	str("MENU_ICON_URL", &c.MenuIconURL)
	str("MENU_ICON_ONCLICK_URL", &c.MenuIconOnclickURL)
	c.WelcomeMessage = getenv("WELCOME_MESSAGE")

	if len(errs) > 0 {
		return Config{}, fmt.Errorf("config: %s", strings.Join(errs, "; "))
	}
	return c, nil
}

// list splits a comma-separated variable, dropping blank entries.
func list(v string) []string {
	var out []string
	for item := range strings.SplitSeq(v, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}
