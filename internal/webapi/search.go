package webapi

import (
	"net/http"
	"strings"

	"github.com/labstack/echo/v5"

	api "github.com/heisannn/bonsai/internal/api/web"
	"github.com/heisannn/bonsai/internal/db/sqlc"
)

// Search handles GET /api/v2/search.
func (s *Server) Search(c *echo.Context, params api.SearchParams) error {
	mode := api.All
	if params.Mode != nil {
		mode = *params.Mode
	}
	if !mode.Valid() {
		return badRequest(c, "invalid search mode")
	}
	var query string
	if params.Query != nil {
		query = strings.TrimSpace(*params.Query)
	}
	limit, _ := page(params.Limit, nil, 100)
	pattern := likePattern(query)
	ctx := c.Request().Context()

	var out api.SearchResult
	if mode == api.All || mode == api.User {
		users, err := s.q.SearchUsers(ctx, sqlc.SearchUsersParams{Pattern: pattern, MaxRows: limit})
		if err != nil {
			return err
		}
		res := api.UserSearchResult{Total: int32(len(users)), Data: make([]api.UserCompact, len(users))}
		for i, u := range users {
			res.Data[i] = s.userCompact(u)
		}
		out.User = &res
	}
	if mode == api.All || mode == api.Beatmapset {
		sets, err := s.q.SearchBeatmapsets(ctx, sqlc.SearchBeatmapsetsParams{Pattern: pattern, MaxRows: limit})
		if err != nil {
			return err
		}
		res := api.BeatmapsetSearchResult{Total: int32(len(sets)), Data: make([]api.BeatmapsetExtended, len(sets))}
		for i, set := range sets {
			if res.Data[i], err = s.beatmapsetExtended(ctx, set); err != nil {
				return err
			}
		}
		out.Beatmapset = &res
	}
	return c.JSON(http.StatusOK, out)
}
