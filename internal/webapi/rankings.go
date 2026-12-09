package webapi

import (
	"net/http"
	"strings"

	"github.com/labstack/echo/v5"

	api "github.com/heisannn/bonsai/internal/api/web"
	"github.com/heisannn/bonsai/internal/db/sqlc"
)

// GetRankings handles GET /api/v2/rankings/{mode}/{type}.
func (s *Server) GetRankings(c *echo.Context, ruleset api.ModePathParam, kind api.RankingType, params api.GetRankingsParams) error {
	if !kind.Valid() {
		return badRequest(c, "invalid ranking type")
	}
	mode, ok := toMode(ruleset, params.Variant)
	if !ok {
		return badRequest(c, "invalid mode or variant")
	}
	var country *string
	if params.Country != nil && *params.Country != "" {
		code := strings.ToUpper(*params.Country)
		country = &code
	}
	pageNum := int32(1)
	if params.Page != nil {
		pageNum = max(*params.Page, 1)
	}
	limit, _ := page(params.Limit, nil, 50)

	ctx := c.Request().Context()
	rows, err := s.q.ListLeaderboard(ctx, sqlc.ListLeaderboardParams{
		Mode: mode, Country: country, OrderByScore: kind == api.RankingTypeScore,
		MaxRows: limit, RowOffset: (pageNum - 1) * limit,
	})
	if err != nil {
		return err
	}
	total, err := s.q.CountLeaderboard(ctx, sqlc.CountLeaderboardParams{Mode: mode, Country: country})
	if err != nil {
		return err
	}
	out := api.Rankings{Total: int32(total), Ranking: make([]api.UserStatisticsWithUser, len(rows))}
	for i, r := range rows {
		st, err := s.statistics(ctx, r.User, mode)
		if err != nil {
			return err
		}
		out.Ranking[i] = api.UserStatisticsWithUser{
			CountryRank: st.CountryRank, GlobalRank: st.GlobalRank, GradeCounts: st.GradeCounts,
			HitAccuracy: st.HitAccuracy, MaximumCombo: st.MaximumCombo, PlayCount: st.PlayCount, PlayTime: st.PlayTime,
			Pp: st.Pp, RankedScore: st.RankedScore, ReplaysWatchedByOthers: st.ReplaysWatchedByOthers,
			TotalHits: st.TotalHits, TotalScore: st.TotalScore,
			User: s.userCompact(r.User),
		}
	}
	return c.JSON(http.StatusOK, out)
}
