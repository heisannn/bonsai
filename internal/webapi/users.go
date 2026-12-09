package webapi

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/labstack/echo/v5"

	api "github.com/heisannn/bonsai/internal/api/web"
	"github.com/heisannn/bonsai/internal/auth"
	"github.com/heisannn/bonsai/internal/db/sqlc"
	"github.com/heisannn/bonsai/internal/impersonate"
)

// GetCurrentUser handles GET /api/v2/me.
func (s *Server) GetCurrentUser(c *echo.Context, params api.GetCurrentUserParams) error {
	return s.currentUser(c, api.Osu, params.Variant)
}

// GetCurrentUserByMode handles GET /api/v2/me/{mode}.
func (s *Server) GetCurrentUserByMode(c *echo.Context, mode api.ModePathParam, params api.GetCurrentUserByModeParams) error {
	return s.currentUser(c, mode, params.Variant)
}

func (s *Server) currentUser(c *echo.Context, ruleset api.Ruleset, variant *api.RulesetVariant) error {
	viewer, err := s.resolveAuth(c)
	if err != nil {
		return err
	}
	if viewer == nil {
		return unauthorized(c)
	}
	mode, ok := toMode(ruleset, variant)
	if !ok {
		return badRequest(c, "invalid mode or variant")
	}
	out, err := s.userExtended(c.Request().Context(), *viewer, mode)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, out)
}

// GetUser handles GET /api/v2/users/{user}.
func (s *Server) GetUser(c *echo.Context, user api.UserPathParam, params api.GetUserParams) error {
	return s.userProfile(c, user, api.Osu, params.Variant)
}

// GetUserByMode handles GET /api/v2/users/{user}/{mode}.
func (s *Server) GetUserByMode(c *echo.Context, user api.UserPathParam, mode api.ModePathParam, params api.GetUserByModeParams) error {
	return s.userProfile(c, user, mode, params.Variant)
}

func (s *Server) userProfile(c *echo.Context, ref string, ruleset api.Ruleset, variant *api.RulesetVariant) error {
	mode, ok := toMode(ruleset, variant)
	if !ok {
		return badRequest(c, "invalid mode or variant")
	}
	u, found, err := s.lookupUser(c, ref)
	if err != nil || !found {
		return err
	}
	out, err := s.userExtended(c.Request().Context(), u, mode)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, out)
}

// lookupUser resolves a numeric id or "@name" the viewer may see. When found
// is false the 404 has already been written.
func (s *Server) lookupUser(c *echo.Context, ref string) (u sqlc.User, found bool, err error) {
	ctx := c.Request().Context()
	if name, ok := strings.CutPrefix(ref, "@"); ok {
		u, err = s.q.GetUserBySafeName(ctx, auth.SafeName(name))
	} else if id, perr := strconv.ParseInt(ref, 10, 32); perr == nil {
		u, err = s.q.GetUserByID(ctx, int32(id))
	} else {
		return u, false, notFound(c)
	}
	if isNotFound(err) {
		return u, false, notFound(c)
	}
	if err != nil {
		return u, false, err
	}
	viewer, err := s.resolveAuth(c)
	if err != nil {
		return u, false, err
	}
	if !canSee(viewer, u) {
		return u, false, notFound(c)
	}
	return u, true, nil
}

// GetUserScores handles GET /api/v2/users/{user}/scores/{type}.
func (s *Server) GetUserScores(c *echo.Context, ref api.UserPathParam, kind api.ScoreType, params api.GetUserScoresParams) error {
	if !kind.Valid() {
		return badRequest(c, "invalid score type")
	}
	ruleset := api.Osu
	if params.Mode != nil {
		ruleset = *params.Mode
	}
	mode, ok := toMode(ruleset, params.Variant)
	if !ok {
		return badRequest(c, "invalid mode or variant")
	}
	u, found, err := s.lookupUser(c, ref)
	if err != nil || !found {
		return err
	}
	limit, offset := page(params.Limit, params.Offset, 100)
	ctx := c.Request().Context()

	var out []api.Score
	switch kind {
	case api.Best:
		if u.BanchoUserID != nil && isVanilla(mode) {
			out, err = s.mergedBestScores(ctx, u, mode, limit, offset)
			break
		}
		var rows []sqlc.ListUserBestScoresWithMapsRow
		rows, err = s.q.ListUserBestScoresWithMaps(ctx, sqlc.ListUserBestScoresWithMapsParams{
			UserID: u.ID, Mode: mode, MaxRows: limit, RowOffset: offset,
		})
		if err != nil {
			break
		}
		var sets map[int32]sqlc.Beatmapset
		if sets, err = s.setsOf(ctx, rows); err != nil {
			break
		}
		for i, r := range rows {
			sc := s.localScoreJSON(r.Score, r.Beatmap, lookup(sets, r.Beatmap.SetID), &u)
			sc.Weight = weight(r.Score.Pp, i+int(offset))
			out = append(out, sc)
		}
	case api.Firsts:
		var rows []sqlc.ListUserFirstPlaceScoresRow
		rows, err = s.q.ListUserFirstPlaceScores(ctx, sqlc.ListUserFirstPlaceScoresParams{
			UserID: u.ID, Mode: mode, OrderByPp: ordersByPP(mode), MaxRows: limit, RowOffset: offset,
		})
		for _, r := range rows {
			out = append(out, s.localScoreJSON(r.Score, r.Beatmap, &r.Beatmapset, &u))
		}
	case api.Recent:
		var rows []sqlc.ListUserRecentScoresRow
		rows, err = s.q.ListUserRecentScores(ctx, sqlc.ListUserRecentScoresParams{
			UserID: u.ID, Mode: mode, IncludeFails: params.IncludeFails != nil && *params.IncludeFails,
			MaxRows: limit, RowOffset: offset,
		})
		for _, r := range rows {
			out = append(out, s.localScoreJSON(r.Score, r.Beatmap, &r.Beatmapset, &u))
		}
	}
	if err != nil {
		return err
	}
	if out == nil {
		out = []api.Score{}
	}
	return c.JSON(http.StatusOK, out)
}

// mergedBestScores is an impersonation user's top 100 as Bancho would show
// it: synced Bancho best scores with local bonsai plays merged in by
// impersonate.MergeBestScores, then paged.
func (s *Server) mergedBestScores(ctx context.Context, u sqlc.User, mode int16, limit, offset int32) ([]api.Score, error) {
	bancho, err := s.q.ListBanchoBestScores(ctx, sqlc.ListBanchoBestScoresParams{UserID: u.ID, Mode: mode})
	if err != nil {
		return nil, err
	}
	local, err := s.q.ListUserBestScoresWithMaps(ctx, sqlc.ListUserBestScoresWithMapsParams{
		UserID: u.ID, Mode: mode, MaxRows: 100,
	})
	if err != nil {
		return nil, err
	}

	// Index both sides by the key MergeBestScores dedupes on, so each merged
	// entry traces back to its row.
	banchoByKey := map[string]sqlc.BanchoBestScore{}
	banchoEntries := make([]impersonate.BestScore, len(bancho))
	for i, r := range bancho {
		e := impersonate.BestScore{MapMD5: r.MapMd5, BeatmapID: r.BeatmapID, PP: r.Pp, AccuracyPercent: r.Accuracy, Score: r.Score}
		banchoEntries[i] = e
		if _, dup := banchoByKey[e.MapKey()]; !dup {
			banchoByKey[e.MapKey()] = r
		}
	}
	localByMD5 := map[string]sqlc.ListUserBestScoresWithMapsRow{}
	localEntries := make([]impersonate.BestScore, len(local))
	for i, r := range local {
		localEntries[i] = impersonate.BestScore{
			MapMD5: r.Score.MapMd5, BeatmapID: r.Beatmap.ID, PP: r.Score.Pp, AccuracyPercent: r.Score.Accuracy,
			Score: r.Score.Score, IsLocal: true,
		}
		localByMD5[r.Score.MapMd5] = r
	}
	merged, _ := impersonate.MergeBestScores(banchoEntries, localEntries)
	merged = merged[min(int(offset), len(merged)):]
	merged = merged[:min(int(limit), len(merged))]

	// Load every map and set the page needs up front: Bancho scores by
	// beatmap id, falling back to md5, and sets for both sides.
	var mapIDs []int32
	var md5s []string
	for _, e := range merged {
		if !e.IsLocal {
			r := banchoByKey[e.MapKey()]
			mapIDs = append(mapIDs, r.BeatmapID)
			if r.MapMd5 != "" {
				md5s = append(md5s, r.MapMd5)
			}
		}
	}
	byID, byMD5 := map[int32]sqlc.Beatmap{}, map[string]sqlc.Beatmap{}
	if len(mapIDs) > 0 {
		maps, err := s.q.ListBeatmapsByIDs(ctx, mapIDs)
		if err != nil {
			return nil, err
		}
		if len(md5s) > 0 {
			more, err := s.q.ListBeatmapsByMD5s(ctx, md5s)
			if err != nil {
				return nil, err
			}
			maps = append(maps, more...)
		}
		for _, bm := range maps {
			byID[bm.ID], byMD5[bm.Md5] = bm, bm
		}
	}
	var setIDs []int32
	for _, bm := range byID {
		setIDs = append(setIDs, bm.SetID)
	}
	for _, e := range merged {
		if e.IsLocal {
			setIDs = append(setIDs, localByMD5[e.MapMD5].Beatmap.SetID)
		}
	}
	sets, err := s.setsByID(ctx, setIDs)
	if err != nil {
		return nil, err
	}

	out := make([]api.Score, len(merged))
	for i, e := range merged {
		var sc api.Score
		if e.IsLocal {
			r := localByMD5[e.MapMD5]
			sc = s.localScoreJSON(r.Score, r.Beatmap, lookup(sets, r.Beatmap.SetID), &u)
			src := api.Local
			sc.Source = &src
		} else {
			r := banchoByKey[e.MapKey()]
			bm, ok := byID[r.BeatmapID]
			if !ok && r.MapMd5 != "" {
				bm, ok = byMD5[r.MapMd5]
			}
			var known *sqlc.Beatmap
			if ok {
				known = &bm
			}
			sc = s.banchoScoreJSON(r, known, sets, u)
		}
		sc.Weight = weight(e.PP, int(offset)+i)
		out[i] = sc
	}
	return out, nil
}

// banchoScoreJSON renders a synced Bancho best score, attaching the map and
// set when bonsai knows them.
func (s *Server) banchoScoreJSON(r sqlc.BanchoBestScore, bm *sqlc.Beatmap, sets map[int32]sqlc.Beatmapset, u sqlc.User) api.Score {
	sc := scoreJSON(banchoFields(r), r.BeatmapID)
	src := api.Bancho
	sc.Source = &src
	uc := s.userCompact(u)
	sc.User = &uc
	if bm == nil {
		return sc
	}
	b := beatmapJSON(*bm)
	sc.Beatmap = &b
	if set, ok := sets[bm.SetID]; ok {
		bs := s.beatmapsetCompact(set)
		sc.Beatmapset = &bs
	}
	return sc
}

// setsOf loads the sets of rows' maps in one query.
func (s *Server) setsOf(ctx context.Context, rows []sqlc.ListUserBestScoresWithMapsRow) (map[int32]sqlc.Beatmapset, error) {
	ids := make([]int32, len(rows))
	for i, r := range rows {
		ids[i] = r.Beatmap.SetID
	}
	return s.setsByID(ctx, ids)
}

func (s *Server) setsByID(ctx context.Context, ids []int32) (map[int32]sqlc.Beatmapset, error) {
	out := map[int32]sqlc.Beatmapset{}
	if len(ids) == 0 {
		return out, nil
	}
	sets, err := s.q.ListBeatmapsetsByIDs(ctx, slices.Compact(slices.Sorted(slices.Values(ids))))
	if err != nil {
		return nil, err
	}
	for _, set := range sets {
		out[set.ID] = set
	}
	return out, nil
}

// lookup returns a pointer to m[k], or nil when k is missing.
func lookup[K comparable, V any](m map[K]V, k K) *V {
	if v, ok := m[k]; ok {
		return &v
	}
	return nil
}
