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
	"github.com/heisannn/bonsai/internal/pp/mods"
	"github.com/heisannn/bonsai/internal/scoring"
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
		cp.q = &dryRunQuerier{Querier: s.q, pp: map[int64]sqlc.UpdateScorePPParams{}}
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
		calculated := err == nil && scoring.RankedMods(sc.Mods)
		if pp == sc.Pp && calculated == sc.PpCalculated {
			continue
		}
		if err := s.q.UpdateScorePP(ctx, sqlc.UpdateScorePPParams{ID: sc.ID, Pp: pp, PpCalculated: calculated}); err != nil {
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

	mu sync.Mutex
	pp map[int64]sqlc.UpdateScorePPParams
}

func (d *dryRunQuerier) UpdateScorePP(_ context.Context, p sqlc.UpdateScorePPParams) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.pp[p.ID] = p
	return nil
}

func (d *dryRunQuerier) UpdateScoreStatus(context.Context, sqlc.UpdateScoreStatusParams) error {
	return nil
}

func (d *dryRunQuerier) UpdateUserStatsPP(context.Context, sqlc.UpdateUserStatsPPParams) error {
	return nil
}

func (d *dryRunQuerier) apply(sc sqlc.Score) sqlc.Score {
	d.mu.Lock()
	defer d.mu.Unlock()
	if pp, ok := d.pp[sc.ID]; ok {
		sc.Pp, sc.PpCalculated = pp.Pp, pp.PpCalculated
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

// Apply simulated pp updates before limiting the candidate list.
func (d *dryRunQuerier) ListUserPPScores(ctx context.Context, p sqlc.ListUserPPScoresParams) ([]sqlc.Score, error) {
	limit := p.MaxRows
	p.AllPasses = true
	p.MaxRows = math.MaxInt32
	stored, err := d.Querier.ListUserPPScores(ctx, p)
	if err != nil {
		return nil, err
	}
	for i, sc := range stored {
		stored[i] = d.apply(sc)
	}
	return preservedScores(stored, limit), nil
}

// preservedScores mirrors ListUserPPScores after applying dry-run updates.
// A play winning both comparisons counts once. Ties retain the earlier play.
func preservedScores(scores []sqlc.Score, limit int32) []sqlc.Score {
	type group struct {
		md5    string
		modSet mods.Mods
	}
	type winners struct{ pp, score *sqlc.Score }
	byGroup := make(map[group]winners)
	for i := range scores {
		s := &scores[i]
		if !s.PpCalculated {
			continue
		}
		m := mods.Mods(uint32(s.Mods))
		if m.Has(mods.NC) {
			m |= mods.DT
		}
		if m.Has(mods.PF) {
			m |= mods.SD
		}
		k := group{s.MapMd5, m}
		w := byGroup[k]
		if w.pp == nil || s.Pp > w.pp.Pp || s.Pp == w.pp.Pp && s.ID < w.pp.ID {
			w.pp = s
		}
		if w.score == nil || s.Score > w.score.Score || s.Score == w.score.Score && s.ID < w.score.ID {
			w.score = s
		}
		byGroup[k] = w
	}
	var out []sqlc.Score
	for _, w := range byGroup {
		out = append(out, *w.pp)
		if w.score != w.pp {
			out = append(out, *w.score)
		}
	}
	slices.SortFunc(out, func(a, b sqlc.Score) int {
		return cmp.Or(cmp.Compare(b.Pp, a.Pp), cmp.Compare(a.ID, b.ID))
	})
	return out[:min(len(out), int(limit))]
}
