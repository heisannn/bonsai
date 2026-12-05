package osu

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/labstack/echo/v5"

	osuapi "github.com/heisannn/bonsai/internal/api/osu"
	"github.com/heisannn/bonsai/internal/db/sqlc"
)

// DownloadBeatmapset handles GET /d/{map_set_id}. A trailing "n" means
// "no video"; the mirror's n=1 means "with video".
func (s *Server) DownloadBeatmapset(c *echo.Context, mapSetId string) error {
	setID, noVideo := strings.CutSuffix(mapSetId, "n")
	n := "1"
	if noVideo {
		n = "0"
	}
	return c.Redirect(http.StatusMovedPermanently, fmt.Sprintf("%s/%s?n=%s", s.cfg.MirrorDownloadURL, setID, n))
}

// directStatusToAPI maps osu!direct's r filter to the osu!api status sent to
// the mirror; ok is false for "no filter".
func directStatusToAPI(r int) (status int, ok bool) {
	switch r {
	case 0, 7: // ranked, played
		return 1, true
	case 2, 5: // pending, graveyard
		return 0, true
	case 3:
		return 3, true
	case 8:
		return 4, true
	}
	return 0, false
}

type mirrorBeatmap struct {
	DifficultyRating float64
	DiffName         string
	CS, OD, AR, HP   json.Number
	Mode             json.Number
}

type mirrorSet struct {
	SetID            json.Number
	Artist           string
	Title            string
	Creator          string
	RankedStatus     json.Number
	LastUpdate       string
	HasVideo         bool
	ChildrenBeatmaps *[]mirrorBeatmap // null or empty for sets the mirror has no difficulties for
}

var directEscaper = strings.NewReplacer("|", "I")

func formatDirectSet(set mirrorSet) string {
	diffs := slices.Clone(*set.ChildrenBeatmaps)
	slices.SortStableFunc(diffs, func(a, b mirrorBeatmap) int {
		switch {
		case a.DifficultyRating < b.DifficultyRating:
			return -1
		case a.DifficultyRating > b.DifficultyRating:
			return 1
		}
		return 0
	})
	parts := make([]string, len(diffs))
	for i, d := range diffs {
		parts[i] = fmt.Sprintf("[%.2f⭐] %s {cs: %s / od: %s / ar: %s / hp: %s}@%s",
			d.DifficultyRating, directEscaper.Replace(d.DiffName), d.CS, d.OD, d.AR, d.HP, d.Mode)
	}
	hasVideo := 0
	if set.HasVideo {
		hasVideo = 1
	}
	return fmt.Sprintf("%s.osz|%s|%s|%s|%s|10.0|%s|%s|0|%d|0|0|0|%s",
		set.SetID, directEscaper.Replace(set.Artist), directEscaper.Replace(set.Title), set.Creator,
		set.RankedStatus, set.LastUpdate, set.SetID, hasVideo, strings.Join(parts, ","))
}

// DirectSearch handles GET /web/osu-search.php by relaying to the mirror.
func (s *Server) DirectSearch(c *echo.Context, params osuapi.DirectSearchParams) error {
	if _, ok, err := s.authOr401(c, params.U, params.H); !ok {
		return err
	}
	u, err := url.Parse(s.cfg.MirrorSearchURL)
	if err != nil {
		return err
	}
	q := u.Query()
	q.Set("amount", "100")
	q.Set("offset", strconv.Itoa(params.P*100))
	if query := decodeName(params.Q); query != "Newest" && query != "Top+Rated" && query != "Most+Played" {
		q.Set("query", query)
	}
	if params.M != -1 {
		q.Set("mode", strconv.Itoa(params.M))
	}
	if status, ok := directStatusToAPI(params.R); ok {
		q.Set("status", strconv.Itoa(status))
	}
	u.RawQuery = q.Encode()

	const mirrorError = "-1\nFailed to retrieve data from the beatmap mirror."
	req, err := http.NewRequestWithContext(c.Request().Context(), http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		s.logger.Warn("beatmap mirror search failed", "err", err)
		return text(c, mirrorError)
	}
	defer resp.Body.Close()
	var sets []mirrorSet
	if resp.StatusCode != http.StatusOK {
		return text(c, mirrorError)
	}
	if err := json.NewDecoder(resp.Body).Decode(&sets); err != nil {
		s.logger.Warn("beatmap mirror returned invalid JSON", "err", err)
		return text(c, mirrorError)
	}

	count := strconv.Itoa(len(sets))
	if len(sets) == 100 {
		count = "101" // tells the client there is another page
	}
	lines := []string{count}
	for _, set := range sets {
		if set.ChildrenBeatmaps == nil || len(*set.ChildrenBeatmaps) == 0 {
			continue
		}
		lines = append(lines, formatDirectSet(set))
	}
	return text(c, strings.Join(lines, "\n"))
}

// DirectSearchSet handles GET /web/osu-search-set.php.
func (s *Server) DirectSearchSet(c *echo.Context, params osuapi.DirectSearchSetParams) error {
	if _, ok, err := s.authOr401(c, params.U, params.H); !ok {
		return err
	}
	ctx := c.Request().Context()

	var (
		bm    sqlc.Beatmap
		setID int32
		err   error
	)
	switch {
	case params.S != nil:
		setID = int32(*params.S)
	case params.B != nil:
		bm, err = s.beatmapByID(ctx, int32(*params.B))
		setID = bm.SetID
	case params.C != nil:
		bm, err = s.beatmapByMD5(ctx, *params.C)
		setID = bm.SetID
	default:
		return c.NoContent(http.StatusOK)
	}
	if isNotFound(err) {
		return c.NoContent(http.StatusOK)
	}
	if err != nil {
		return err
	}
	set, err := s.beatmapsetByID(ctx, setID)
	if isNotFound(err) {
		return c.NoContent(http.StatusOK)
	}
	if err != nil {
		return err
	}
	status, updated := set.Status, set.LastUpdate
	if bm.ID != 0 {
		status, updated = bm.Status, bm.LastUpdate
	}
	return text(c, fmt.Sprintf("%d.osz|%s|%s|%s|%d|10.0|%s|%d|0|0|0|0|0",
		set.ID, set.Artist, set.Title, set.Creator, status, updated.UTC().Format(timeFormat), set.ID))
}
