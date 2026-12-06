// Package impersonate implements impersonation mode: logging in as
// "bancho_<name>" plays as <name> from osu.ppy.sh. Their Bancho profile and
// top 100 are synced read-only, and local bonsai plays that reach the top
// 100 are merged in to recompute pp, accuracy and the Bancho global rank.
package impersonate

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/heisannn/bonsai/internal/db/sqlc"
	"github.com/heisannn/bonsai/internal/officialosu"
)

// Prefix marks an impersonation login; it is matched case-insensitively.
const Prefix = "bancho_"

// bestScoreLimit is how many best scores count toward pp, as on Bancho.
const bestScoreLimit = 100

// ParseUsername returns the Bancho username an impersonation login targets.
func ParseUsername(raw string) (target string, ok bool) {
	name := strings.TrimSpace(raw)
	if len(name) < len(Prefix) || !strings.EqualFold(name[:len(Prefix)], Prefix) {
		return "", false
	}
	target = strings.TrimSpace(name[len(Prefix):])
	return target, target != ""
}

// BestScore is one entry of a top-100 list, from Bancho or from bonsai.
type BestScore struct {
	MapMD5          string
	BeatmapID       int32
	PP              float64
	AccuracyPercent float64
	Score           int64
	IsLocal         bool
}

func (s BestScore) mapKey() string {
	if s.MapMD5 != "" {
		return s.MapMD5
	}
	return "#" + strconv.Itoa(int(s.BeatmapID))
}

func better(a, b BestScore) int {
	if c := cmp.Compare(b.PP, a.PP); c != 0 {
		return c
	}
	return cmp.Compare(b.Score, a.Score)
}

const (
	bonusPPMax       = 416.6667
	bonusPPDecay     = 0.995
	bonusPPMaxScores = 1000
)

// BonusPP computes osu!'s bonus pp for n distinct ranked beatmap scores:
// 416.6667 * (1 - 0.995^min(1000, n)).
func BonusPP(n int64) float64 {
	if n <= 0 {
		return 0
	}
	return bonusPPMax * (1 - math.Pow(bonusPPDecay, float64(min(n, bonusPPMaxScores))))
}

// WeightedPP is Σ pp·0.95^i over scores sorted by pp descending.
func WeightedPP(scores []BestScore) float64 {
	var pp float64
	for i, s := range scores {
		pp += s.PP * math.Pow(0.95, float64(i))
	}
	return pp
}

// WeightedAccuracy is Σ acc·0.95^i / Σ 0.95^i over scores sorted by pp descending.
func WeightedAccuracy(scores []BestScore) float64 {
	if len(scores) == 0 {
		return 0
	}
	var acc float64
	for i, s := range scores {
		acc += s.AccuracyPercent * math.Pow(0.95, float64(i))
	}
	return acc / (20 * (1 - math.Pow(0.95, float64(len(scores)))))
}

// MergeBestScores combines Bancho and local best scores into one top 100:
// one score per beatmap (the higher pp), sorted by pp descending. Local
// scores without pp are ignored. localEnteredTop100 reports whether any
// local score made the cut.
func MergeBestScores(banchoScores, localScores []BestScore) (merged []BestScore, localEnteredTop100 bool) {
	byMap := map[string]BestScore{}
	add := func(s BestScore) {
		if prev, ok := byMap[s.mapKey()]; !ok || better(s, prev) < 0 {
			byMap[s.mapKey()] = s
		}
	}
	for _, s := range banchoScores {
		add(s)
	}
	for _, s := range localScores {
		if s.PP > 0 {
			add(s)
		}
	}
	for _, s := range byMap {
		merged = append(merged, s)
	}
	slices.SortFunc(merged, better)
	merged = merged[:min(len(merged), bestScoreLimit)]
	return merged, slices.ContainsFunc(merged, func(s BestScore) bool { return s.IsLocal })
}

// Stats are a player's pp, accuracy and Bancho global rank in one mode.
type Stats struct {
	PP              float64
	AccuracyPercent float64
	Rank            int32
}

// Recalculate merges the player's synced Bancho best scores with their local
// bonsai best scores in mode. While no local score is in the top 100 and
// Bancho reported a non-zero pp, it returns the synced Bancho stats unchanged.
// When Bancho reported 0 pp (for example, an inactive player) but best scores
// exist, it computes pp and estimates the Bancho rank from those scores. A
// failed rank lookup keeps the synced rank.
func Recalculate(ctx context.Context, q sqlc.Querier, api *officialosu.Client, logger *slog.Logger,
	userID int32, mode int16, base sqlc.BanchoUserStat) (Stats, error) {
	unchanged := Stats{PP: base.BasePp, AccuracyPercent: base.BaseAccuracy, Rank: base.BaseRank}
	rows, err := q.ListBanchoBestScores(ctx, sqlc.ListBanchoBestScoresParams{UserID: userID, Mode: mode})
	if err != nil {
		return Stats{}, fmt.Errorf("list bancho best scores: %w", err)
	}
	local, err := q.ListUserBestScores(ctx, sqlc.ListUserBestScoresParams{UserID: userID, Mode: mode, MaxRows: bestScoreLimit})
	if err != nil {
		return Stats{}, fmt.Errorf("list local best scores: %w", err)
	}
	merged, localEntered := MergeBestScores(banchoBestScores(rows), localBestScores(local))
	weighted := WeightedPP(merged)
	bonusPP := base.BonusPp
	if base.BasePp <= 0 && bonusPP <= 0 && weighted > 0 {
		rankedScores := max(int64(len(merged)),
			int64(base.BaseXhCount)+int64(base.BaseXCount)+int64(base.BaseShCount)+int64(base.BaseSCount)+int64(base.BaseACount))
		bonusPP = BonusPP(rankedScores)
	}
	pp := weighted + bonusPP
	if !localEntered && (base.BasePp > 0 || weighted <= 0) {
		return unchanged, nil
	}
	acc := WeightedAccuracy(merged)
	if !localEntered && base.BaseAccuracy > 0 {
		acc = base.BaseAccuracy
	}
	stats := Stats{PP: pp, AccuracyPercent: acc, Rank: base.BaseRank}
	modeName, ok := officialosu.ModeName(mode)
	if !ok {
		return stats, nil
	}
	rank, err := api.RankForPP(ctx, modeName, pp, base.BasePp, base.BaseRank)
	if err != nil {
		logger.Warn("bancho rank lookup failed; keeping synced rank", "user_id", userID, "mode", mode, "pp", pp, "err", err)
		return stats, nil
	}
	stats.Rank = rank
	return stats, nil
}

func banchoBestScores(rows []sqlc.BanchoBestScore) []BestScore {
	out := make([]BestScore, len(rows))
	for i, r := range rows {
		out[i] = BestScore{MapMD5: r.MapMd5, BeatmapID: r.BeatmapID, PP: r.Pp, AccuracyPercent: r.Accuracy, Score: r.Score}
	}
	return out
}

func localBestScores(rows []sqlc.Score) []BestScore {
	out := make([]BestScore, len(rows))
	for i, r := range rows {
		out[i] = BestScore{MapMD5: r.MapMd5, PP: r.Pp, AccuracyPercent: r.Accuracy, Score: r.Score, IsLocal: true}
	}
	return out
}

func HasSynced(ctx context.Context, q sqlc.Querier, userID int32, mode int16) (bool, error) {
	_, err := q.GetBanchoUserStats(ctx, sqlc.GetBanchoUserStatsParams{UserID: userID, Mode: mode})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// SyncMode copies the Bancho player's profile and top 100 in a vanilla mode
// into bonsai, merges in local best scores and writes the result to
// user_stats. preloaded, when non-nil, is the player already fetched in
// mode. Other modes (relax, autopilot) are left alone.
func SyncMode(ctx context.Context, q sqlc.Querier, api *officialosu.Client, logger *slog.Logger,
	userID, banchoUserID int32, mode int16, preloaded *officialosu.User) error {
	modeName, ok := officialosu.ModeName(mode)
	if !ok {
		return nil
	}
	var user officialosu.User
	if preloaded != nil {
		user = *preloaded
	} else {
		var err error
		if user, err = api.GetUserByID(ctx, banchoUserID, modeName); err != nil {
			return fmt.Errorf("get bancho user %d: %w", banchoUserID, err)
		}
	}
	scores, err := api.GetUserBestScores(ctx, banchoUserID, modeName, bestScoreLimit)
	if err != nil {
		return fmt.Errorf("get bancho best scores: %w", err)
	}

	if err := q.DeleteBanchoBestScores(ctx, sqlc.DeleteBanchoBestScoresParams{UserID: userID, Mode: mode}); err != nil {
		return fmt.Errorf("delete bancho best scores: %w", err)
	}
	entries := make([]BestScore, 0, len(scores))
	for _, sc := range scores {
		row := bestScoreRow(userID, mode, sc)
		if err := q.InsertBanchoBestScore(ctx, row); err != nil {
			return fmt.Errorf("insert bancho best score: %w", err)
		}
		entries = append(entries, BestScore{MapMD5: row.MapMd5, BeatmapID: row.BeatmapID, PP: row.Pp,
			AccuracyPercent: row.Accuracy, Score: row.Score})
	}
	slices.SortFunc(entries, better)

	st := user.Statistics
	weighted := WeightedPP(entries)
	bonusPP := max(0, st.PP-weighted)
	if st.PP <= 0 && weighted > 0 {
		rankedScores := max(int64(len(entries)),
			st.GradeCounts.SSH+st.GradeCounts.SS+st.GradeCounts.SH+st.GradeCounts.S+st.GradeCounts.A)
		bonusPP = BonusPP(rankedScores)
	}
	base := sqlc.BanchoUserStat{
		UserID: userID, Mode: mode,
		BasePp: st.PP, BonusPp: bonusPP, BaseRank: st.GlobalRank,
		BaseAccuracy: st.HitAccuracy, BaseRankedScore: st.RankedScore, BaseTotalScore: st.TotalScore,
		BasePlays: clamp32(st.PlayCount), BasePlaytime: clamp32(st.PlayTime), BaseMaxCombo: clamp32(st.MaximumCombo),
		BaseTotalHits: clamp32(st.TotalHits), BaseXhCount: clamp32(st.GradeCounts.SSH),
		BaseXCount: clamp32(st.GradeCounts.SS), BaseShCount: clamp32(st.GradeCounts.SH),
		BaseSCount: clamp32(st.GradeCounts.S), BaseACount: clamp32(st.GradeCounts.A),
	}
	if err := q.UpsertBanchoUserStats(ctx, sqlc.UpsertBanchoUserStatsParams{
		UserID: base.UserID, Mode: base.Mode, BasePp: base.BasePp, BonusPp: base.BonusPp, BaseRank: base.BaseRank,
		BaseAccuracy: base.BaseAccuracy, BaseRankedScore: base.BaseRankedScore, BaseTotalScore: base.BaseTotalScore,
		BasePlays: base.BasePlays, BasePlaytime: base.BasePlaytime, BaseMaxCombo: base.BaseMaxCombo,
		BaseTotalHits: base.BaseTotalHits, BaseXhCount: base.BaseXhCount, BaseXCount: base.BaseXCount,
		BaseShCount: base.BaseShCount, BaseSCount: base.BaseSCount, BaseACount: base.BaseACount,
	}); err != nil {
		return fmt.Errorf("upsert bancho user stats: %w", err)
	}

	combined, err := Recalculate(ctx, q, api, logger, userID, mode, base)
	if err != nil {
		return err
	}

	if err := q.CreateUserStats(ctx, sqlc.CreateUserStatsParams{UserID: userID, Modes: []int16{mode}}); err != nil {
		return fmt.Errorf("create user stats: %w", err)
	}
	local, err := q.GetUserStats(ctx, sqlc.GetUserStatsParams{UserID: userID, Mode: mode})
	if err != nil {
		return fmt.Errorf("get user stats: %w", err)
	}
	return q.UpdateUserStats(ctx, mergeCounters(local, base, combined))
}

func mergeCounters(local sqlc.UserStat, base sqlc.BanchoUserStat, combined Stats) sqlc.UpdateUserStatsParams {
	return sqlc.UpdateUserStatsParams{
		UserID:      base.UserID,
		Mode:        base.Mode,
		TotalScore:  max(local.TotalScore, base.BaseTotalScore),
		RankedScore: max(local.RankedScore, base.BaseRankedScore),
		Pp:          int32(math.Round(combined.PP)),
		Plays:       max(local.Plays, base.BasePlays),
		Playtime:    max(local.Playtime, base.BasePlaytime),
		Accuracy:    combined.AccuracyPercent,
		MaxCombo:    max(local.MaxCombo, base.BaseMaxCombo),
		TotalHits:   max(local.TotalHits, base.BaseTotalHits),
		XhCount:     max(local.XhCount, base.BaseXhCount),
		XCount:      max(local.XCount, base.BaseXCount),
		ShCount:     max(local.ShCount, base.BaseShCount),
		SCount:      max(local.SCount, base.BaseSCount),
		ACount:      max(local.ACount, base.BaseACount),
		BanchoRank:  combined.Rank,
	}
}

func bestScoreRow(userID int32, mode int16, sc officialosu.Score) sqlc.InsertBanchoBestScoreParams {
	playedAt := time.Time(sc.CreatedAt)
	if playedAt.IsZero() {
		playedAt = time.Unix(0, 0).UTC()
	}
	st := sc.Statistics
	return sqlc.InsertBanchoBestScoreParams{
		UserID: userID, Mode: mode, BanchoScoreID: sc.ID, BeatmapID: sc.Beatmap.ID, MapMd5: sc.Beatmap.Checksum,
		Score: sc.Score, Pp: sc.PP, Accuracy: sc.Accuracy * 100, MaxCombo: sc.MaxCombo,
		Mods: officialosu.AcronymsToMods(sc.Mods), N300: st.N300, N100: st.N100, N50: st.N50,
		Nmiss: st.Nmiss, Nkatu: st.Nkatu, Ngeki: st.Ngeki, Grade: cmp.Or(sc.Rank, "D"), Perfect: sc.Perfect,
		PlayedAt: playedAt,
	}
}

func clamp32(v int64) int32 {
	return int32(min(max(v, math.MinInt32), math.MaxInt32))
}
