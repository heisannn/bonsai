package osu

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"time"
)

// officialModeNames maps a vanilla game mode to its osu! API v2 ruleset name.
var officialModeNames = [...]string{0: "osu", 1: "taiko", 2: "fruits", 3: "mania"}

// canFetchOfficialLeaderboard reports whether the leaderboard comes from
// Bancho. RX/AP have no official leaderboard, and friends/country need a user
// token that client_credentials (public scope) cannot provide.
func (s *Server) canFetchOfficialLeaderboard(mode int16, lbType int) bool {
	if !s.useOfficialAPI() || mode < 0 || int(mode) >= len(officialModeNames) {
		return false
	}
	return lbType == 0 || lbType == 1 || lbType == leaderboardMods
}

type modDef struct {
	bit     int32
	acronym string
}

var legacyMods = []modDef{
	{1 << 0, "NF"}, {1 << 1, "EZ"}, {1 << 2, "TD"}, {1 << 3, "HD"}, {1 << 4, "HR"}, {1 << 5, "SD"},
	{1 << 6, "DT"}, {1 << 7, "RX"}, {1 << 8, "HT"}, {1 << 9, "NC"}, {1 << 10, "FL"}, {1 << 11, "AT"},
	{1 << 12, "SO"}, {1 << 13, "AP"}, {1 << 14, "PF"}, {1 << 15, "4K"}, {1 << 16, "5K"}, {1 << 17, "6K"},
	{1 << 18, "7K"}, {1 << 19, "8K"}, {1 << 20, "FI"}, {1 << 21, "RD"}, {1 << 22, "CN"}, {1 << 23, "TP"},
	{1 << 24, "9K"}, {1 << 25, "CP"}, {1 << 26, "1K"}, {1 << 27, "3K"}, {1 << 28, "2K"}, {1 << 29, "V2"},
	{1 << 30, "MR"},
}

const (
	modSuddenDeath int32 = 1 << 5
	modDoubleTime  int32 = 1 << 6
	modNightcore   int32 = 1 << 9
	modPerfect     int32 = 1 << 14
)

// modsToAcronyms converts a stable bitmask to API v2 acronyms. Stable sets
// DT alongside NC and SD alongside PF; the API wants only the stronger mod.
func modsToAcronyms(mods int32) []string {
	if mods == 0 {
		return []string{"NM"}
	}
	if mods&modNightcore != 0 {
		mods &^= modDoubleTime
	}
	if mods&modPerfect != 0 {
		mods &^= modSuddenDeath
	}
	var out []string
	for _, m := range legacyMods {
		if mods&m.bit != 0 {
			out = append(out, m.acronym)
		}
	}
	return out
}

// acronymsToMods converts API v2 acronyms to a stable bitmask, restoring the
// implied DT and SD bits stable expects with NC and PF.
func acronymsToMods(acronyms []string) int32 {
	var mods int32
	for _, a := range acronyms {
		for _, m := range legacyMods {
			if m.acronym == a {
				mods |= m.bit
				break
			}
		}
	}
	if mods&modNightcore != 0 {
		mods |= modDoubleTime
	}
	if mods&modPerfect != 0 {
		mods |= modSuddenDeath
	}
	return mods
}

func officialScoresPath(beatmapID int32, mode int16, lbType int, mods int32) string {
	q := url.Values{"mode": {officialModeNames[mode]}, "legacy_only": {"1"}}
	if lbType == leaderboardMods {
		q["mods[]"] = modsToAcronyms(mods)
	}
	return fmt.Sprintf("/beatmaps/%d/scores?%s", beatmapID, q.Encode())
}

type officialScore struct {
	ID         int64      `json:"id"`
	UserID     int32      `json:"user_id"`
	Score      int64      `json:"score"`
	MaxCombo   int32      `json:"max_combo"`
	Perfect    bool       `json:"perfect"`
	Mods       []string   `json:"mods"`
	CreatedAt  mirrorTime `json:"created_at"`
	Statistics struct {
		N50   int32 `json:"count_50"`
		N100  int32 `json:"count_100"`
		N300  int32 `json:"count_300"`
		Nmiss int32 `json:"count_miss"`
		Nkatu int32 `json:"count_katu"`
		Ngeki int32 `json:"count_geki"`
	} `json:"statistics"`
	User *struct {
		Username string `json:"username"`
	} `json:"user"`
}

func parseOfficialScores(raw []byte) ([]leaderboardEntry, error) {
	var payload struct {
		Scores []officialScore `json:"scores"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	scores := payload.Scores[:min(len(payload.Scores), leaderboardSize)]
	entries := make([]leaderboardEntry, 0, len(scores))
	for _, sc := range scores {
		var name string
		if sc.User != nil {
			name = sc.User.Username
		}
		st := sc.Statistics
		entries = append(entries, leaderboardEntry{
			ID: sc.ID, UserID: sc.UserID, UserName: name, Value: sc.Score, MaxCombo: sc.MaxCombo,
			N50: st.N50, N100: st.N100, N300: st.N300, Nmiss: st.Nmiss, Nkatu: st.Nkatu, Ngeki: st.Ngeki,
			Perfect: sc.Perfect, Mods: acronymsToMods(sc.Mods), PlayedAt: time.Time(sc.CreatedAt),
			// Official replays are not on local disk, so the client must not ask for them.
			HasReplay: false,
		})
	}
	return entries, nil
}

const (
	officialLeaderboardTTL         = 60 * time.Second
	officialLeaderboardCachePrefix = "bonsai:official_lb:"
	// cacheTimeout bounds each cache round trip so a slow Redis cannot stall
	// the leaderboard; on timeout the request falls through to the API.
	cacheTimeout = 500 * time.Millisecond
)

func (s *Server) fetchOfficialLeaderboard(ctx context.Context, beatmapID int32, mode int16, lbType int, mods int32) ([]leaderboardEntry, error) {
	path := officialScoresPath(beatmapID, mode, lbType, mods)
	key := officialLeaderboardCachePrefix + path
	if s.cache != nil {
		if entries, ok := s.cachedOfficialLeaderboard(ctx, key); ok {
			return entries, nil
		}
	}
	raw, err := s.officialGet(ctx, path)
	if err != nil {
		return nil, err
	}
	entries, err := parseOfficialScores(raw)
	if err != nil {
		return nil, err
	}
	if s.cache != nil {
		cctx, cancel := context.WithTimeout(ctx, cacheTimeout)
		defer cancel()
		if err := s.cache.Set(cctx, key, raw, officialLeaderboardTTL); err != nil {
			s.logger.Warn("official leaderboard cache set failed", "key", key, "err", err)
		}
	}
	return entries, nil
}

func (s *Server) cachedOfficialLeaderboard(ctx context.Context, key string) ([]leaderboardEntry, bool) {
	cctx, cancel := context.WithTimeout(ctx, cacheTimeout)
	defer cancel()
	cached, ok, err := s.cache.Get(cctx, key)
	if err != nil {
		s.logger.Warn("official leaderboard cache get failed", "key", key, "err", err)
		return nil, false
	}
	if !ok {
		return nil, false
	}
	entries, err := parseOfficialScores(cached)
	if err != nil {
		s.logger.Warn("official leaderboard cache entry invalid", "key", key, "err", err)
		return nil, false
	}
	return entries, true
}
