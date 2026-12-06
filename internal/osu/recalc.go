package osu

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"iter"
	"math"
	"slices"
	"sync"

	"golang.org/x/sync/errgroup"

	"github.com/heisannn/bonsai/internal/db/sqlc"
	"github.com/heisannn/bonsai/internal/pp/beatmap"
)

// RecalcOptions selects what Recalculate rewrites. Nil filters match everything.
type RecalcOptions struct {
	// DryRun reports what would change without writing.
	DryRun bool
	// OnlyZero recalculates only scores stored with 0pp. Best scores and
	// user stats are still reconciled.
	OnlyZero bool
	UserID   *int32
	Mode     *int16
	// Workers is how many beatmaps are recalculated at once; <= 0 means 4.
	Workers int
}

// RecalcReport counts what Recalculate looked at and changed.
type RecalcReport struct {
	BeatmapsProcessed int
	BeatmapsFailed    int
	ScoresScanned     int
	ScoresUpdated     int
	BestStatusUpdated int
	StatsUpdated      int
	StatsFailed       int
}

// Recalculate recomputes the pp of stored passing scores on leaderboard maps,
// then which score is best in the pp-ordered modes, then each player's pp,
// accuracy and Bancho rank. It writes only values that differ, so a second
// run changes nothing. A beatmap whose .osu file is unavailable is skipped
// and its scores keep their pp.
func (s *Server) Recalculate(ctx context.Context, opts RecalcOptions) (RecalcReport, error) {
	if opts.Workers <= 0 {
		opts.Workers = 4
	}
	srv := s
	if opts.DryRun {
		cp := *s
		cp.q = &dryRunQuerier{Querier: s.q, pp: map[int64]float64{}, status: map[int64]int16{}}
		srv = &cp
	}
	var r RecalcReport
	if err := srv.recalcScores(ctx, opts, &r); err != nil {
		return r, fmt.Errorf("recalc scores: %w", err)
	}
	if err := srv.reconcileBest(ctx, opts, &r); err != nil {
		return r, fmt.Errorf("reconcile best scores: %w", err)
	}
	if err := srv.recalcStats(ctx, opts, &r); err != nil {
		return r, fmt.Errorf("recalc user stats: %w", err)
	}
	return r, nil
}

func (s *Server) recalcScores(ctx context.Context, opts RecalcOptions, r *RecalcReport) error {
	rows, err := s.q.ListScoresForRecalc(ctx, sqlc.ListScoresForRecalcParams{
		OnlyZero: opts.OnlyZero, UserID: opts.UserID, Mode: opts.Mode,
	})
	if err != nil {
		return err
	}
	r.ScoresScanned = len(rows)

	var mu sync.Mutex
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(opts.Workers)
	for group := range chunkBy(rows, func(a, b sqlc.ListScoresForRecalcRow) bool { return a.Score.MapMd5 == b.Score.MapMd5 }) {
		if ctx.Err() != nil {
			break
		}
		g.Go(func() error {
			updated, ok, err := s.recalcBeatmapScores(ctx, group)
			mu.Lock()
			defer mu.Unlock()
			r.ScoresUpdated += updated
			if ok {
				r.BeatmapsProcessed++
			} else {
				r.BeatmapsFailed++
			}
			return err
		})
	}
	return g.Wait()
}

// recalcBeatmapScores rewrites the pp of rows, which share one beatmap. ok
// is false when the beatmap's .osu file is unavailable.
func (s *Server) recalcBeatmapScores(ctx context.Context, rows []sqlc.ListScoresForRecalcRow) (updated int, ok bool, err error) {
	bm := rows[0].Beatmap
	load := sync.OnceValues(func() (*beatmap.Beatmap, error) { return s.loadBeatmap(ctx, bm) })
	for _, row := range rows {
		sc := row.Score
		pp, err := scorePP(storedPPScore(sc), load)
		if errors.Is(err, errNoBeatmap) {
			s.logger.Warn("recalc: skipping beatmap", "beatmap_id", bm.ID, "md5", bm.Md5, "err", err)
			return updated, false, nil
		}
		if err != nil {
			s.logger.Warn("pp: score not calculated", "score_id", sc.ID, "beatmap_id", bm.ID, "mode", sc.Mode, "err", err)
		}
		if pp == sc.Pp {
			continue
		}
		if err := s.q.UpdateScorePP(ctx, sqlc.UpdateScorePPParams{ID: sc.ID, Pp: pp}); err != nil {
			return updated, true, err
		}
		updated++
	}
	return updated, true, nil
}

// reconcileBest marks the best score of each (player, map, mode) in the
// pp-ordered modes, whose order the pp rewrite may have changed.
func (s *Server) reconcileBest(ctx context.Context, opts RecalcOptions, r *RecalcReport) error {
	scores, err := s.q.ListScoresForBestRecalc(ctx, sqlc.ListScoresForBestRecalcParams{UserID: opts.UserID, Mode: opts.Mode})
	if err != nil {
		return err
	}
	same := func(a, b sqlc.Score) bool { return a.UserID == b.UserID && a.MapMd5 == b.MapMd5 && a.Mode == b.Mode }
	for group := range chunkBy(scores, same) {
		best := slices.MinFunc(group, bestFirst)
		for _, sc := range group {
			want := scoreSubmitted
			if sc.ID == best.ID {
				want = scoreBest
			}
			if sc.Status == want {
				continue
			}
			if err := s.q.UpdateScoreStatus(ctx, sqlc.UpdateScoreStatusParams{ID: sc.ID, Status: want}); err != nil {
				return err
			}
			r.BestStatusUpdated++
		}
	}
	return nil
}

// bestFirst orders pp-mode scores as SubmitScore ranks them: by pp, then
// score, and the earlier play on a tie.
func bestFirst(a, b sqlc.Score) int {
	switch {
	case betterThan(true, a.Pp, a.Score, b):
		return -1
	case betterThan(true, b.Pp, b.Score, a):
		return 1
	}
	return cmp.Compare(a.ID, b.ID)
}

func (s *Server) recalcStats(ctx context.Context, opts RecalcOptions, r *RecalcReport) error {
	rows, err := s.q.ListUserStatsForRecalc(ctx, sqlc.ListUserStatsForRecalcParams{UserID: opts.UserID, Mode: opts.Mode})
	if err != nil {
		return err
	}
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		old, st := row.UserStat, row.UserStat
		if err := s.rankedStats(ctx, row.User, &st); err != nil {
			s.logger.Warn("recalc: user stats not calculated", "user_id", st.UserID, "mode", st.Mode, "err", err)
			r.StatsFailed++
			continue
		}
		if st.Pp == old.Pp && st.Accuracy == old.Accuracy && st.BanchoRank == old.BanchoRank {
			continue
		}
		if err := s.q.UpdateUserStatsPP(ctx, sqlc.UpdateUserStatsPPParams{
			UserID: st.UserID, Mode: st.Mode, Pp: st.Pp, Accuracy: st.Accuracy, BanchoRank: st.BanchoRank,
		}); err != nil {
			return err
		}
		r.StatsUpdated++
	}
	return nil
}

// chunkBy yields the runs of consecutive items that same holds between.
func chunkBy[T any](items []T, same func(a, b T) bool) iter.Seq[[]T] {
	return func(yield func([]T) bool) {
		for start := 0; start < len(items); {
			end := start + 1
			for end < len(items) && same(items[start], items[end]) {
				end++
			}
			if !yield(items[start:end]) {
				return
			}
			start = end
		}
	}
}

// dryRunQuerier records Recalculate's score writes instead of applying them
// and shows them to its later reads, so a dry run reports exactly what a real
// run would change.
type dryRunQuerier struct {
	sqlc.Querier

	mu     sync.Mutex
	pp     map[int64]float64
	status map[int64]int16
}

func (d *dryRunQuerier) UpdateScorePP(_ context.Context, p sqlc.UpdateScorePPParams) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.pp[p.ID] = p.Pp
	return nil
}

func (d *dryRunQuerier) UpdateScoreStatus(_ context.Context, p sqlc.UpdateScoreStatusParams) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.status[p.ID] = p.Status
	return nil
}

func (d *dryRunQuerier) UpdateUserStatsPP(context.Context, sqlc.UpdateUserStatsPPParams) error {
	return nil
}

func (d *dryRunQuerier) apply(sc sqlc.Score) sqlc.Score {
	d.mu.Lock()
	defer d.mu.Unlock()
	if pp, ok := d.pp[sc.ID]; ok {
		sc.Pp = pp
	}
	if st, ok := d.status[sc.ID]; ok {
		sc.Status = st
	}
	return sc
}

func (d *dryRunQuerier) ListScoresForBestRecalc(ctx context.Context, p sqlc.ListScoresForBestRecalcParams) ([]sqlc.Score, error) {
	scores, err := d.Querier.ListScoresForBestRecalc(ctx, p)
	for i, sc := range scores {
		scores[i] = d.apply(sc)
	}
	return scores, err
}

// ListUserBestScores reads every stored best score, then applies the
// recorded pp and best-score changes before ranking.
func (d *dryRunQuerier) ListUserBestScores(ctx context.Context, p sqlc.ListUserBestScoresParams) ([]sqlc.Score, error) {
	limit := p.MaxRows
	p.MaxRows = math.MaxInt32
	stored, err := d.Querier.ListUserBestScores(ctx, p)
	if err != nil {
		return nil, err
	}
	var best []sqlc.Score
	for _, sc := range stored {
		if sc = d.apply(sc); sc.Status == scoreBest {
			best = append(best, sc)
		}
	}
	d.mu.Lock()
	var promoted []int64
	for id, st := range d.status {
		if st == scoreBest {
			promoted = append(promoted, id)
		}
	}
	d.mu.Unlock()
	for _, id := range promoted {
		sc, err := d.Querier.GetScore(ctx, id)
		if err != nil {
			return nil, err
		}
		if sc.UserID != p.UserID || sc.Mode != p.Mode || slices.ContainsFunc(best, func(b sqlc.Score) bool { return b.ID == id }) {
			continue
		}
		bm, err := d.Querier.GetBeatmapByMD5(ctx, sc.MapMd5)
		if err != nil {
			return nil, err
		}
		if awardsRankedScore(bm.Status) {
			best = append(best, d.apply(sc))
		}
	}
	slices.SortStableFunc(best, func(a, b sqlc.Score) int { return cmp.Compare(b.Pp, a.Pp) })
	return best[:min(len(best), int(limit))], nil
}
