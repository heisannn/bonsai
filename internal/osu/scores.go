package osu

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/labstack/echo/v5"

	osuapi "github.com/heisannn/bonsai/internal/api/osu"
	"github.com/heisannn/bonsai/internal/auth"
	"github.com/heisannn/bonsai/internal/db/sqlc"
	"github.com/heisannn/bonsai/internal/impersonate"
	"github.com/heisannn/bonsai/internal/osu/rijndael"
	ppcalc "github.com/heisannn/bonsai/internal/pp"
	"github.com/heisannn/bonsai/internal/pp/beatmap"
	ppmods "github.com/heisannn/bonsai/internal/pp/mods"
	"github.com/heisannn/bonsai/internal/ppy"
	"github.com/heisannn/bonsai/internal/ranking"
	"github.com/heisannn/bonsai/internal/scoring"
)

// Score status values (see the scores table).
const (
	scoreFailed    int16 = 0
	scoreSubmitted int16 = 1
	scoreBest      int16 = 2
)

// minReplaySize is the smallest replay a real client sends for a pass;
// anything shorter is treated as forged.
const minReplaySize = 24

func (s *Server) replayDir() string { return filepath.Join(s.cfg.DataDir, "replays") }

// GetReplay handles GET /web/osu-getreplay.php.
func (s *Server) GetReplay(c *echo.Context, params osuapi.GetReplayParams) error {
	viewer, ok, err := s.authOr401(c, params.U, params.H)
	if !ok {
		return err
	}
	ctx := c.Request().Context()
	sc, err := s.q.GetScore(ctx, params.C)
	if isNotFound(err) {
		return s.getOfficialReplay(c, int16(params.M), params.C)
	}
	if err != nil {
		return err
	}
	if sc.UserID != viewer.ID {
		owner, err := s.q.GetUserByID(ctx, sc.UserID)
		if isNotFound(err) {
			return c.NoContent(http.StatusNotFound)
		}
		if err != nil {
			return err
		}
		if !auth.Privileges(owner.Privileges).Has(auth.PrivUnrestricted) {
			return c.NoContent(http.StatusNotFound)
		}
	}
	root, err := os.OpenRoot(s.replayDir())
	if err != nil {
		return c.NoContent(http.StatusNotFound)
	}
	defer root.Close()
	data, err := root.ReadFile(strconv.FormatInt(sc.ID, 10) + ".osr")
	if err != nil {
		return c.NoContent(http.StatusNotFound)
	}
	if sc.UserID != viewer.ID {
		if err := s.q.IncrementReplayViews(ctx, sqlc.IncrementReplayViewsParams{UserID: sc.UserID, Mode: sc.Mode}); err != nil {
			return err
		}
	}
	return c.Blob(http.StatusOK, "application/octet-stream", data)
}

var validGrades = map[string]bool{
	"XH": true, "X": true, "SH": true, "S": true, "A": true, "B": true, "C": true, "D": true, "F": true, "N": true,
}

// submission is the decrypted, colon-separated score data.
type submission struct {
	mapMD5                               string
	username                             string
	checksum                             string
	n300, n100, n50, ngeki, nkatu, nmiss int32
	score                                int64
	maxCombo                             int32
	perfect                              bool
	grade                                string
	mods                                 int32
	passed                               bool
	modeVN                               int
	mode                                 int16
	clientFlags                          int32
}

var errBadScoreData = errors.New("osu: malformed score data")

func parseSubmission(data string) (submission, error) {
	f := strings.Split(data, ":")
	if len(f) < 18 {
		return submission{}, errBadScoreData
	}
	var sub submission
	var errs []error
	i32 := func(s string) int32 {
		v, err := strconv.ParseInt(s, 10, 32)
		errs = append(errs, err)
		return int32(v)
	}
	sub.mapMD5 = f[0]
	sub.username = strings.TrimRight(f[1], " ")
	sub.checksum = f[2]
	sub.n300, sub.n100, sub.n50 = i32(f[3]), i32(f[4]), i32(f[5])
	sub.ngeki, sub.nkatu, sub.nmiss = i32(f[6]), i32(f[7]), i32(f[8])
	score, err := strconv.ParseInt(f[9], 10, 64)
	errs = append(errs, err)
	sub.score = score
	sub.maxCombo = i32(f[10])
	sub.perfect = f[11] == "True"
	sub.grade = strings.ToUpper(f[12])
	sub.mods = i32(f[13])
	sub.passed = f[14] == "True"
	sub.modeVN = int(i32(f[15]))
	if err := errors.Join(errs...); err != nil {
		return submission{}, fmt.Errorf("%w: %v", errBadScoreData, err)
	}
	if sub.username == "" || !validGrades[sub.grade] || sub.modeVN < 0 || sub.modeVN > 3 {
		return submission{}, errBadScoreData
	}
	// Autopilot wins over relax here, and mania keeps relax (mode 7).
	sub.mode = int16(sub.modeVN)
	switch {
	case sub.mods&modAutopilot != 0:
		sub.mode += 8
	case sub.mods&modRelax != 0:
		sub.mode += 4
	}
	// Trailing spaces on the version encode client flags; bit 4 is noise.
	version := f[17]
	sub.clientFlags = int32(len(version)-len(strings.TrimRight(version, " "))) &^ 4
	return sub, nil
}

func (sub submission) accuracy() float64 {
	n300, n100, n50 := float64(sub.n300), float64(sub.n100), float64(sub.n50)
	ngeki, nkatu, nmiss := float64(sub.ngeki), float64(sub.nkatu), float64(sub.nmiss)
	var acc, total float64
	switch sub.modeVN {
	case 0:
		total = n300 + n100 + n50 + nmiss
		acc = 100 * (300*n300 + 100*n100 + 50*n50) / (300 * total)
	case 1:
		total = n300 + n100 + nmiss
		acc = 100 * (0.5*n100 + n300) / total
	case 2:
		total = n300 + n100 + n50 + nkatu + nmiss
		acc = 100 * (n300 + n100 + n50) / total
	case 3:
		total = n300 + n100 + n50 + ngeki + nkatu + nmiss
		acc = 100 * (300*(n300+ngeki) + 200*nkatu + 100*n100 + 50*n50) / (300 * total)
	}
	if total == 0 {
		return 0
	}
	return acc
}

func (sub submission) totalHits() int32 {
	hits := sub.n300 + sub.n100 + sub.n50
	if sub.modeVN == 1 || sub.modeVN == 3 {
		hits += sub.ngeki + sub.nkatu
	}
	return hits
}

// betterThan reports whether a new play beats the previous best, ranking by
// pp in pp-ordered modes (relax/autopilot) and by score otherwise.
func betterThan(orderByPp bool, pp float64, score int64, prev sqlc.Score) bool {
	if orderByPp && pp != prev.Pp {
		return pp > prev.Pp
	}
	return score > prev.Score
}

func decryptField(key, iv []byte, b64 string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, err
	}
	return rijndael.DecryptCBC(key, iv, raw)
}

// SubmitScore handles POST /web/osu-submit-modular-selector.php.
func (s *Server) SubmitScore(c *echo.Context, _ osuapi.SubmitScoreParams) error {
	r := c.Request()
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		return c.NoContent(http.StatusOK)
	}
	form := r.MultipartForm
	// "score" is sent twice: the encrypted data (a value), then the replay (a file).
	if len(form.Value["score"]) != 1 || len(form.File["score"]) != 1 {
		return c.NoContent(http.StatusOK)
	}
	get := func(k string) string {
		if v := form.Value[k]; len(v) > 0 {
			return v[0]
		}
		return ""
	}

	key := []byte("osu!-scoreburgr---------" + get("osuver"))
	iv, err := base64.StdEncoding.DecodeString(get("iv"))
	if err != nil {
		return c.String(http.StatusBadRequest, "invalid iv")
	}
	plain, err := decryptField(key, iv, form.Value["score"][0])
	if err != nil {
		return c.String(http.StatusBadRequest, "invalid score data")
	}
	if _, err := decryptField(key, iv, get("s")); err != nil {
		return c.String(http.StatusBadRequest, "invalid client hash")
	}

	ctx := r.Context()
	mapMD5, _, _ := strings.Cut(string(plain), ":")
	bm, err := s.beatmapByMD5(ctx, mapMD5)
	if isNotFound(err) {
		return text(c, "error: beatmap")
	}
	if err != nil {
		return err
	}

	fields := strings.Split(string(plain), ":")
	var username string
	if len(fields) > 1 {
		username = strings.TrimRight(fields[1], " ")
	}
	user, _, err := s.authenticatePlayer(ctx, username, get("pass"))
	if errors.Is(err, errUnauthorized) {
		return c.NoContent(http.StatusOK)
	}
	if err != nil {
		return err
	}

	sub, err := parseSubmission(string(plain))
	if err != nil {
		return c.String(http.StatusBadRequest, err.Error())
	}
	// The client resubmits a score when it misses the response; the online
	// checksum identifies the play.
	if sub.checksum != "" {
		dup, err := s.q.ScoreExistsByChecksum(ctx, sub.checksum)
		if err != nil {
			return err
		}
		if dup {
			return text(c, "error: no")
		}
	}
	if bmk := get("bmk"); bmk != bm.Md5 {
		s.logger.Warn("score bmk does not match beatmap", "user_id", user.ID, "bmk", bmk, "md5", bm.Md5)
	}
	acc := sub.accuracy()
	var pp float64
	var calculated bool
	if sub.passed && hasLeaderboard(bm.Status) {
		pp, calculated = s.performance(ctx, bm, sub)
	}

	statsBefore, err := s.q.GetUserStats(ctx, sqlc.GetUserStatsParams{UserID: user.ID, Mode: sub.mode})
	if isNotFound(err) {
		if err := s.q.CreateUserStats(ctx, sqlc.CreateUserStatsParams{UserID: user.ID, Modes: allModes}); err != nil {
			return err
		}
		statsBefore = sqlc.UserStat{UserID: user.ID, Mode: sub.mode}
	} else if err != nil {
		return err
	}
	globalRankBefore, err := s.globalRank(c, user, statsBefore)
	if err != nil {
		return err
	}

	orderByPp := sub.mode >= 4
	prev, err := s.q.GetBestScore(ctx, sqlc.GetBestScoreParams{UserID: user.ID, MapMd5: bm.Md5, Mode: sub.mode})
	hasPrev := err == nil
	if err != nil && !isNotFound(err) {
		return err
	}
	var prevRank int32
	if hasPrev {
		if prevRank, err = s.q.GetScoreRank(ctx, sqlc.GetScoreRankParams{
			MapMd5: bm.Md5, Mode: sub.mode, OrderByPp: orderByPp, Pp: prev.Pp, Score: prev.Score,
		}); err != nil {
			return err
		}
	}

	status := scoreFailed
	if sub.passed {
		status = scoreSubmitted
		if !hasPrev || betterThan(orderByPp, pp, sub.score, prev) {
			status = scoreBest
		}
	}
	if status == scoreBest && hasPrev {
		if err := s.q.DemoteBestScores(ctx, sqlc.DemoteBestScoresParams{UserID: user.ID, MapMd5: bm.Md5, Mode: sub.mode}); err != nil {
			return err
		}
	}
	sc, err := s.q.CreateScore(ctx, sqlc.CreateScoreParams{
		MapMd5: bm.Md5, UserID: user.ID, Mode: sub.mode, Score: sub.score, Pp: pp, PpCalculated: calculated, Accuracy: acc,
		MaxCombo: sub.maxCombo, Mods: sub.mods, N300: sub.n300, N100: sub.n100, N50: sub.n50,
		Nmiss: sub.nmiss, Nkatu: sub.nkatu, Ngeki: sub.ngeki, Grade: sub.grade, Perfect: sub.perfect,
		Passed: sub.passed, Status: status, ClientFlags: sub.clientFlags, OnlineChecksum: sub.checksum,
	})
	if err != nil {
		return err
	}

	if sub.passed {
		if err := s.saveReplay(c, user, sc.ID, form.File["score"][0]); err != nil {
			return err
		}
	}

	// The client reports play time in st for passes and ft for fails.
	elapsedField := "ft"
	if sub.passed {
		elapsedField = "st"
	}
	elapsedMs, _ := strconv.Atoi(get(elapsedField))
	statsAfter, err := s.updateStats(c, user, statsBefore, sub, sc, bm, prev, hasPrev, elapsedMs)
	if err != nil {
		return err
	}
	if err := s.q.IncrementBeatmapPlays(ctx, sqlc.IncrementBeatmapPlaysParams{Passed: sub.passed, Md5: bm.Md5}); err != nil {
		return err
	}
	if !sub.passed {
		return text(c, "error: no")
	}
	globalRankAfter, err := s.globalRank(c, user, statsAfter)
	if err != nil {
		return err
	}
	newRank, err := s.q.GetScoreRank(ctx, sqlc.GetScoreRankParams{
		MapMd5: bm.Md5, Mode: sub.mode, OrderByPp: orderByPp, Pp: sc.Pp, Score: sc.Score,
	})
	if err != nil {
		return err
	}

	bm.Plays++
	if sub.passed {
		bm.Passes++
	}
	var before chartValues
	if hasPrev {
		before = chartValues{rank: int64(prevRank), rankedScore: prev.Score, totalScore: prev.Score,
			maxCombo: prev.MaxCombo, acc: prev.Accuracy, pp: int64(math.Round(prev.Pp))}
	}
	after := chartValues{rank: int64(newRank), rankedScore: sc.Score, totalScore: sc.Score,
		maxCombo: sc.MaxCombo, acc: sc.Accuracy, pp: int64(math.Round(sc.Pp))}

	info := []string{
		fmt.Sprintf("beatmapId:%d", bm.ID),
		fmt.Sprintf("beatmapSetId:%d", bm.SetID),
		fmt.Sprintf("beatmapPlaycount:%d", bm.Plays),
		fmt.Sprintf("beatmapPasscount:%d", bm.Passes),
		"approvedDate:" + bm.LastUpdate.UTC().Format(timeFormat),
	}
	beatmapChart := append([]string{
		"chartId:beatmap",
		fmt.Sprintf("chartUrl:https://osu.%s/s/%d", s.cfg.Domain, bm.SetID),
		"chartName:Beatmap Ranking",
	}, chartEntries(before, after)...)
	beatmapChart = append(beatmapChart, fmt.Sprintf("onlineScoreId:%d", sc.ID))

	overallChart := append([]string{
		"chartId:overall",
		fmt.Sprintf("chartUrl:https://%s/u/%d", s.cfg.Domain, user.ID),
		"chartName:Overall Ranking",
	}, chartEntries(
		statsChartValues(statsBefore, globalRankBefore),
		statsChartValues(statsAfter, globalRankAfter),
	)...)
	overallChart = append(overallChart, "achievements-new:")

	return text(c, strings.Join([]string{
		strings.Join(info, "|"),
		strings.Join(beatmapChart, "|"),
		strings.Join(overallChart, "|"),
	}, "\n"))
}

// ppScore is what pp is calculated from, whether the score is being
// submitted or recalculated from the scores table.
type ppScore struct {
	modeVN                                         int
	mods                                           int32
	maxCombo, n300, n100, n50, ngeki, nkatu, nmiss int32
	score                                          int64
}

func (sub submission) ppScore() ppScore {
	return ppScore{modeVN: sub.modeVN, mods: sub.mods, maxCombo: sub.maxCombo, n300: sub.n300, n100: sub.n100,
		n50: sub.n50, ngeki: sub.ngeki, nkatu: sub.nkatu, nmiss: sub.nmiss, score: sub.score}
}

func storedPPScore(sc sqlc.Score) ppScore {
	return ppScore{modeVN: int(sc.Mode % 4), mods: sc.Mods, maxCombo: sc.MaxCombo, n300: sc.N300, n100: sc.N100,
		n50: sc.N50, ngeki: sc.Ngeki, nkatu: sc.Nkatu, nmiss: sc.Nmiss, score: sc.Score}
}

// judgements returns every judgement the score records, and those that each
// stand for one object (osu!) or one combo-counting judgement (other modes).
func (p ppScore) judgements() (total, perObject int64) {
	n300, n100, n50 := int64(p.n300), int64(p.n100), int64(p.n50)
	ngeki, nkatu, nmiss := int64(p.ngeki), int64(p.nkatu), int64(p.nmiss)
	switch p.modeVN {
	case 0:
		total = n300 + n100 + n50 + nmiss
		return total, total
	case 1:
		total = n300 + n100 + nmiss
		return total, total
	case 2:
		return n300 + n100 + n50 + nkatu + nmiss, n300 + n100 + nmiss
	default:
		total = ngeki + n300 + nkatu + n100 + n50 + nmiss
		return total, total
	}
}

// errNoBeatmap wraps a failure to load the .osu file, as opposed to a score
// the file shows to be invalid.
var errNoBeatmap = errors.New("pp: .osu file unavailable")

// scorePP returns a passing score's pp on a leaderboard beatmap. load is
// called only when the score can earn pp. A score that is invalid for the
// beatmap is worth 0 and returned with an error describing why.
func scorePP(p ppScore, load func() (*beatmap.Beatmap, error)) (float64, error) {
	if !scoring.RankedMods(p.mods) {
		return 0, nil
	}
	if min(p.n300, p.n100, p.n50, p.ngeki, p.nkatu, p.nmiss, p.maxCombo) < 0 {
		return 0, errors.New("pp: negative score counts")
	}
	total, perObject := p.judgements()
	if total == 0 {
		return 0, errors.New("pp: pass without judgements")
	}
	bm, err := load()
	if err != nil {
		return 0, fmt.Errorf("%w: %w", errNoBeatmap, err)
	}
	res, err := ppcalc.CalculatePerformanceFromBeatmap(bm, ppcalc.ScoreParams{
		Mode: p.modeVN,
		// Stable scores always carry lazer's Classic mod.
		Mods:     ppmods.Mods(uint32(p.mods)) | ppmods.Classic,
		MaxCombo: int(p.maxCombo),
		N300:     int(p.n300), N100: int(p.n100), N50: int(p.n50),
		NGeki: int(p.ngeki), NKatu: int(p.nkatu), NMiss: int(p.nmiss),
		LegacyTotalScore: p.score,
	})
	if err != nil {
		return 0, fmt.Errorf("pp: calculation failed: %w", err)
	}
	d := res.Difficulty
	limit := int64(d.MaxCombo)
	if d.Osu != nil {
		limit = int64(d.Osu.HitCircleCount + d.Osu.SliderCount + d.Osu.SpinnerCount)
	}
	if perObject > limit || int(p.maxCombo) > d.MaxCombo {
		return 0, fmt.Errorf("pp: score exceeds beatmap: %d judgements (limit %d), combo %d (max %d)",
			perObject, limit, p.maxCombo, d.MaxCombo)
	}
	if res.Total < 0 || math.IsNaN(res.Total) || math.IsInf(res.Total, 0) {
		return 0, fmt.Errorf("pp: invalid result %v", res.Total)
	}
	return res.Total, nil
}

// loadBeatmap fetches and parses bm's .osu file.
func (s *Server) loadBeatmap(ctx context.Context, bm sqlc.Beatmap) (*beatmap.Beatmap, error) {
	raw, err := s.osuFile(ctx, bm)
	if err != nil {
		return nil, err
	}
	return ppcalc.ParseBeatmap(raw)
}

func (s *Server) performance(ctx context.Context, bm sqlc.Beatmap, sub submission) (float64, bool) {
	pp, err := scorePP(sub.ppScore(), func() (*beatmap.Beatmap, error) { return s.loadBeatmap(ctx, bm) })
	if err != nil {
		s.logger.Warn("pp: score not calculated", "beatmap_id", bm.ID, "md5", bm.Md5, "mode", sub.modeVN, "err", err)
	}
	return pp, err == nil && scoring.RankedMods(sub.mods)
}

func (s *Server) globalRank(c *echo.Context, user sqlc.User, st sqlc.UserStat) (int32, error) {
	rank, _, err := ranking.GlobalRank(c.Request().Context(), s.q, s.official, s.logger, ranking.PlayerFromUser(user), st)
	return rank, err
}

// saveReplay stores a passing score's replay, or restricts the player when
// the replay is too short to be real.
func (s *Server) saveReplay(c *echo.Context, user sqlc.User, scoreID int64, fh *multipart.FileHeader) error {
	f, err := fh.Open()
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	if len(data) < minReplaySize {
		s.logger.Warn("restricting player for short replay", "user_id", user.ID, "score_id", scoreID, "bytes", len(data))
		priv := auth.Privileges(user.Privileges) &^ auth.PrivUnrestricted
		return s.q.UpdateUserPrivileges(c.Request().Context(), sqlc.UpdateUserPrivilegesParams{ID: user.ID, Privileges: int32(priv)})
	}
	if err := os.MkdirAll(s.replayDir(), 0o755); err != nil {
		return err
	}
	root, err := os.OpenRoot(s.replayDir())
	if err != nil {
		return err
	}
	defer root.Close()
	return root.WriteFile(strconv.FormatInt(scoreID, 10)+".osr", data, 0o644)
}

// updateStats folds a new score into the player's stats and returns them.
func (s *Server) updateStats(c *echo.Context, user sqlc.User, st sqlc.UserStat, sub submission, sc sqlc.Score, bm sqlc.Beatmap,
	prev sqlc.Score, hasPrev bool, elapsedMs int) (sqlc.UserStat, error) {
	ctx := c.Request().Context()
	if elapsedMs > 0 {
		st.Playtime += int32(elapsedMs / 1000)
	}
	st.Plays++
	st.TotalScore += sub.score
	st.TotalHits += sub.totalHits()
	st.MaxCombo = max(st.MaxCombo, sub.maxCombo)

	if sc.Status == scoreBest && hasLeaderboard(bm.Status) {
		if awardsRankedScore(bm.Status) {
			st.RankedScore += sc.Score
			if hasPrev {
				st.RankedScore -= prev.Score
			}
		}
		adjustGradeCount(&st, sc.Grade, 1)
		if hasPrev {
			adjustGradeCount(&st, prev.Grade, -1)
		}
	}
	if sc.Passed && awardsRankedScore(bm.Status) {
		if err := s.rankedStats(ctx, user, &st); err != nil {
			return st, err
		}
	}

	err := s.q.UpdateUserStats(ctx, sqlc.UpdateUserStatsParams{
		UserID: st.UserID, Mode: st.Mode, TotalScore: st.TotalScore, RankedScore: st.RankedScore,
		Pp: st.Pp, Plays: st.Plays, Playtime: st.Playtime, Accuracy: st.Accuracy, MaxCombo: st.MaxCombo,
		TotalHits: st.TotalHits, XhCount: st.XhCount, XCount: st.XCount, ShCount: st.ShCount,
		SCount: st.SCount, ACount: st.ACount, BanchoRank: st.BanchoRank,
	})
	return st, err
}

// rankedStats recomputes the pp, accuracy and Bancho rank st derives from
// the player's best scores.
func (s *Server) rankedStats(ctx context.Context, user sqlc.User, st *sqlc.UserStat) error {
	if impersonated(user, st.Mode) {
		merged, err := s.mergeBanchoStats(ctx, st)
		if merged || err != nil {
			return err
		}
	}
	scores, err := s.q.ListUserPPScores(ctx, sqlc.ListUserPPScoresParams{UserID: st.UserID, Mode: st.Mode, MaxRows: 1000})
	if err != nil {
		return err
	}
	st.Accuracy, st.Pp = weightedAccPP(scores)
	return nil
}

func impersonated(user sqlc.User, mode int16) bool {
	_, vanilla := ppy.ModeName(mode)
	return user.BanchoUserID != nil && vanilla
}

func (s *Server) mergeBanchoStats(ctx context.Context, st *sqlc.UserStat) (bool, error) {
	base, err := s.q.GetBanchoUserStats(ctx, sqlc.GetBanchoUserStatsParams{UserID: st.UserID, Mode: st.Mode})
	if isNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	combined, err := impersonate.Recalculate(ctx, s.q, s.official, s.logger, st.UserID, st.Mode, base)
	if err != nil {
		return false, err
	}
	st.Pp = int32(math.Round(combined.PP))
	st.Accuracy = combined.AccuracyPercent
	st.BanchoRank = combined.Rank
	return true, nil
}

func adjustGradeCount(st *sqlc.UserStat, grade string, delta int32) {
	switch grade {
	case "XH":
		st.XhCount += delta
	case "X":
		st.XCount += delta
	case "SH":
		st.ShCount += delta
	case "S":
		st.SCount += delta
	case "A":
		st.ACount += delta
	}
}

// All preserved scores count towards bonus pp. Only the highest pp on
// each beatmap contributes to weighted accuracy and performance.
func weightedAccPP(scores []sqlc.Score) (float64, int32) {
	if len(scores) == 0 {
		return 0, 0
	}
	seen := make(map[string]bool, len(scores))
	var acc, pp float64
	for _, sc := range scores {
		if seen[sc.MapMd5] {
			continue
		}
		w := math.Pow(0.95, float64(len(seen)))
		seen[sc.MapMd5] = true
		acc += sc.Accuracy * w
		pp += sc.Pp * w
	}
	n := float64(len(seen))
	acc *= 1 / (20 * (1 - math.Pow(0.95, n)))
	pp += impersonate.BonusPP(int64(len(scores)))
	return acc, int32(math.Round(pp))
}

type chartValues struct {
	rank, rankedScore, totalScore, pp int64
	maxCombo                          int32
	acc                               float64
}

func statsChartValues(st sqlc.UserStat, rank int32) chartValues {
	return chartValues{rank: int64(rank), rankedScore: st.RankedScore, totalScore: st.TotalScore,
		maxCombo: st.MaxCombo, acc: st.Accuracy, pp: int64(st.Pp)}
}

// chartEntries renders Before/After pairs; zero values render empty.
func chartEntries(before, after chartValues) []string {
	num := func(v int64) string {
		if v == 0 {
			return ""
		}
		return strconv.FormatInt(v, 10)
	}
	acc := func(v float64) string {
		if v == 0 {
			return ""
		}
		return pyFloat(round2(v))
	}
	return []string{
		"rankBefore:" + num(before.rank), "rankAfter:" + num(after.rank),
		"rankedScoreBefore:" + num(before.rankedScore), "rankedScoreAfter:" + num(after.rankedScore),
		"totalScoreBefore:" + num(before.totalScore), "totalScoreAfter:" + num(after.totalScore),
		"maxComboBefore:" + num(int64(before.maxCombo)), "maxComboAfter:" + num(int64(after.maxCombo)),
		"accuracyBefore:" + acc(before.acc), "accuracyAfter:" + acc(after.acc),
		"ppBefore:" + num(before.pp), "ppAfter:" + num(after.pp),
	}
}
