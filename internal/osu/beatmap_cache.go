package osu

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/heisannn/bonsai/internal/db/sqlc"
)

// mirrorTimeout bounds a beatmap metadata request so a slow mirror or API
// cannot stall song select or score submission.
const mirrorTimeout = 5 * time.Second

// tokenRefreshMargin refreshes the OAuth2 access token before it expires.
const tokenRefreshMargin = time.Minute

type osuTokenCache struct {
	mu      sync.Mutex
	token   string
	expires time.Time
}

// beatmapByMD5 looks a beatmap up locally, then on the mirror. It returns
// pgx.ErrNoRows when neither knows the map.
func (s *Server) beatmapByMD5(ctx context.Context, md5 string) (sqlc.Beatmap, error) {
	bm, err := s.q.GetBeatmapByMD5(ctx, md5)
	if isNotFound(err) {
		return s.fetchBeatmapByMD5(ctx, md5)
	}
	return bm, err
}

func (s *Server) beatmapByID(ctx context.Context, id int32) (sqlc.Beatmap, error) {
	bm, err := s.q.GetBeatmapByID(ctx, id)
	if isNotFound(err) {
		return s.fetchBeatmapByID(ctx, id)
	}
	return bm, err
}

func (s *Server) beatmapsetByID(ctx context.Context, id int32) (sqlc.Beatmapset, error) {
	set, err := s.q.GetBeatmapset(ctx, id)
	if isNotFound(err) {
		return s.fetchBeatmapsetByID(ctx, id)
	}
	return set, err
}

func (s *Server) useOfficialAPI() bool {
	return s.cfg.OsuAPIClientID != "" && s.cfg.OsuAPIClientSecret != ""
}

func (s *Server) fetchBeatmapByMD5(ctx context.Context, md5 string) (sqlc.Beatmap, error) {
	if b, err := hex.DecodeString(md5); err != nil || len(b) != 16 {
		return sqlc.Beatmap{}, pgx.ErrNoRows
	}
	var err error
	if s.useOfficialAPI() {
		err = s.cacheFromOfficial(ctx, "/beatmaps/lookup?checksum="+md5)
	} else {
		err = s.cacheFromMirror(ctx, "/md5/"+md5)
	}
	if err != nil {
		return sqlc.Beatmap{}, err
	}
	return s.q.GetBeatmapByMD5(ctx, md5)
}

func (s *Server) fetchBeatmapByID(ctx context.Context, id int32) (sqlc.Beatmap, error) {
	var err error
	if s.useOfficialAPI() {
		err = s.cacheFromOfficial(ctx, fmt.Sprintf("/beatmaps/lookup?id=%d", id))
	} else {
		err = s.cacheFromMirror(ctx, fmt.Sprintf("/b/%d", id))
	}
	if err != nil {
		return sqlc.Beatmap{}, err
	}
	return s.q.GetBeatmapByID(ctx, id)
}

func (s *Server) fetchBeatmapsetByID(ctx context.Context, id int32) (sqlc.Beatmapset, error) {
	var err error
	if s.useOfficialAPI() {
		err = s.cacheFromOfficial(ctx, fmt.Sprintf("/beatmapsets/%d", id))
	} else {
		err = s.cacheFromMirror(ctx, fmt.Sprintf("/s/%d", id))
	}
	if err != nil {
		return sqlc.Beatmapset{}, err
	}
	return s.q.GetBeatmapset(ctx, id)
}

// cacheFromMirror fetches a beatmap or beatmapset from the mirror and stores
// its whole set. Mirror failures are logged and reported as pgx.ErrNoRows, so
// callers treat an unreachable mirror like an unknown map.
func (s *Server) cacheFromMirror(ctx context.Context, path string) error {
	set, maps, err := s.mirrorSet(ctx, path)
	if err != nil {
		s.logger.Warn("beatmap mirror lookup failed", "path", path, "err", err)
		return pgx.ErrNoRows
	}
	return s.upsertBeatmapSet(ctx, set, maps)
}

// cacheFromOfficial fetches a beatmap or beatmapset from the official osu! API
// v2 and stores its whole set. API failures are logged and reported as
// pgx.ErrNoRows so callers treat an unreachable API like an unknown map.
func (s *Server) cacheFromOfficial(ctx context.Context, path string) error {
	set, maps, err := s.officialSet(ctx, path)
	if err != nil {
		s.logger.Warn("official beatmap lookup failed", "path", path, "err", err)
		return pgx.ErrNoRows
	}
	return s.upsertBeatmapSet(ctx, set, maps)
}

func (s *Server) upsertBeatmapSet(ctx context.Context, set sqlc.UpsertBeatmapsetParams, maps []sqlc.UpsertBeatmapParams) error {
	if err := s.q.UpsertBeatmapset(ctx, set); err != nil {
		return err
	}
	for _, bm := range maps {
		if err := s.q.UpsertBeatmap(ctx, bm); err != nil {
			return err
		}
	}
	return nil
}

// officialSet resolves path on the official osu! API v2 to a full set.
// /beatmaps/lookup includes the parent beatmapset metadata without sibling
// beatmaps, so it follows up with /beatmapsets/{id} to cache the whole set.
func (s *Server) officialSet(ctx context.Context, path string) (sqlc.UpsertBeatmapsetParams, []sqlc.UpsertBeatmapParams, error) {
	raw, err := s.officialGet(ctx, path)
	if err != nil {
		return sqlc.UpsertBeatmapsetParams{}, nil, err
	}
	p, err := parseMirrorPayload(raw)
	if err != nil {
		return sqlc.UpsertBeatmapsetParams{}, nil, err
	}
	if p.set == nil || len(p.set.Beatmaps) == 0 {
		var setID int32
		switch {
		case p.set != nil && p.set.ID != 0:
			setID = p.set.ID
		case p.orphan != nil:
			setID = p.orphan.SetID
		}
		if setID != 0 {
			fullRaw, err := s.officialGet(ctx, fmt.Sprintf("/beatmapsets/%d", setID))
			if err == nil {
				if parent, err := parseMirrorPayload(fullRaw); err == nil && parent.set != nil {
					p = mirrorPayload{set: parent.set, orphan: p.orphan}
				}
			} else if p.set == nil {
				return sqlc.UpsertBeatmapsetParams{}, nil, err
			}
		}
	}
	if p.set == nil {
		return sqlc.UpsertBeatmapsetParams{}, nil, errors.New("beatmap lookup returned no set")
	}
	return p.set.rows(p.orphan)
}

func (s *Server) officialGet(ctx context.Context, path string) ([]byte, error) {
	if s.cfg.OfficialOsuURL == "" {
		return nil, errors.New("no official osu URL configured")
	}
	for attempt := range 2 {
		token, err := s.osuAccessToken(ctx)
		if err != nil {
			return nil, err
		}
		raw, status, err := s.officialGetWithToken(ctx, path, token)
		if err == nil {
			return raw, nil
		}
		if status == http.StatusUnauthorized && attempt == 0 {
			s.invalidateOsuToken(token)
			continue
		}
		return nil, err
	}
	return nil, errors.New("official api unauthorized")
}

func (s *Server) officialGetWithToken(ctx context.Context, path, token string) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(ctx, mirrorTimeout)
	defer cancel()
	endpoint := strings.TrimRight(s.cfg.OfficialOsuURL, "/") + "/api/v2" + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "bonsai")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, fmt.Errorf("status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return body, resp.StatusCode, err
}

func (s *Server) invalidateOsuToken(token string) {
	s.osuToken.mu.Lock()
	defer s.osuToken.mu.Unlock()
	if s.osuToken.token == token {
		s.osuToken.token = ""
		s.osuToken.expires = time.Time{}
	}
}

func (s *Server) osuAccessToken(ctx context.Context) (string, error) {
	s.osuToken.mu.Lock()
	defer s.osuToken.mu.Unlock()

	if s.osuToken.token != "" && s.now().Add(tokenRefreshMargin).Before(s.osuToken.expires) {
		return s.osuToken.token, nil
	}

	ctx, cancel := context.WithTimeout(ctx, mirrorTimeout)
	defer cancel()
	form := url.Values{
		"client_id":     {s.cfg.OsuAPIClientID},
		"client_secret": {s.cfg.OsuAPIClientSecret},
		"grant_type":    {"client_credentials"},
		"scope":         {"public"},
	}
	endpoint := strings.TrimRight(s.cfg.OfficialOsuURL, "/") + "/oauth/token"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "bonsai")
	resp, err := s.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("oauth token status %d", resp.StatusCode)
	}
	var payload struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload); err != nil {
		return "", err
	}
	if payload.AccessToken == "" {
		return "", errors.New("oauth token response missing access_token")
	}
	s.osuToken.token = payload.AccessToken
	s.osuToken.expires = s.now().Add(time.Duration(payload.ExpiresIn) * time.Second)
	return s.osuToken.token, nil
}

// mirrorSet resolves path to a full set, following a bare beatmap to its set.
func (s *Server) mirrorSet(ctx context.Context, path string) (sqlc.UpsertBeatmapsetParams, []sqlc.UpsertBeatmapParams, error) {
	raw, err := s.mirrorGet(ctx, path)
	if err != nil {
		return sqlc.UpsertBeatmapsetParams{}, nil, err
	}
	p, err := parseMirrorPayload(raw)
	if err != nil {
		return sqlc.UpsertBeatmapsetParams{}, nil, err
	}
	if p.set == nil {
		raw, err := s.mirrorGet(ctx, fmt.Sprintf("/s/%d", p.orphan.SetID))
		if err != nil {
			return sqlc.UpsertBeatmapsetParams{}, nil, err
		}
		parent, err := parseMirrorPayload(raw)
		if err != nil {
			return sqlc.UpsertBeatmapsetParams{}, nil, err
		}
		if parent.set == nil {
			return sqlc.UpsertBeatmapsetParams{}, nil, errors.New("set lookup returned a beatmap")
		}
		p = mirrorPayload{set: parent.set, orphan: p.orphan}
	}
	return p.set.rows(p.orphan)
}

func (s *Server) mirrorGet(ctx context.Context, path string) ([]byte, error) {
	if s.cfg.MirrorBeatmapURL == "" {
		return nil, errors.New("no beatmap mirror configured")
	}
	ctx, cancel := context.WithTimeout(ctx, mirrorTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(s.cfg.MirrorBeatmapURL, "/")+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "bonsai")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

// apiStatus is an osu!api ranked status, sent as a number or as its name.
type apiStatus int16

var apiStatusNames = map[string]apiStatus{
	"graveyard": -2, "wip": -1, "pending": 0, "ranked": 1, "approved": 2, "qualified": 3, "loved": 4,
}

func (a *apiStatus) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		return nil
	}
	var name string
	if json.Unmarshal(b, &name) == nil {
		v, ok := apiStatusNames[name]
		if !ok {
			return fmt.Errorf("unknown status %q", name)
		}
		*a = v
		return nil
	}
	var n int16
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*a = apiStatus(n)
	return nil
}

// server maps an osu!api status to bancho.py's; graveyard and WIP are pending.
func (a apiStatus) server() int16 {
	switch a {
	case 1:
		return statusRanked
	case 2:
		return statusApproved
	case 3:
		return statusQualified
	case 4:
		return statusLoved
	}
	return statusPending
}

// mirrorTime accepts RFC 3339 and osu!direct's zone-less timestamps (UTC).
type mirrorTime time.Time

func (t *mirrorTime) UnmarshalJSON(b []byte) error {
	var v string
	if err := json.Unmarshal(b, &v); err != nil || v == "" {
		return nil // null or missing timestamps stay zero
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
		if parsed, err := time.Parse(layout, v); err == nil {
			*t = mirrorTime(parsed.UTC())
			return nil
		}
	}
	return fmt.Errorf("unparseable time %q", v)
}

// v2Beatmap is an osu!api v2 beatmap as served by catboy/Mino's /api/v2.
type v2Beatmap struct {
	ID          int32      `json:"id"`
	SetID       int32      `json:"beatmapset_id"`
	Checksum    string     `json:"checksum"`
	Version     string     `json:"version"`
	Filename    string     `json:"filename"`
	Mode        int16      `json:"mode_int"`
	Status      apiStatus  `json:"status"`
	CS          float32    `json:"cs"`
	OD          float32    `json:"accuracy"`
	AR          float32    `json:"ar"`
	HP          float32    `json:"drain"`
	Stars       float32    `json:"difficulty_rating"`
	BPM         float32    `json:"bpm"`
	TotalLength int32      `json:"total_length"`
	LastUpdated mirrorTime `json:"last_updated"`
	Beatmapset  *v2Set     `json:"beatmapset"`
}

type v2Set struct {
	ID          int32       `json:"id"`
	Artist      string      `json:"artist"`
	Title       string      `json:"title"`
	Creator     string      `json:"creator"`
	Status      apiStatus   `json:"status"`
	Video       bool        `json:"video"`
	LastUpdated mirrorTime  `json:"last_updated"`
	Beatmaps    []v2Beatmap `json:"beatmaps"`
}

// v1Set is the osu!direct (v1) shape some mirrors serve instead.
type v1Set struct {
	SetID            int32
	Artist           string
	Title            string
	Creator          string
	RankedStatus     apiStatus
	HasVideo         bool
	LastUpdate       mirrorTime
	ChildrenBeatmaps []struct {
		BeatmapID        int32
		DiffName         string
		FileMD5          string
		Mode             int16
		CS, OD, AR, HP   float32
		DifficultyRating float32
		BPM              float32
		TotalLength      int32
	}
}

func (v v1Set) v2() *v2Set {
	set := &v2Set{ID: v.SetID, Artist: v.Artist, Title: v.Title, Creator: v.Creator,
		Status: v.RankedStatus, Video: v.HasVideo, LastUpdated: v.LastUpdate}
	for _, c := range v.ChildrenBeatmaps {
		set.Beatmaps = append(set.Beatmaps, v2Beatmap{ID: c.BeatmapID, SetID: v.SetID, Checksum: c.FileMD5,
			Version: c.DiffName, Mode: c.Mode, Status: v.RankedStatus, CS: c.CS, OD: c.OD, AR: c.AR, HP: c.HP,
			Stars: c.DifficultyRating, BPM: c.BPM, TotalLength: c.TotalLength})
	}
	return set
}

// mirrorPayload is a parsed mirror response: a set, a beatmap whose set still
// has to be fetched (set nil), or both.
type mirrorPayload struct {
	set    *v2Set
	orphan *v2Beatmap
}

func parseMirrorPayload(raw []byte) (mirrorPayload, error) {
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err != nil {
		return mirrorPayload{}, err
	}
	if _, ok := probe["SetID"]; ok {
		var v1 v1Set
		if err := json.Unmarshal(raw, &v1); err != nil {
			return mirrorPayload{}, err
		}
		return mirrorPayload{set: v1.v2()}, nil
	}
	if _, ok := probe["checksum"]; ok {
		var bm v2Beatmap
		if err := json.Unmarshal(raw, &bm); err != nil {
			return mirrorPayload{}, err
		}
		return mirrorPayload{set: bm.Beatmapset, orphan: &bm}, nil
	}
	var set v2Set
	if err := json.Unmarshal(raw, &set); err != nil {
		return mirrorPayload{}, err
	}
	return mirrorPayload{set: &set}, nil
}

// rows converts the set, plus extra if the set's list lacks it, to upserts.
func (set *v2Set) rows(extra *v2Beatmap) (sqlc.UpsertBeatmapsetParams, []sqlc.UpsertBeatmapParams, error) {
	if set.ID == 0 {
		return sqlc.UpsertBeatmapsetParams{}, nil, errors.New("set has no id")
	}
	maps := set.Beatmaps
	if extra != nil && !containsBeatmap(maps, extra.ID) {
		maps = append(maps, *extra)
	}
	setRow := sqlc.UpsertBeatmapsetParams{ID: set.ID, Artist: set.Artist, Title: set.Title, Creator: set.Creator,
		Status: set.Status.server(), HasVideo: set.Video, LastUpdate: time.Time(set.LastUpdated)}
	var rows []sqlc.UpsertBeatmapParams
	for _, bm := range maps {
		if bm.ID == 0 || bm.Checksum == "" {
			continue
		}
		updated := bm.LastUpdated
		if time.Time(updated).IsZero() {
			updated = set.LastUpdated
		}
		filename := bm.Filename
		if filename == "" {
			filename = beatmapFilename(set.Artist, set.Title, set.Creator, bm.Version)
		}
		rows = append(rows, sqlc.UpsertBeatmapParams{ID: bm.ID, SetID: set.ID, Md5: bm.Checksum,
			Filename: filename, Version: bm.Version, Mode: bm.Mode, Status: bm.Status.server(),
			Cs: bm.CS, Od: bm.OD, Ar: bm.AR, Hp: bm.HP, Stars: bm.Stars, Bpm: bm.BPM,
			LengthSec: bm.TotalLength, LastUpdate: time.Time(updated)})
	}
	return setRow, rows, nil
}

func containsBeatmap(maps []v2Beatmap, id int32) bool {
	for _, bm := range maps {
		if bm.ID == id {
			return true
		}
	}
	return false
}

var filenameEscaper = strings.NewReplacer(`/`, "", `\`, "", ":", "", "*", "", "?", "", `"`, "", "<", "", ">", "", "|", "")

// beatmapFilename builds the .osu filename the client uses for a difficulty.
func beatmapFilename(artist, title, creator, version string) string {
	return filenameEscaper.Replace(fmt.Sprintf("%s - %s (%s) [%s].osu", artist, title, creator, version))
}
