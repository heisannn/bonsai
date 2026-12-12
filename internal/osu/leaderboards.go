package osu

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/labstack/echo/v5"

	osuapi "github.com/heisannn/bonsai/internal/api/osu"
	"github.com/heisannn/bonsai/internal/db/sqlc"
)

const leaderboardSize = 50

// Leaderboard types (the v query param); 0 (local) and 1 (top) are global.
const (
	leaderboardMods    = 2
	leaderboardFriends = 3
	leaderboardCountry = 4
)

// leaderboardMode applies the RX/AP adjustment for leaderboards. Unlike score
// submission, relax wins over autopilot and mania drops relax.
func leaderboardMode(mode int, mods int32) (int16, int32) {
	switch {
	case mods&modRelax != 0:
		if mode == 3 {
			mods &^= modRelax
		} else {
			mode += 4
		}
	case mods&modAutopilot != 0:
		if mode == 0 {
			mode += 8
		} else {
			mods &^= modAutopilot
		}
	}
	return int16(mode), mods
}

// leaderboardEntry is one leaderboard line, from the local DB or Bancho.
// Value is the score for vanilla and rounded pp for RX/AP.
type leaderboardEntry struct {
	ID        int64
	UserID    int32
	UserName  string
	Value     int64
	MaxCombo  int32
	N50       int32
	N100      int32
	N300      int32
	Nmiss     int32
	Nkatu     int32
	Ngeki     int32
	Perfect   bool
	Mods      int32
	PlayedAt  time.Time
	HasReplay bool
}

func entryFromLocalScore(sc sqlc.Score, name string, orderByPp bool) leaderboardEntry {
	value := sc.Score
	if orderByPp {
		value = int64(math.Round(sc.Pp))
	}
	return leaderboardEntry{
		ID: sc.ID, UserID: sc.UserID, UserName: name, Value: value, MaxCombo: sc.MaxCombo,
		N50: sc.N50, N100: sc.N100, N300: sc.N300, Nmiss: sc.Nmiss, Nkatu: sc.Nkatu, Ngeki: sc.Ngeki,
		Perfect: sc.Perfect, Mods: sc.Mods, PlayedAt: sc.PlayedAt, HasReplay: true,
	}
}

func formatScoreLine(e leaderboardEntry, rank int32) string {
	perfect, replay := 0, 0
	if e.Perfect {
		perfect = 1
	}
	if e.HasReplay {
		replay = 1
	}
	var playedAt int64
	if !e.PlayedAt.IsZero() {
		playedAt = e.PlayedAt.Unix()
	}
	return fmt.Sprintf("%d|%s|%d|%d|%d|%d|%d|%d|%d|%d|%d|%d|%d|%d|%d|%d",
		e.ID, e.UserName, e.Value, e.MaxCombo, e.N50, e.N100, e.N300, e.Nmiss, e.Nkatu, e.Ngeki,
		perfect, e.Mods, e.UserID, rank, playedAt, replay)
}

// GetScores handles GET /web/osu-osz2-getscores.php.
func (s *Server) GetScores(c *echo.Context, params osuapi.GetScoresParams) error {
	user, ok, err := s.authOr401(c, params.Us, params.Ha)
	if !ok {
		return err
	}
	ctx := c.Request().Context()
	if params.A {
		s.logger.Warn("client reported AQN files", "user_id", user.ID)
	}
	mode, mods := leaderboardMode(params.M, params.Mods)

	bm, err := s.beatmapByMD5(ctx, params.C)
	if isNotFound(err) {
		// A known filename with a different MD5 means the local copy is outdated.
		_, err := s.q.GetBeatmapByFilename(ctx, params.F)
		if isNotFound(err) {
			return text(c, "-1|false")
		}
		if err != nil {
			return err
		}
		return text(c, "1|false")
	}
	if err != nil {
		return err
	}
	if bm.Status < statusRanked {
		return text(c, fmt.Sprintf("%d|false", bm.Status))
	}
	set, err := s.q.GetBeatmapset(ctx, bm.SetID)
	if err != nil {
		return err
	}
	avg, err := s.q.GetAverageRating(ctx, bm.Md5)
	if err != nil {
		return err
	}

	orderByPp := mode >= 4
	var entries []leaderboardEntry
	fromOfficial := false
	if !params.S {
		if !user.HideOfficialLeaderboard && s.canFetchOfficialLeaderboard(mode, params.V) {
			official, err := s.fetchOfficialLeaderboard(ctx, bm.ID, mode, params.V, mods)
			if err == nil {
				entries, fromOfficial = official, true
			} else {
				s.logger.Warn("official leaderboard fetch failed", "beatmap_id", bm.ID, "mode", mode, "err", err)
			}
		}
		if !fromOfficial {
			lp := sqlc.ListMapLeaderboardParams{
				MapMd5: bm.Md5, Mode: mode, ViewerID: user.ID, OrderByPp: orderByPp, MaxRows: leaderboardSize,
			}
			switch params.V {
			case leaderboardMods:
				lp.Mods = &mods
			case leaderboardFriends:
				lp.FriendsOnly = true
			case leaderboardCountry:
				lp.Country = &user.Country
			}
			rows, err := s.q.ListMapLeaderboard(ctx, lp)
			if err != nil {
				return err
			}
			for _, row := range rows {
				entries = append(entries, entryFromLocalScore(row.Score, row.UserName, orderByPp))
			}
		}
	}

	lines := []string{
		fmt.Sprintf("%d|false|%d|%d|%d|0|", bm.Status, bm.ID, bm.SetID, len(entries)),
		fmt.Sprintf("0\n%s\n%s", fullName(set, bm), pyFloat(avg)),
	}
	if len(entries) == 0 {
		return text(c, strings.Join(append(lines, "", ""), "\n"))
	}

	pb, hasPB, err := s.personalBest(ctx, user, bm.Md5, mode, orderByPp)
	switch {
	case err != nil:
		return err
	case !hasPB:
		lines = append(lines, "")
	case fromOfficial:
		// Official leaderboards are vanilla only, so they rank by score.
		rank := int32(1)
		for _, e := range entries {
			if e.Value > pb.score {
				rank++
			}
		}
		lines = append(lines, formatScoreLine(pb.entry, rank))
	default:
		rank, err := s.q.GetScoreRank(ctx, sqlc.GetScoreRankParams{
			MapMd5: bm.Md5, Mode: mode, OrderByPp: orderByPp, Pp: pb.pp, Score: pb.score,
		})
		if err != nil {
			return err
		}
		lines = append(lines, formatScoreLine(pb.entry, rank))
	}
	for i, e := range entries {
		lines = append(lines, formatScoreLine(e, int32(i+1)))
	}
	return text(c, strings.Join(lines, "\n"))
}

type personalBest struct {
	entry leaderboardEntry
	pp    float64
	score int64
	grade string
}

func (s *Server) personalBest(ctx context.Context, user sqlc.User, md5 string, mode int16, orderByPp bool) (personalBest, bool, error) {
	var pb personalBest
	found := false
	local, err := s.q.GetBestScore(ctx, sqlc.GetBestScoreParams{UserID: user.ID, MapMd5: md5, Mode: mode})
	switch {
	case err == nil:
		pb = personalBest{entry: entryFromLocalScore(local, user.Name, orderByPp), pp: local.Pp, score: local.Score, grade: local.Grade}
		found = true
	case !isNotFound(err):
		return personalBest{}, false, err
	}
	if user.HideOfficialLeaderboard || !impersonated(user, mode) {
		return pb, found, nil
	}
	b, err := s.q.GetBanchoBestScoreByMap(ctx, sqlc.GetBanchoBestScoreByMapParams{UserID: user.ID, MapMd5: md5, Mode: mode})
	switch {
	case isNotFound(err):
		return pb, found, nil
	case err != nil:
		return personalBest{}, false, err
	}
	if found && b.Score <= pb.score {
		return pb, true, nil
	}
	return personalBest{entry: leaderboardEntry{
		ID: b.BanchoScoreID, UserID: user.ID, UserName: user.Name, Value: b.Score, MaxCombo: b.MaxCombo,
		N50: b.N50, N100: b.N100, N300: b.N300, Nmiss: b.Nmiss, Nkatu: b.Nkatu, Ngeki: b.Ngeki,
		Perfect: b.Perfect, Mods: b.Mods, PlayedAt: b.PlayedAt, HasReplay: false,
	}, pp: b.Pp, score: b.Score, grade: b.Grade}, true, nil
}
