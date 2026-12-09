package webapi

import (
	"net/http"
	"slices"
	"strings"

	"github.com/labstack/echo/v5"

	api "github.com/heisannn/bonsai/internal/api/web"
	"github.com/heisannn/bonsai/internal/db/sqlc"
	"github.com/heisannn/bonsai/internal/ppy"
)

// GetBeatmapset handles GET /api/v2/beatmapsets/{beatmapset}.
func (s *Server) GetBeatmapset(c *echo.Context, id api.BeatmapsetPathParam) error {
	ctx := c.Request().Context()
	set, err := s.q.GetBeatmapset(ctx, id)
	if isNotFound(err) {
		return notFound(c)
	}
	if err != nil {
		return err
	}
	out, err := s.beatmapsetExtended(ctx, set)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, out)
}

// GetBeatmap handles GET /api/v2/beatmaps/{beatmap}.
func (s *Server) GetBeatmap(c *echo.Context, id api.BeatmapPathParam) error {
	ctx := c.Request().Context()
	bm, err := s.q.GetBeatmapByID(ctx, id)
	if isNotFound(err) {
		return notFound(c)
	}
	if err != nil {
		return err
	}
	set, err := s.q.GetBeatmapset(ctx, bm.SetID)
	if isNotFound(err) {
		return notFound(c)
	}
	if err != nil {
		return err
	}
	b := beatmapJSON(bm)
	return c.JSON(http.StatusOK, api.BeatmapExtended{
		Id: b.Id, BeatmapsetId: b.BeatmapsetId, Checksum: b.Checksum, Version: b.Version, Mode: b.Mode,
		ModeInt: b.ModeInt, Status: b.Status, Accuracy: b.Accuracy, Ar: b.Ar, Cs: b.Cs, Drain: b.Drain, Bpm: b.Bpm,
		DifficultyRating: b.DifficultyRating, TotalLength: b.TotalLength, Playcount: b.Playcount,
		Passcount: b.Passcount, LastUpdated: b.LastUpdated,
		Beatmapset: s.beatmapsetCompact(set),
	})
}

// GetBeatmapScores handles GET /api/v2/beatmaps/{beatmap}/scores.
func (s *Server) GetBeatmapScores(c *echo.Context, id api.BeatmapPathParam, params api.GetBeatmapScoresParams) error {
	scope := api.BeatmapScoreScopeGlobal
	if params.Type != nil {
		scope = *params.Type
	}
	if !scope.Valid() {
		return badRequest(c, "invalid type")
	}
	viewer, err := s.resolveAuth(c)
	if err != nil {
		return err
	}
	if viewer == nil && scope != api.BeatmapScoreScopeGlobal {
		return unauthorized(c)
	}
	ctx := c.Request().Context()
	bm, err := s.q.GetBeatmapByID(ctx, id)
	if isNotFound(err) {
		return notFound(c)
	}
	if err != nil {
		return err
	}
	ruleset, _ := modeToRuleset(bm.Mode)
	if params.Mode != nil {
		ruleset = *params.Mode
	}
	mode, ok := toMode(ruleset, params.Variant)
	if !ok {
		return badRequest(c, "invalid mode or variant")
	}
	limit, offset := page(params.Limit, params.Offset, 100)

	q := sqlc.ListMapLeaderboardParams{
		MapMd5: bm.Md5, Mode: mode, OrderByPp: ordersByPP(mode), MaxRows: offset + limit,
		FriendsOnly: scope == api.BeatmapScoreScopeFriends,
	}
	if viewer != nil {
		q.ViewerID = viewer.ID
	}
	if params.Mods != nil && len(*params.Mods) > 0 {
		mods := ppy.AcronymsToMods(*params.Mods)
		q.Mods = &mods
	}
	switch {
	case scope == api.BeatmapScoreScopeCountry:
		q.Country = &viewer.Country
	case params.Country != nil && *params.Country != "":
		code := strings.ToUpper(*params.Country)
		q.Country = &code
	}
	rows, err := s.q.ListMapLeaderboard(ctx, q)
	if err != nil {
		return err
	}
	rows = rows[min(int(offset), len(rows)):]

	ids := make([]int32, len(rows))
	for i, r := range rows {
		ids[i] = r.Score.UserID
	}
	users, err := s.q.ListUsersByIDs(ctx, slices.Compact(slices.Sorted(slices.Values(ids))))
	if err != nil {
		return err
	}
	byID := make(map[int32]sqlc.User, len(users))
	for _, u := range users {
		byID[u.ID] = u
	}
	out := api.BeatmapScores{Scores: make([]api.Score, len(rows))}
	for i, r := range rows {
		out.Scores[i] = s.leaderboardScore(r.Score, bm.ID, byID[r.Score.UserID])
	}

	if viewer != nil {
		if out.UserScore, err = s.viewerScore(c, *viewer, bm, mode); err != nil {
			return err
		}
	}
	return c.JSON(http.StatusOK, out)
}

func (s *Server) leaderboardScore(sc sqlc.Score, beatmapID int32, u sqlc.User) api.Score {
	out := scoreJSON(localFields(sc), beatmapID)
	out.HasReplay = sc.Passed
	uc := s.userCompact(u)
	out.User = &uc
	return out
}

// viewerScore is the viewer's own best on bm with its global position, or
// nil when they have none.
func (s *Server) viewerScore(c *echo.Context, viewer sqlc.User, bm sqlc.Beatmap, mode int16) (*api.BeatmapUserScore, error) {
	ctx := c.Request().Context()
	best, err := s.q.GetBestScore(ctx, sqlc.GetBestScoreParams{UserID: viewer.ID, MapMd5: bm.Md5, Mode: mode})
	if isNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	pos, err := s.q.GetScoreRank(ctx, sqlc.GetScoreRankParams{
		MapMd5: bm.Md5, Mode: mode, OrderByPp: ordersByPP(mode), Pp: best.Pp, Score: best.Score,
	})
	if err != nil {
		return nil, err
	}
	return &api.BeatmapUserScore{Position: pos, Score: s.leaderboardScore(best, bm.ID, viewer)}, nil
}
