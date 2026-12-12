package osu

import (
	"math"

	"github.com/heisannn/bonsai/internal/pp/beatmap"
	"github.com/heisannn/bonsai/internal/pp/mods"
)

// MaxComboJudgementLimits returns the maximum combined number of 100s and
// 50s, and the subset that can be 50s, for a stable ScoreV1 maximum combo.
func MaxComboJudgementLimits(bm *beatmap.Beatmap, m mods.Mods) (eligible, can50 int) {
	od := applyDifficultyMods(bm.Difficulty, m).OD
	halfSpinsPerSecond := mods.DifficultyRange(float64(od), 3, 5, 7.5)
	for i := range bm.HitObjects {
		h := &bm.HitObjects[i]
		switch {
		case h.IsCircle():
			eligible++
			can50++
		case (h.IsSpinner() || h.IsHold()) && !m.Has(mods.SO):
			// Stable counts half turns. A 100 requires one full turn less
			// than a 300. A 50 needs at least a quarter of the required spins.
			// https://osu.ppy.sh/wiki/en/Gameplay/Judgement/osu!#spinners
			great := math.Floor(h.Duration()/1000*halfSpinsPerSecond) + 1
			ok := great - 2
			if ok >= 1 {
				eligible++
				if math.Ceil(great/4) < ok {
					can50++
				}
			}
		}
	}
	return eligible, can50
}
