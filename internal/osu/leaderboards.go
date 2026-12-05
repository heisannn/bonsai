package osu

import (
	"fmt"
	"math"
	"strings"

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

func formatScoreLine(sc sqlc.Score, name string, orderByPp bool, rank int32) string {
	value := sc.Score
	if orderByPp {
		value = int64(math.Round(sc.Pp))
	}
	perfect := 0
	if sc.Perfect {
		perfect = 1
	}
	return fmt.Sprintf("%d|%s|%d|%d|%d|%d|%d|%d|%d|%d|%d|%d|%d|%d|%d|1",
		sc.ID, name, value, sc.MaxCombo, sc.N50, sc.N100, sc.N300, sc.Nmiss, sc.Nkatu, sc.Ngeki,
		perfect, sc.Mods, sc.UserID, rank, sc.PlayedAt.Unix())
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

	bm, err := s.q.GetBeatmapByMD5(ctx, params.C)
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
	var rows []sqlc.ListMapLeaderboardRow
	if !params.S {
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
		if rows, err = s.q.ListMapLeaderboard(ctx, lp); err != nil {
			return err
		}
	}

	lines := []string{
		fmt.Sprintf("%d|false|%d|%d|%d|0|", bm.Status, bm.ID, bm.SetID, len(rows)),
		fmt.Sprintf("0\n%s\n%s", fullName(set, bm), pyFloat(avg)),
	}
	if len(rows) == 0 {
		return text(c, strings.Join(append(lines, "", ""), "\n"))
	}

	best, err := s.q.GetBestScore(ctx, sqlc.GetBestScoreParams{UserID: user.ID, MapMd5: bm.Md5, Mode: mode})
	switch {
	case err == nil:
		rank, err := s.q.GetScoreRank(ctx, sqlc.GetScoreRankParams{
			MapMd5: bm.Md5, Mode: mode, OrderByPp: orderByPp, Pp: best.Pp, Score: best.Score,
		})
		if err != nil {
			return err
		}
		lines = append(lines, formatScoreLine(best, user.Name, orderByPp, rank))
	case isNotFound(err):
		lines = append(lines, "")
	default:
		return err
	}
	for i, row := range rows {
		lines = append(lines, formatScoreLine(row.Score, row.UserName, orderByPp, int32(i+1)))
	}
	return text(c, strings.Join(lines, "\n"))
}
