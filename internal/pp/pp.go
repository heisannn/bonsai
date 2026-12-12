// Package pp computes osu!lazer's star rating and performance points for all
// four rulesets. It dispatches to the per-ruleset calculators and is the only
// package callers outside internal/pp need.
package pp

import (
	"errors"
	"fmt"
	"math"

	"github.com/heisannn/bonsai/internal/pp/beatmap"
	"github.com/heisannn/bonsai/internal/pp/catch"
	"github.com/heisannn/bonsai/internal/pp/mania"
	"github.com/heisannn/bonsai/internal/pp/mods"
	"github.com/heisannn/bonsai/internal/pp/osu"
	"github.com/heisannn/bonsai/internal/pp/taiko"
)

// Ruleset IDs, as in a .osu file's Mode field and the stable client's mode.
const (
	ModeOsu   = beatmap.ModeOsu
	ModeTaiko = beatmap.ModeTaiko
	ModeCatch = beatmap.ModeCatch
	ModeMania = beatmap.ModeMania
)

var (
	// ErrUnsupportedMode is returned for a mode outside ModeOsu..ModeMania.
	ErrUnsupportedMode = errors.New("pp: unsupported mode")
	// ErrNotConvertible is returned when a ruleset-specific beatmap is asked
	// for another ruleset; osu! only converts osu!standard beatmaps.
	ErrNotConvertible = errors.New("pp: beatmap cannot be converted to this mode")
	// ErrTooComplex is returned for beatmaps whose objects would expand into
	// more nested objects than any real map has; the calculators' memory and
	// time grow with that count.
	ErrTooComplex = errors.New("pp: beatmap exceeds complexity limit")
)

const (
	maxHitObjects   = 100_000
	maxNestedEvents = 1_000_000
)

// ScoreParams is a score in osu!stable's terms. Mods should carry
// mods.Classic for scores set on stable. Each ruleset reads the counts the way
// its own ScoreParams documents (e.g. NGeki is mania's Perfect).
type ScoreParams struct {
	Mode     int
	Mods     mods.Mods
	MaxCombo int

	N300, N100, N50, NGeki, NKatu, NMiss int
	// LegacyTotalScore is the score V1 total; 0 means unknown. osu! only.
	LegacyTotalScore int64
	// SliderTailMiss and LargeTickMiss are only recorded by lazer scores. osu! only.
	SliderTailMiss, LargeTickMiss int
}

// DifficultyResult holds the ruleset-independent values plus exactly one
// non-nil ruleset-specific attribute set.
type DifficultyResult struct {
	StarRating float64
	MaxCombo   int

	Osu   *osu.DifficultyAttributes
	Taiko *taiko.DifficultyAttributes
	Catch *catch.DifficultyAttributes
	Mania *mania.DifficultyAttributes
}

// PerformanceResult holds the total pp, the difficulty it was computed from
// and exactly one non-nil ruleset-specific attribute set.
type PerformanceResult struct {
	Total      float64
	Difficulty DifficultyResult

	Osu   *osu.PerformanceAttributes
	Taiko *taiko.PerformanceAttributes
	Catch *catch.PerformanceAttributes
	Mania *mania.PerformanceAttributes
}

// CalculateDifficulty parses a .osu file and computes its difficulty in mode with mods m.
func CalculateDifficulty(rawOsu []byte, mode int, m mods.Mods) (res DifficultyResult, err error) {
	defer recoverInto(&err)
	bm, err := beatmap.ParseBytes(rawOsu)
	if err != nil {
		return DifficultyResult{}, err
	}
	return CalculateDifficultyFromBeatmap(bm, mode, m)
}

// CalculateDifficultyFromBeatmap computes bm's difficulty in mode with mods m.
func CalculateDifficultyFromBeatmap(bm *beatmap.Beatmap, mode int, m mods.Mods) (res DifficultyResult, err error) {
	if err := checkMode(bm, mode); err != nil {
		return DifficultyResult{}, err
	}
	defer recoverInto(&err)
	return difficulty(bm, mode, m), nil
}

// CalculatePerformance parses a .osu file and computes score's performance on it.
func CalculatePerformance(rawOsu []byte, score ScoreParams) (res PerformanceResult, err error) {
	bm, err := ParseBeatmap(rawOsu)
	if err != nil {
		return PerformanceResult{}, err
	}
	return CalculatePerformanceFromBeatmap(bm, score)
}

// ParseBeatmap parses a .osu file for repeated CalculatePerformanceFromBeatmap
// calls; the calculators do not modify it.
func ParseBeatmap(rawOsu []byte) (bm *beatmap.Beatmap, err error) {
	defer recoverInto(&err)
	return beatmap.ParseBytes(rawOsu)
}

// CalculatePerformanceFromBeatmap computes score's performance on bm.
func CalculatePerformanceFromBeatmap(bm *beatmap.Beatmap, score ScoreParams) (res PerformanceResult, err error) {
	if err := checkMode(bm, score.Mode); err != nil {
		return PerformanceResult{}, err
	}
	defer recoverInto(&err)

	d := difficulty(bm, score.Mode, score.Mods)
	return performance(bm, score, d), nil
}

func performance(bm *beatmap.Beatmap, score ScoreParams, d DifficultyResult) (res PerformanceResult) {
	res.Difficulty = d
	switch score.Mode {
	case ModeOsu:
		p := osu.CalculatePerformance(bm, *d.Osu, osu.ScoreParams{
			Mods: score.Mods, MaxCombo: score.MaxCombo,
			N300: score.N300, N100: score.N100, N50: score.N50, NMiss: score.NMiss,
			LegacyTotalScore: score.LegacyTotalScore,
			SliderTailMiss:   score.SliderTailMiss, LargeTickMiss: score.LargeTickMiss,
		})
		res.Osu, res.Total = &p, p.Total
	case ModeTaiko:
		p := taiko.CalculatePerformance(bm, *d.Taiko, taiko.ScoreParams{
			Mods: score.Mods, MaxCombo: score.MaxCombo,
			N300: score.N300, N100: score.N100, N50: score.N50,
			NGeki: score.NGeki, NKatu: score.NKatu, NMiss: score.NMiss,
		})
		res.Taiko, res.Total = &p, p.Total
	case ModeCatch:
		p := catch.CalculatePerformance(bm, *d.Catch, catch.ScoreParams{
			Mods: score.Mods, MaxCombo: score.MaxCombo,
			N300: score.N300, N100: score.N100, N50: score.N50, NKatu: score.NKatu, NMiss: score.NMiss,
		})
		res.Catch, res.Total = &p, p.Total
	case ModeMania:
		p := mania.CalculatePerformance(bm, *d.Mania, mania.ScoreParams{
			Mods: score.Mods, MaxCombo: score.MaxCombo,
			NGeki: score.NGeki, N300: score.N300, NKatu: score.NKatu,
			N100: score.N100, N50: score.N50, NMiss: score.NMiss,
		})
		res.Mania, res.Total = &p, p.Total
	}
	return res
}

func checkMode(bm *beatmap.Beatmap, mode int) error {
	if mode < ModeOsu || mode > ModeMania {
		return fmt.Errorf("%w: %d", ErrUnsupportedMode, mode)
	}
	if bm == nil {
		return errors.New("pp: nil beatmap")
	}
	if bm.Mode != ModeOsu && bm.Mode != mode {
		return fmt.Errorf("%w: mode %d beatmap as mode %d", ErrNotConvertible, bm.Mode, mode)
	}
	return checkComplexity(bm)
}

// checkComplexity bounds the nested objects (ticks, repeats, droplets,
// converted notes) the rulesets generate from sliders, without generating them.
func checkComplexity(bm *beatmap.Beatmap) error {
	if len(bm.HitObjects) > maxHitObjects {
		return fmt.Errorf("%w: %d hit objects", ErrTooComplex, len(bm.HitObjects))
	}
	events := float64(len(bm.HitObjects))
	for i := range bm.HitObjects {
		ho := &bm.HitObjects[i]
		if ho.Slider == nil {
			continue
		}
		spans := float64(ho.Slider.SpanCount())
		length := math.Min(ho.Slider.Path.Distance(), 100_000)
		tickDistance := 100 * bm.Difficulty.SliderMultiplier * ho.Slider.SliderVelocityMultiplier / bm.Difficulty.SliderTickRate
		// osu!catch halves the tick distance down to (50, 100] for tiny droplets.
		tickDistance = math.Min(tickDistance, 50)
		perSpan := 2.0
		if tickDistance > 0 && !math.IsNaN(length) {
			perSpan += length / tickDistance
		}
		events += spans * perSpan
		if events > maxNestedEvents || math.IsNaN(events) {
			return fmt.Errorf("%w: over %d nested objects", ErrTooComplex, maxNestedEvents)
		}
	}
	return nil
}

func difficulty(bm *beatmap.Beatmap, mode int, m mods.Mods) DifficultyResult {
	switch mode {
	case ModeOsu:
		a := osu.CalculateDifficulty(bm, m)
		return DifficultyResult{StarRating: a.StarRating, MaxCombo: a.MaxCombo, Osu: &a}
	case ModeTaiko:
		a := taiko.CalculateDifficulty(bm, m)
		return DifficultyResult{StarRating: a.StarRating, MaxCombo: a.MaxCombo, Taiko: &a}
	case ModeCatch:
		a := catch.CalculateDifficulty(bm, m)
		return DifficultyResult{StarRating: a.StarRating, MaxCombo: a.MaxCombo, Catch: &a}
	default:
		a := mania.CalculateDifficulty(bm, m)
		return DifficultyResult{StarRating: a.StarRating, MaxCombo: a.MaxCombo, Mania: &a}
	}
}

func recoverInto(err *error) {
	if r := recover(); r != nil {
		*err = fmt.Errorf("pp: calculator panicked: %v", r)
	}
}
