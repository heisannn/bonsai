package pp

import (
	"errors"
	"math"

	"github.com/heisannn/bonsai/internal/pp/mods"
	"github.com/heisannn/bonsai/internal/pp/osu"
)

var ErrImpossibleFC = errors.New("pp: accuracy outside full combo range")

type FCEstimate struct {
	PerformanceResult
	Accuracy float64
}

// EstimateFC uses the closest stable accuracy, preferring fewer 50s on ties.
func EstimateFC(raw []byte, mode int, m mods.Mods, accuracy float64) (res FCEstimate, err error) {
	defer recoverInto(&err)
	bm, err := ParseBeatmap(raw)
	if err != nil {
		return res, err
	}
	m |= mods.Classic
	d, err := CalculateDifficultyFromBeatmap(bm, mode, m)
	if err != nil {
		return res, err
	}
	if d.MaxCombo <= 0 || !(accuracy > 0 && accuracy <= 100) {
		return res, ErrImpossibleFC
	}
	s := ScoreParams{Mode: mode, Mods: m, MaxCombo: d.MaxCombo}
	fraction := accuracy / 100
	if m.Has(mods.PF) {
		fraction = 1
	}
	switch mode {
	case ModeOsu, ModeMania:
		n := len(bm.HitObjects)
		if mode == ModeMania {
			n = d.Mania.Notes
		}
		if n == 0 || fraction < 1.0/6 {
			return res, ErrImpossibleFC
		}
		// A stable slider must earn 300 to contribute its entire combo.
		eligible, can50 := n, n
		if mode == ModeOsu {
			eligible, can50 = osu.MaxComboJudgementLimits(bm, m)
		}
		res.Accuracy = fitJudgements(&s, n, eligible, can50, fraction)
	case ModeTaiko:
		if fraction < 0.5 {
			return res, ErrImpossibleFC
		}
		s.N100 = int(math.Round(float64(d.MaxCombo) * (1 - fraction) * 2))
		s.N300 = d.MaxCombo - s.N100
		res.Accuracy = 100 * float64(2*s.N300+s.N100) / float64(2*d.MaxCombo)
	case ModeCatch:
		s.N300 = d.MaxCombo
		total := d.MaxCombo + d.Catch.TinyDroplets
		s.NKatu = int(math.Round(float64(total) * (1 - fraction)))
		if s.NKatu > d.Catch.TinyDroplets {
			return res, ErrImpossibleFC
		}
		s.N50 = d.Catch.TinyDroplets - s.NKatu
		res.Accuracy = 100 * float64(total-s.NKatu) / float64(total)
	}
	res.PerformanceResult = performance(bm, s, d)
	return res, nil
}

// In units of 50 points, a 50 loses 5 and a 100 loses 4. Mania also
// allows losses of 2 (200s). For each 50 count the rest is on a fixed grid.
func fitJudgements(s *ScoreParams, n, eligible, can50 int, fraction float64) float64 {
	target := float64(6*n) * (1 - fraction)
	step := 4
	if s.Mode == ModeMania {
		step = 2
	}
	bestDelta := math.Inf(1)
	bestLoss := 0
	for fifties := 0; fifties <= can50; fifties++ {
		remaining := target - float64(5*fifties)
		loss := min(4*(eligible-fifties), max(0, int(math.Round(remaining/float64(step)))*step))
		delta := math.Abs(remaining - float64(loss))
		if delta < bestDelta {
			bestDelta = delta
			bestLoss = 5*fifties + loss
			s.N50 = fifties
			if s.Mode == ModeMania {
				// Prefer 200s over 100s and assume MAX for perfect judgements.
				s.N100 = max(0, loss/2-(n-fifties))
				s.NKatu = loss/2 - 2*s.N100
				s.NGeki = n - fifties - s.NKatu - s.N100
			} else {
				s.N100 = loss / 4
				s.N300 = n - fifties - s.N100
			}
		}
		if remaining <= 0 || bestDelta == 0 {
			break
		}
	}
	return 100 * float64(6*n-bestLoss) / float64(6*n)
}
