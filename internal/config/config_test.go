package config

import (
	"log/slog"
	"reflect"
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadFromEnvDefaults(t *testing.T) {
	c, err := LoadFromEnv(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(c, Default()) {
		t.Fatalf("got %+v, want defaults", c)
	}
}

func TestLoadFromEnvOverrides(t *testing.T) {
	c, err := LoadFromEnv(env(map[string]string{
		"LISTEN_ADDR":                  ":9000",
		"DOMAIN":                       "example.com",
		"DATABASE_URL":                 "postgres://x",
		"REDIS_URL":                    "redis://r:6379/0",
		"DATA_DIR":                     "/data",
		"LOG_LEVEL":                    "debug",
		"LOG_FORMAT":                   "text",
		"MIRROR_BEATMAP_URL":           "https://m/api/v2",
		"MIRROR_SEARCH_URL":            "https://m/search",
		"MIRROR_DOWNLOAD_URL":          "https://m/d",
		"OFFICIAL_OSU_URL":             "https://o",
		"OFFICIAL_BEATMAPS_URL":        "https://b",
		"OFFICIAL_AVATARS_URL":         "https://a",
		"OSU_API_CLIENT_ID":            "12345",
		"OSU_API_CLIENT_SECRET":        "secret",
		"OSU_SESSION_COOKIE":           "eyJpdiI6",
		"REDIRECT_OSU_URLS":            "false",
		"DISALLOW_INGAME_REGISTRATION": "1",
		"SEASONAL_BGS":                 " https://a.png, ,https://b.png ",
		"MENU_ICON_URL":                "https://icon",
		"MENU_ICON_ONCLICK_URL":        "https://click",
		"WELCOME_MESSAGE":              "  hi  ",
		"CORS_ORIGINS":                 "http://localhost:5173, ,https://example.com ",
		"BANCHO_INTERNAL_URL":          "http://bancho:8080",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := Config{
		ListenAddr: ":9000", Domain: "example.com", DatabaseURL: "postgres://x", RedisURL: "redis://r:6379/0", DataDir: "/data",
		LogLevel: slog.LevelDebug, LogFormat: "text",
		MirrorBeatmapURL: "https://m/api/v2", MirrorSearchURL: "https://m/search", MirrorDownloadURL: "https://m/d",
		OfficialOsuURL: "https://o", OfficialBeatmapsURL: "https://b", OfficialAvatarsURL: "https://a",
		OsuAPIClientID: "12345", OsuAPIClientSecret: "secret", OsuSessionCookie: "eyJpdiI6",
		RedirectOsuURLs: false, DisallowIngameRegistration: true,
		SeasonalBGs: []string{"https://a.png", "https://b.png"},
		MenuIconURL: "https://icon", MenuIconOnclickURL: "https://click", WelcomeMessage: "  hi  ",
		CORSOrigins:       []string{"http://localhost:5173", "https://example.com"},
		BanchoInternalURL: "http://bancho:8080",
	}
	if !reflect.DeepEqual(c, want) {
		t.Fatalf("got  %+v\nwant %+v", c, want)
	}
}

func TestLoadFromEnvSessionCookiePrefix(t *testing.T) {
	c, err := LoadFromEnv(env(map[string]string{"OSU_SESSION_COOKIE": " osu_session=eyJpdiI6 "}))
	if err != nil {
		t.Fatal(err)
	}
	if c.OsuSessionCookie != "eyJpdiI6" {
		t.Fatalf("OsuSessionCookie = %q", c.OsuSessionCookie)
	}
}

func TestLoadFromEnvBadBool(t *testing.T) {
	_, err := LoadFromEnv(env(map[string]string{"REDIRECT_OSU_URLS": "maybe", "DISALLOW_INGAME_REGISTRATION": "nah"}))
	if err == nil || !strings.Contains(err.Error(), "REDIRECT_OSU_URLS") || !strings.Contains(err.Error(), "DISALLOW_INGAME_REGISTRATION") {
		t.Fatalf("err = %v", err)
	}
}

func TestLoadFromEnvBadLogConfig(t *testing.T) {
	_, err := LoadFromEnv(env(map[string]string{"LOG_LEVEL": "verbose", "LOG_FORMAT": "xml"}))
	if err == nil || !strings.Contains(err.Error(), "LOG_LEVEL") || !strings.Contains(err.Error(), "LOG_FORMAT") {
		t.Fatalf("err = %v", err)
	}
}

func TestSecureCookies(t *testing.T) {
	for _, tc := range []struct {
		env  map[string]string
		want bool
	}{
		{nil, false}, // DOMAIN defaults to localhost
		{map[string]string{"DOMAIN": "example.com"}, true},
		{map[string]string{"DOMAIN": "example.com", "COOKIE_SECURE": "false"}, false},
		{map[string]string{"COOKIE_SECURE": "true"}, true},
	} {
		c, err := LoadFromEnv(env(tc.env))
		if err != nil {
			t.Fatal(err)
		}
		if got := c.SecureCookies(); got != tc.want {
			t.Errorf("SecureCookies(%v) = %v, want %v", tc.env, got, tc.want)
		}
	}
	if _, err := LoadFromEnv(env(map[string]string{"COOKIE_SECURE": "sometimes"})); err == nil ||
		!strings.Contains(err.Error(), "COOKIE_SECURE") {
		t.Fatalf("err = %v", err)
	}
}
