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
	mode := api.SearchModeAll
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
	if mode == api.SearchModeAll || mode == api.SearchModeUser {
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
	if mode == api.SearchModeAll || mode == api.SearchModeBeatmapset {
		sets, err := s.q.SearchBeatmapsets(ctx, sqlc.SearchBeatmapsetsParams{Pattern: pattern, MaxRows: limit})
		if err != nil {
			return err
		}
		viewer, err := s.resolveAuth(c)
		if err != nil {
			return err
		}
		data, err := s.beatmapsetsExtended(ctx, sets, viewer)
		if err != nil {
			return err
		}
		out.Beatmapset = &api.BeatmapsetSearchResult{Total: int32(len(data)), Data: data}
	}
	return c.JSON(http.StatusOK, out)
}
