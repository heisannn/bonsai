// Package webapi serves api.*: the JSON API the bonsai web frontend uses, a
// subset of osu!api v2 plus bonsai extensions under /api/v2/bonsai.
package webapi

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	api "github.com/heisannn/bonsai/internal/api/web"
	"github.com/heisannn/bonsai/internal/auth"
	"github.com/heisannn/bonsai/internal/config"
	"github.com/heisannn/bonsai/internal/db/sqlc"
	"github.com/heisannn/bonsai/internal/ppy"
)

// onlineWindow is how recently a bancho session must have been seen for the
// player to count as online, as in the osu service.
const onlineWindow = 5 * time.Minute

// maxOffset caps offset-paged lists so offset + limit stays far from int32 overflow.
const maxOffset = 10000

// TxFunc runs fn against queries inside one database transaction.
type TxFunc func(ctx context.Context, fn func(sqlc.Querier) error) error

// Server implements api.ServerInterface.
type Server struct {
	q      sqlc.Querier
	tx     TxFunc // nil runs transactional work directly on q
	cfg    config.Config
	logger *slog.Logger
	now    func() time.Time
	// authRate limits login and register attempts per client IP.
	authRate middleware.RateLimiterMemoryStoreConfig
}

var _ api.ServerInterface = (*Server)(nil)

// defaultAuthRate allows bursts of 20 auth attempts per IP, refilling one
// every three seconds.
var defaultAuthRate = middleware.RateLimiterMemoryStoreConfig{Rate: 1.0 / 3, Burst: 20, ExpiresIn: 10 * time.Minute}

// NewServer builds a Server. A nil logger discards logs; a nil tx runs
// registration without a transaction.
func NewServer(q sqlc.Querier, tx TxFunc, cfg config.Config, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &Server{q: q, tx: tx, cfg: cfg, logger: logger, now: time.Now, authRate: defaultAuthRate}
}

func (s *Server) inTx(ctx context.Context, fn func(sqlc.Querier) error) error {
	if s.tx == nil {
		return fn(s.q)
	}
	return s.tx(ctx, fn)
}

func isNotFound(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

func errorJSON(c *echo.Context, code int, msg string) error {
	return c.JSON(code, api.ErrorResponse{Error: msg})
}

func badRequest(c *echo.Context, msg string) error { return errorJSON(c, http.StatusBadRequest, msg) }
func unauthorized(c *echo.Context) error {
	return errorJSON(c, http.StatusUnauthorized, "unauthorized")
}
func notFound(c *echo.Context) error { return errorJSON(c, http.StatusNotFound, "not found") }

// page clamps limit to [1, maxLimit] (default 50) and offset to [0, maxOffset].
func page(limit, offset *int32, maxLimit int32) (int32, int32) {
	l, o := int32(50), int32(0)
	if limit != nil {
		l = *limit
	}
	if offset != nil {
		o = *offset
	}
	return min(max(l, 1), maxLimit), min(max(o, 0), maxOffset)
}

func (s *Server) avatarURL(userID int32) string {
	return "https://a." + s.cfg.Domain + "/" + strconv.Itoa(int(userID))
}

func (s *Server) previewURL(setID int32) string {
	return "https://b." + s.cfg.Domain + "/preview/" + strconv.Itoa(int(setID)) + ".mp3"
}

func covers(setID int32) api.BeatmapCovers {
	base := "https://assets.ppy.sh/beatmaps/" + strconv.Itoa(int(setID)) + "/covers/"
	return api.BeatmapCovers{
		Cover: base + "cover.jpg", Card: base + "card.jpg", List: base + "list.jpg", Slimcover: base + "slimcover.jpg",
	}
}

// apiStatus maps bancho.py's ranked status to osu!api's.
func apiStatus(status int16) int32 {
	switch status {
	case 2:
		return 1 // ranked
	case 3:
		return 2 // approved
	case 4:
		return 3 // qualified
	case 5:
		return 4 // loved
	}
	return 0 // pending
}

func countryName(code string) string {
	region, err := language.ParseRegion(code)
	if err != nil {
		return code
	}
	if name := display.English.Regions().Name(region); name != "" && name != "Unknown Region" {
		return name
	}
	return code
}

// canSee reports whether viewer may see u: unrestricted users are public,
// restricted ones only to themselves and staff.
func canSee(viewer *sqlc.User, u sqlc.User) bool {
	if auth.Privileges(u.Privileges).Has(auth.PrivUnrestricted) {
		return true
	}
	if viewer == nil {
		return false
	}
	return viewer.ID == u.ID || auth.Privileges(viewer.Privileges)&(auth.PrivModerator|auth.PrivAdmin|auth.PrivOwner) != 0
}

func (s *Server) userCompact(u sqlc.User) api.UserCompact {
	p := auth.Privileges(u.Privileges)
	return api.UserCompact{
		Id:           u.ID,
		Username:     u.Name,
		CountryCode:  u.Country,
		AvatarUrl:    s.avatarURL(u.ID),
		IsRestricted: !p.Has(auth.PrivUnrestricted),
		IsSupporter:  p.Has(auth.PrivSupporter),
		Privileges:   u.Privileges,
	}
}

func beatmapJSON(bm sqlc.Beatmap) api.Beatmap {
	ruleset, _ := modeToRuleset(bm.Mode)
	return api.Beatmap{
		Id:               bm.ID,
		BeatmapsetId:     bm.SetID,
		Checksum:         bm.Md5,
		Version:          bm.Version,
		Mode:             ruleset,
		ModeInt:          int32(bm.Mode),
		Status:           apiStatus(bm.Status),
		Accuracy:         bm.Od,
		Ar:               bm.Ar,
		Cs:               bm.Cs,
		Drain:            bm.Hp,
		Bpm:              bm.Bpm,
		DifficultyRating: bm.Stars,
		TotalLength:      bm.LengthSec,
		Playcount:        bm.Plays,
		Passcount:        bm.Passes,
		LastUpdated:      bm.LastUpdate,
	}
}

func (s *Server) beatmapsetCompact(set sqlc.Beatmapset) api.BeatmapsetCompact {
	return api.BeatmapsetCompact{
		Id:          set.ID,
		Artist:      set.Artist,
		Title:       set.Title,
		Creator:     set.Creator,
		Status:      apiStatus(set.Status),
		HasVideo:    set.HasVideo,
		LastUpdated: set.LastUpdate,
		Covers:      covers(set.ID),
		PreviewUrl:  s.previewURL(set.ID),
	}
}

// beatmapsetsExtended adds beatmaps, favourites and rating to sets in three
// queries, whatever len(sets) is.
func (s *Server) beatmapsetsExtended(ctx context.Context, sets []sqlc.Beatmapset) ([]api.BeatmapsetExtended, error) {
	ids := make([]int32, len(sets))
	for i, set := range sets {
		ids[i] = set.ID
	}
	maps, err := s.q.ListBeatmapsBySetIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	favs, err := s.q.CountFavouritesBySetIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	ratings, err := s.q.ListBeatmapsetRatings(ctx, ids)
	if err != nil {
		return nil, err
	}
	mapsBySet := map[int32][]api.Beatmap{}
	for _, bm := range maps {
		mapsBySet[bm.SetID] = append(mapsBySet[bm.SetID], beatmapJSON(bm))
	}
	favBySet := make(map[int32]int32, len(favs))
	for _, f := range favs {
		favBySet[f.SetID] = f.Favourites
	}
	ratingBySet := make(map[int32]float64, len(ratings))
	for _, r := range ratings {
		ratingBySet[r.SetID] = r.AvgRating
	}
	out := make([]api.BeatmapsetExtended, len(sets))
	for i, set := range sets {
		c := s.beatmapsetCompact(set)
		out[i] = api.BeatmapsetExtended{
			Id: c.Id, Artist: c.Artist, Title: c.Title, Creator: c.Creator, Status: c.Status, HasVideo: c.HasVideo,
			LastUpdated: c.LastUpdated, Covers: c.Covers, PreviewUrl: c.PreviewUrl,
			FavouriteCount: favBySet[set.ID],
			Beatmaps:       mapsBySet[set.ID],
		}
		if out[i].Beatmaps == nil {
			out[i].Beatmaps = []api.Beatmap{}
		}
		if r, ok := ratingBySet[set.ID]; ok {
			out[i].Rating = &r
		}
	}
	return out, nil
}

// modsJSON converts a stable bitmask to osu!api mods; no mods is an empty list.
func modsJSON(mods int32) []api.Mod {
	out := []api.Mod{}
	if mods == 0 {
		return out
	}
	for _, a := range ppy.ModsToAcronyms(mods) {
		out = append(out, api.Mod{Acronym: a})
	}
	return out
}

// scoreFields are the columns shared by local scores and synced Bancho best scores.
type scoreFields struct {
	id                                   int64
	userID                               int32
	mode                                 int16
	score                                int64
	pp                                   float64
	accuracyPercent                      float64
	maxCombo                             int32
	mods                                 int32
	n300, n100, n50, nmiss, nkatu, ngeki int32
	grade                                string
	perfect, passed                      bool
	playedAt                             time.Time
}

func localFields(sc sqlc.Score) scoreFields {
	return scoreFields{
		id: sc.ID, userID: sc.UserID, mode: sc.Mode, score: sc.Score, pp: sc.Pp, accuracyPercent: sc.Accuracy,
		maxCombo: sc.MaxCombo, mods: sc.Mods, n300: sc.N300, n100: sc.N100, n50: sc.N50, nmiss: sc.Nmiss,
		nkatu: sc.Nkatu, ngeki: sc.Ngeki, grade: sc.Grade, perfect: sc.Perfect, passed: sc.Passed, playedAt: sc.PlayedAt,
	}
}

func banchoFields(sc sqlc.BanchoBestScore) scoreFields {
	return scoreFields{
		id: sc.BanchoScoreID, userID: sc.UserID, mode: sc.Mode, score: sc.Score, pp: sc.Pp, accuracyPercent: sc.Accuracy,
		maxCombo: sc.MaxCombo, mods: sc.Mods, n300: sc.N300, n100: sc.N100, n50: sc.N50, nmiss: sc.Nmiss,
		nkatu: sc.Nkatu, ngeki: sc.Ngeki, grade: sc.Grade, perfect: sc.Perfect, passed: true, playedAt: sc.PlayedAt,
	}
}

// scoreJSON renders f in osu!api's 2022-07-05 score format. Accuracy is
// stored as a percentage; the API wants a 0..1 fraction.
func scoreJSON(f scoreFields, beatmapID int32) api.Score {
	_, rulesetID := modeToRuleset(f.mode)
	stats := api.ScoreStatistics{Great: f.n300, Ok: f.n100, Meh: f.n50, Miss: f.nmiss}
	if rulesetID == 3 {
		stats.Perfect, stats.Good = &f.ngeki, &f.nkatu
	}
	out := api.Score{
		Id:               f.id,
		UserId:           f.userID,
		BeatmapId:        beatmapID,
		RulesetId:        rulesetID,
		Accuracy:         f.accuracyPercent / 100,
		MaxCombo:         f.maxCombo,
		Mods:             modsJSON(f.mods),
		Passed:           f.passed,
		IsPerfectCombo:   f.perfect,
		Rank:             f.grade,
		TotalScore:       f.score,
		LegacyTotalScore: f.score,
		EndedAt:          f.playedAt,
		HasReplay:        false,
		Statistics:       stats,
	}
	if f.pp > 0 {
		pp := f.pp
		out.Pp = &pp
	}
	return out
}

// localScoreJSON renders a bonsai score with its map, and its set when known.
// Passing scores keep their replay, so has_replay follows passed.
func (s *Server) localScoreJSON(sc sqlc.Score, bm sqlc.Beatmap, set *sqlc.Beatmapset, u *sqlc.User) api.Score {
	out := scoreJSON(localFields(sc), bm.ID)
	out.HasReplay = sc.Passed
	b := beatmapJSON(bm)
	out.Beatmap = &b
	if set != nil {
		bs := s.beatmapsetCompact(*set)
		out.Beatmapset = &bs
	}
	if u != nil {
		uc := s.userCompact(*u)
		out.User = &uc
	}
	return out
}

// statistics reads a user's stats and ranks in mode. Missing rows read as
// zero. Impersonation users show their Bancho rank and no country rank.
func (s *Server) statistics(ctx context.Context, u sqlc.User, mode int16) (api.UserStatistics, error) {
	st, err := s.q.GetUserStats(ctx, sqlc.GetUserStatsParams{UserID: u.ID, Mode: mode})
	if err != nil && !isNotFound(err) {
		return api.UserStatistics{}, err
	}
	out := statsJSON(st)
	if u.BanchoUserID != nil {
		out.GlobalRank = positive(st.BanchoRank)
		return out, nil
	}
	global, err := s.q.GetGlobalRank(ctx, sqlc.GetGlobalRankParams{UserID: u.ID, Mode: mode})
	if err != nil && !isNotFound(err) {
		return api.UserStatistics{}, err
	}
	country, err := s.q.GetCountryRank(ctx, sqlc.GetCountryRankParams{UserID: u.ID, Mode: mode})
	if err != nil && !isNotFound(err) {
		return api.UserStatistics{}, err
	}
	out.GlobalRank, out.CountryRank = positive(global), positive(country)
	return out, nil
}

func statsJSON(st sqlc.UserStat) api.UserStatistics {
	return api.UserStatistics{
		Pp:                     float64(st.Pp),
		HitAccuracy:            st.Accuracy,
		PlayCount:              st.Plays,
		PlayTime:               st.Playtime,
		RankedScore:            st.RankedScore,
		TotalScore:             st.TotalScore,
		TotalHits:              st.TotalHits,
		MaximumCombo:           st.MaxCombo,
		ReplaysWatchedByOthers: st.ReplayViews,
		GradeCounts: api.GradeCounts{
			Ssh: st.XhCount, Ss: st.XCount, Sh: st.ShCount, S: st.SCount, A: st.ACount,
		},
	}
}

func positive(n int32) *int32 {
	if n <= 0 {
		return nil
	}
	return &n
}

func (s *Server) userExtended(ctx context.Context, u sqlc.User, mode int16) (api.UserExtended, error) {
	stats, err := s.statistics(ctx, u, mode)
	if err != nil {
		return api.UserExtended{}, err
	}
	online, err := s.isOnline(ctx, u.ID)
	if err != nil {
		return api.UserExtended{}, err
	}
	c := s.userCompact(u)
	out := api.UserExtended{
		Id: c.Id, Username: c.Username, CountryCode: c.CountryCode, AvatarUrl: c.AvatarUrl,
		IsRestricted: c.IsRestricted, IsSupporter: c.IsSupporter, Privileges: c.Privileges,
		IsOnline:   online,
		JoinDate:   u.CreatedAt,
		Country:    api.Country{Code: u.Country, Name: countryName(u.Country)},
		Statistics: stats,
	}
	if u.BanchoUserID != nil {
		info := api.ImpersonationInfo{BanchoUserId: *u.BanchoUserID, BanchoRank: stats.GlobalRank}
		if isVanilla(mode) {
			synced, err := s.q.GetBanchoUserStats(ctx, sqlc.GetBanchoUserStatsParams{UserID: u.ID, Mode: mode})
			switch {
			case err == nil:
				info.SyncedAt = &synced.SyncedAt
			case !isNotFound(err):
				return api.UserExtended{}, err
			}
		}
		out.BonsaiImpersonation = &info
	}
	return out, nil
}

func (s *Server) isOnline(ctx context.Context, userID int32) (bool, error) {
	sess, err := s.q.GetLatestSessionByUser(ctx, userID)
	if isNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return s.now().Sub(sess.LastSeenAt) <= onlineWindow, nil
}

// weight is a best score's contribution to total pp at 0-based position i.
func weight(pp float64, i int) *api.ScoreWeight {
	f := math.Pow(0.95, float64(i))
	return &api.ScoreWeight{Percentage: 100 * f, Pp: pp * f}
}

// likePattern matches q anywhere, with ILIKE wildcards in q escaped.
func likePattern(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(q) + "%"
}
