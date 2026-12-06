package osu

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"time"

	"github.com/heisannn/bonsai/internal/officialosu"
)

// canFetchOfficialLeaderboard reports whether the leaderboard comes from
// Bancho. RX/AP have no official leaderboard, and friends/country need a user
// token that client_credentials (public scope) cannot provide.
func (s *Server) canFetchOfficialLeaderboard(mode int16, lbType int) bool {
	if _, ok := officialosu.ModeName(mode); !ok || !s.useOfficialAPI() {
		return false
	}
	return lbType == 0 || lbType == 1 || lbType == leaderboardMods
}

func officialScoresPath(beatmapID int32, mode int16, lbType int, mods int32) string {
	q := url.Values{"mode": {officialosu.ModeNames[mode]}, "legacy_only": {"1"}}
	if lbType == leaderboardMods {
		q["mods[]"] = officialosu.ModsToAcronyms(mods)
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
			Perfect: sc.Perfect, Mods: officialosu.AcronymsToMods(sc.Mods), PlayedAt: time.Time(sc.CreatedAt),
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
	raw, err := s.official.Get(ctx, path)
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
