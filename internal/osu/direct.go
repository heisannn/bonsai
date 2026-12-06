package osu

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v5"

	osuapi "github.com/heisannn/bonsai/internal/api/osu"
	"github.com/heisannn/bonsai/internal/db/sqlc"
)

// DownloadBeatmapset handles GET /d/{map_set_id}. A trailing "n" means
// "no video"; the mirror's n=1 means "with video".
func (s *Server) DownloadBeatmapset(c *echo.Context, mapSetId string) error {
	setID, noVideo := strings.CutSuffix(mapSetId, "n")
	if s.cfg.OsuSessionCookie != "" && s.cfg.OfficialOsuURL != "" {
		return s.officialDirectDownload(c, setID, noVideo)
	}
	n := "1"
	if noVideo {
		n = "0"
	}
	return c.Redirect(http.StatusMovedPermanently, fmt.Sprintf("%s/%s?n=%s", s.cfg.MirrorDownloadURL, setID, n))
}

const (
	officialDownloadTTL         = 5 * time.Minute
	officialDownloadCachePrefix = "bonsai:official_dl:"
)

// officialDirectDownload redirects with 302 because osu-web's signed URL expires.
func (s *Server) officialDirectDownload(c *echo.Context, setID string, noVideo bool) error {
	id, err := strconv.Atoi(setID)
	if err != nil || id <= 0 {
		return c.NoContent(http.StatusNotFound)
	}
	base := strings.TrimSuffix(s.cfg.OfficialOsuURL, "/")
	key := fmt.Sprintf("%s%d:%t", officialDownloadCachePrefix, id, noVideo)
	if s.cache != nil {
		if loc, ok := s.cachedOfficialDownload(c.Request().Context(), base, key); ok {
			return c.Redirect(http.StatusFound, loc)
		}
	}
	u := fmt.Sprintf("%s/beatmapsets/%d/download", base, id)
	if noVideo {
		u += "?noVideo=1"
	}
	ctx, cancel := context.WithTimeout(c.Request().Context(), mirrorTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	// osu-web rejects downloads whose Referer is not one of its own pages.
	req.Header.Set("Referer", fmt.Sprintf("%s/beatmapsets/%d", base, id))
	req.Header.Set("User-Agent", "bonsai")
	req.AddCookie(&http.Cookie{Name: "osu_session", Value: s.cfg.OsuSessionCookie})

	client := *s.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		s.logger.Warn("official beatmapset download failed", "set_id", id, "err", err)
		return c.NoContent(http.StatusBadGateway)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		loc := resp.Header.Get("Location")
		if !isOfficialDownloadLocation(base, loc) {
			s.logger.Warn("official beatmapset download was not redirected to a file; is OSU_SESSION_COOKIE expired?",
				"set_id", id, "location", loc)
			return c.NoContent(http.StatusBadGateway)
		}
		if s.cache != nil {
			cctx, cancel := context.WithTimeout(c.Request().Context(), cacheTimeout)
			defer cancel()
			if err := s.cache.Set(cctx, key, []byte(loc), officialDownloadTTL); err != nil {
				s.logger.Warn("official beatmapset download cache set failed", "key", key, "err", err)
			}
		}
		return c.Redirect(http.StatusFound, loc)
	case http.StatusNotFound:
		return c.NoContent(http.StatusNotFound)
	case http.StatusTooManyRequests:
		s.logger.Warn("official beatmapset download rate limited", "set_id", id)
		return c.NoContent(http.StatusTooManyRequests)
	}
	s.logger.Warn("official beatmapset download returned unexpected status", "set_id", id, "status", resp.StatusCode)
	return c.NoContent(http.StatusBadGateway)
}

func (s *Server) cachedOfficialDownload(ctx context.Context, base, key string) (string, bool) {
	cctx, cancel := context.WithTimeout(ctx, cacheTimeout)
	defer cancel()
	cached, ok, err := s.cache.Get(cctx, key)
	if err != nil {
		s.logger.Warn("official beatmapset download cache get failed", "key", key, "err", err)
		return "", false
	}
	if !ok {
		return "", false
	}
	loc := string(cached)
	if !isOfficialDownloadLocation(base, loc) {
		s.logger.Warn("official beatmapset download cache entry invalid", "key", key)
		return "", false
	}
	return loc, true
}

// isOfficialDownloadLocation rejects redirects back to an osu-web page, where
// a rejected session or Referer lands.
func isOfficialDownloadLocation(baseURL, loc string) bool {
	target, err := url.Parse(loc)
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" {
		return false
	}
	base, err := url.Parse(baseURL)
	if err != nil {
		return false
	}
	if target.Host != base.Host {
		return true
	}
	p := target.Path
	return p != "" && p != "/" && p != "/home" && p != "/session" &&
		p != "/beatmapsets" && !strings.HasPrefix(p, "/beatmapsets/") && !strings.HasPrefix(p, "/home/")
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

// Played (7) needs a user token, so it searches ranked like the mirror path.
var directStatusToOfficial = map[int]string{
	0: "ranked", 2: "pending", 3: "qualified", 4: "any", 5: "graveyard", 7: "ranked", 8: "loved",
}

// officialDirectSearchPath uses 1-based pages and enables NSFW results because
// client_credentials defaults to hiding explicit beatmaps.
func officialDirectSearchPath(params osuapi.DirectSearchParams) string {
	q := url.Values{"nsfw": {"true"}}
	switch query := decodeName(params.Q); query {
	case "Newest", "":
	case "Top+Rated":
		q.Set("sort", "rating_desc")
	case "Most+Played":
		q.Set("sort", "plays_desc")
	default:
		q.Set("q", query)
	}
	if params.M >= 0 && params.M <= 3 {
		q.Set("m", strconv.Itoa(params.M))
	}
	if status, ok := directStatusToOfficial[params.R]; ok {
		q.Set("s", status)
	}
	q.Set("page", strconv.Itoa(max(params.P, 0)+1))
	return "/beatmapsets/search?" + q.Encode()
}

type directBeatmap struct {
	DifficultyRating float64
	DiffName         string
	CS, OD, AR, HP   json.Number
	Mode             json.Number
}

type directSet struct {
	SetID        json.Number
	Artist       string
	Title        string
	Creator      string
	RankedStatus json.Number
	LastUpdate   string
	HasVideo     bool
	Beatmaps     []directBeatmap `json:"ChildrenBeatmaps"`
}

type directSearchResult struct {
	Sets    []directSet
	HasMore bool
}

type officialSearchResponse struct {
	Beatmapsets []struct {
		ID          json.Number `json:"id"`
		Artist      string      `json:"artist"`
		Title       string      `json:"title"`
		Creator     string      `json:"creator"`
		Ranked      json.Number `json:"ranked"`
		Status      apiStatus   `json:"status"`
		LastUpdated string      `json:"last_updated"`
		Video       bool        `json:"video"`
		Beatmaps    []struct {
			DifficultyRating float64     `json:"difficulty_rating"`
			Version          string      `json:"version"`
			CS               json.Number `json:"cs"`
			Accuracy         json.Number `json:"accuracy"`
			AR               json.Number `json:"ar"`
			Drain            json.Number `json:"drain"`
			ModeInt          json.Number `json:"mode_int"`
		} `json:"beatmaps"`
	} `json:"beatmapsets"`
	CursorString string `json:"cursor_string"`
}

func parseOfficialSearch(raw []byte) (directSearchResult, error) {
	var resp officialSearchResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return directSearchResult{}, err
	}
	res := directSearchResult{Sets: make([]directSet, len(resp.Beatmapsets)), HasMore: resp.CursorString != ""}
	for i, bs := range resp.Beatmapsets {
		ranked := bs.Ranked
		if ranked == "" {
			ranked = json.Number(strconv.Itoa(int(bs.Status)))
		}
		maps := make([]directBeatmap, len(bs.Beatmaps))
		for j, bm := range bs.Beatmaps {
			maps[j] = directBeatmap{
				DifficultyRating: bm.DifficultyRating, DiffName: bm.Version,
				CS: bm.CS, OD: bm.Accuracy, AR: bm.AR, HP: bm.Drain, Mode: bm.ModeInt,
			}
		}
		res.Sets[i] = directSet{
			SetID: bs.ID, Artist: bs.Artist, Title: bs.Title, Creator: bs.Creator,
			RankedStatus: ranked, LastUpdate: bs.LastUpdated, HasVideo: bs.Video, Beatmaps: maps,
		}
	}
	return res, nil
}

var directEscaper = strings.NewReplacer("|", "I")

func formatDirectSet(set directSet) string {
	diffs := slices.Clone(set.Beatmaps)
	slices.SortStableFunc(diffs, func(a, b directBeatmap) int {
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

// formatDirectSearch renders a search result for osu!direct. A count of 101
// tells the client there is another page.
func formatDirectSearch(res directSearchResult) string {
	count := strconv.Itoa(len(res.Sets))
	if res.HasMore {
		count = "101"
	}
	lines := []string{count}
	for _, set := range res.Sets {
		if len(set.Beatmaps) == 0 {
			continue
		}
		lines = append(lines, formatDirectSet(set))
	}
	return strings.Join(lines, "\n")
}

// DirectSearch handles GET /web/osu-search.php.
func (s *Server) DirectSearch(c *echo.Context, params osuapi.DirectSearchParams) error {
	if _, ok, err := s.authOr401(c, params.U, params.H); !ok {
		return err
	}
	if s.useOfficialAPI() {
		return s.officialDirectSearch(c, params)
	}
	return s.mirrorDirectSearch(c, params)
}

func (s *Server) officialDirectSearch(c *echo.Context, params osuapi.DirectSearchParams) error {
	const officialError = "-1\nFailed to retrieve data from osu!."
	raw, err := s.official.Get(c.Request().Context(), officialDirectSearchPath(params))
	if err != nil {
		s.logger.Warn("official beatmap search failed", "err", err)
		return text(c, officialError)
	}
	res, err := parseOfficialSearch(raw)
	if err != nil {
		s.logger.Warn("official beatmap search returned invalid JSON", "err", err)
		return text(c, officialError)
	}
	return text(c, formatDirectSearch(res))
}

func (s *Server) mirrorDirectSearch(c *echo.Context, params osuapi.DirectSearchParams) error {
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
	if resp.StatusCode != http.StatusOK {
		return text(c, mirrorError)
	}
	var sets []directSet
	if err := json.NewDecoder(resp.Body).Decode(&sets); err != nil {
		s.logger.Warn("beatmap mirror returned invalid JSON", "err", err)
		return text(c, mirrorError)
	}
	return text(c, formatDirectSearch(directSearchResult{Sets: sets, HasMore: len(sets) == 100}))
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
