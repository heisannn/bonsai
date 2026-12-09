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
	if pageNum-1 > maxOffset/limit {
		return badRequest(c, "page out of range")
	}
	offset := (pageNum - 1) * limit
	var users []sqlc.ListLeaderboardByPPRow
	var total int64
	var err error
	if kind == api.RankingTypeScore {
		var rows []sqlc.ListLeaderboardByScoreRow
		rows, err = s.q.ListLeaderboardByScore(ctx, sqlc.ListLeaderboardByScoreParams{
			Mode: mode, Country: country, MaxRows: limit, RowOffset: offset,
		})
		for _, r := range rows {
			users = append(users, sqlc.ListLeaderboardByPPRow(r))
		}
		if err == nil {
			total, err = s.q.CountLeaderboardByScore(ctx, sqlc.CountLeaderboardByScoreParams{Mode: mode, Country: country})
		}
	} else {
		users, err = s.q.ListLeaderboardByPP(ctx, sqlc.ListLeaderboardByPPParams{
			Mode: mode, Country: country, MaxRows: limit, RowOffset: offset,
		})
		if err == nil {
			total, err = s.q.CountLeaderboardByPP(ctx, sqlc.CountLeaderboardByPPParams{Mode: mode, Country: country})
		}
	}
	if err != nil {
		return err
	}
	out := api.Rankings{Total: int32(total), Ranking: make([]api.UserStatisticsWithUser, len(users))}
	for i, r := range users {
		st := statsJSON(r.UserStat)
		// The position in this list is the global rank, or the country rank
		// when filtered by country.
		pos := offset + int32(i) + 1
		if country == nil {
			st.GlobalRank = &pos
		} else {
			st.CountryRank = &pos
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
