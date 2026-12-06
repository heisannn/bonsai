package osu

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/labstack/echo/v5"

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
	Replay     bool       `json:"replay"`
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
			HasReplay: sc.Replay,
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

const (
	osrModeVersionSize   = 1 + 4
	osrHeaderStringCount = 3
	osrScoreStatsSize    = 6*2 + 4 + 2 + 1 + 4
	osrTimestampSize     = 8
)

var errBadOSR = errors.New("osr: malformed replay file")

// extractOSRReplayData returns the LZMA-compressed replay frames of an .osr
// file: osu-getreplay.php serves only these, without the .osr header.
func extractOSRReplayData(raw []byte) ([]byte, error) {
	pos := 0
	skip := func(n int) bool {
		if n < 0 || n > len(raw)-pos {
			return false
		}
		pos += n
		return true
	}
	skipString := func() bool {
		if pos >= len(raw) {
			return false
		}
		tag := raw[pos]
		pos++
		switch tag {
		case 0x00:
			return true
		case 0x0b:
			n, read := binary.Uvarint(raw[pos:])
			if read <= 0 || n > uint64(len(raw)) {
				return false
			}
			pos += read
			return skip(int(n))
		default:
			return false
		}
	}
	if !skip(osrModeVersionSize) {
		return nil, errBadOSR
	}
	for range osrHeaderStringCount {
		if !skipString() {
			return nil, errBadOSR
		}
	}
	if !skip(osrScoreStatsSize) {
		return nil, errBadOSR
	}
	if !skipString() {
		return nil, errBadOSR
	}
	if !skip(osrTimestampSize) || len(raw)-pos < 4 {
		return nil, errBadOSR
	}
	n := int64(int32(binary.LittleEndian.Uint32(raw[pos:])))
	pos += 4
	if n <= 0 || n > int64(len(raw)-pos) {
		return nil, errBadOSR
	}
	return raw[pos : pos+int(n)], nil
}

func (s *Server) officialReplayDir() string {
	return filepath.Join(s.cfg.DataDir, "replays", "official")
}

func (s *Server) getOfficialReplay(c *echo.Context, mode int16, scoreID int64) error {
	if !s.useOfficialAPI() || scoreID <= 0 {
		return c.NoContent(http.StatusNotFound)
	}
	modeName, ok := officialosu.ModeName(mode)
	if !ok {
		return c.NoContent(http.StatusNotFound)
	}
	name := modeName + "_" + strconv.FormatInt(scoreID, 10) + ".osr"
	if root, err := os.OpenRoot(s.officialReplayDir()); err == nil {
		data, err := root.ReadFile(name)
		root.Close()
		if err == nil && len(data) > 0 {
			return c.Blob(http.StatusOK, "application/octet-stream", data)
		}
	}

	osr, err := s.official.GetScoreReplay(c.Request().Context(), modeName, scoreID)
	if errors.Is(err, officialosu.ErrNotFound) {
		return c.NoContent(http.StatusNotFound)
	}
	if err != nil {
		s.logger.Warn("official replay download failed", "mode", modeName, "score_id", scoreID, "err", err)
		return c.NoContent(http.StatusNotFound)
	}
	frames, err := extractOSRReplayData(osr)
	if err != nil {
		s.logger.Warn("official replay invalid", "mode", modeName, "score_id", scoreID, "err", err)
		return c.NoContent(http.StatusNotFound)
	}
	if err := writeFileAtomic(s.officialReplayDir(), name, frames); err != nil {
		s.logger.Warn("caching official replay failed", "mode", modeName, "score_id", scoreID, "err", err)
	}
	return c.Blob(http.StatusOK, "application/octet-stream", frames)
}
