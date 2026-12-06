package osu

import (
	"encoding/binary"
	"encoding/json"
	"hash/fnv"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"testing"

	"github.com/heisannn/bonsai/internal/pp/beatmap"
	"github.com/heisannn/bonsai/internal/pp/mods"
)

const tolerance = 1e-7

type goldenCase struct {
	Name    string `json:"name"`
	MapFile string `json:"map_file"`
	Mods    uint32 `json:"mods"`
	Classic bool   `json:"classic"`
	Score   struct {
		Combo            int   `json:"combo"`
		N300             int   `json:"n300"`
		N100             int   `json:"n100"`
		N50              int   `json:"n50"`
		NMiss            int   `json:"nmiss"`
		LegacyTotalScore int64 `json:"legacy_total_score"`
		SliderTailMiss   int   `json:"slider_tail_miss"`
		LargeTickMiss    int   `json:"large_tick_miss"`
	} `json:"score"`
	ExpectedDifficulty struct {
		StarRating float64             `json:"star_rating"`
		MaxCombo   int                 `json:"max_combo"`
		Attributes map[string]*float64 `json:"attributes"`
	} `json:"expected_difficulty"`
	ExpectedPerformance struct {
		Total      float64             `json:"total"`
		Attributes map[string]*float64 `json:"attributes"`
	} `json:"expected_performance"`
}

func ptr(v float64) *float64 { return &v }

func difficultyFields(a DifficultyAttributes) map[string]*float64 {
	return map[string]*float64{
		"aim_difficult_slider_count":       ptr(a.AimDifficultSliderCount),
		"aim_difficult_strain_count":       ptr(a.AimDifficultStrainCount),
		"aim_difficulty":                   ptr(a.AimDifficulty),
		"aim_top_weighted_slider_factor":   ptr(a.AimTopWeightedSliderFactor),
		"flashlight_difficulty":            a.FlashlightDifficulty,
		"hit_circle_count":                 ptr(float64(a.HitCircleCount)),
		"legacy_score_base_multiplier":     ptr(a.LegacyScoreBaseMultiplier),
		"maximum_legacy_combo_score":       ptr(a.MaximumLegacyComboScore),
		"nested_score_per_object":          ptr(a.NestedScorePerObject),
		"reading_difficult_note_count":     ptr(a.ReadingDifficultNoteCount),
		"reading_difficulty":               ptr(a.ReadingDifficulty),
		"slider_count":                     ptr(float64(a.SliderCount)),
		"slider_factor":                    ptr(a.SliderFactor),
		"speed_difficult_strain_count":     ptr(a.SpeedDifficultStrainCount),
		"speed_difficulty":                 ptr(a.SpeedDifficulty),
		"speed_note_count":                 ptr(a.SpeedNoteCount),
		"speed_top_weighted_slider_factor": ptr(a.SpeedTopWeightedSliderFactor),
		"spinner_count":                    ptr(float64(a.SpinnerCount)),
	}
}

func performanceFields(p PerformanceAttributes) map[string]*float64 {
	return map[string]*float64{
		"accuracy":                         ptr(p.Accuracy),
		"aim":                              ptr(p.Aim),
		"aim_estimated_slider_breaks":      ptr(p.AimEstimatedSliderBreaks),
		"combo_based_estimated_miss_count": ptr(p.ComboBasedEstimatedMissCount),
		"effective_miss_count":             ptr(p.EffectiveMissCount),
		"flashlight":                       ptr(p.Flashlight),
		"reading":                          ptr(p.Reading),
		"score_based_estimated_miss_count": p.ScoreBasedEstimatedMissCount,
		"speed":                            ptr(p.Speed),
		"speed_deviation":                  p.SpeedDeviation,
		"speed_estimated_slider_breaks":    ptr(p.SpeedEstimatedSliderBreaks),
	}
}

func relErr(got, want float64) float64 {
	if got == want {
		return 0
	}
	return math.Abs(got-want) / math.Max(math.Abs(want), 1)
}

func TestGolden(t *testing.T) {
	raw, err := os.ReadFile("../testdata/golden/osu.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []goldenCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("empty golden")
	}

	maps := map[string]*beatmap.Beatmap{}
	diffs := map[string]DifficultyAttributes{}
	maxErr, maxErrAt := 0.0, ""
	exact := 0
	compared := 0
	h := fnv.New64a()
	passed := 0

	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			bm, ok := maps[c.MapFile]
			if !ok {
				b, err := os.ReadFile(filepath.Join("../testdata", c.MapFile))
				if err != nil {
					t.Fatal(err)
				}
				if bm, err = beatmap.ParseBytes(b); err != nil {
					t.Fatal(err)
				}
				maps[c.MapFile] = bm
			}

			m := mods.Mods(c.Mods)
			if c.Classic {
				m |= mods.Classic
			}
			key := c.MapFile + "|" + strconv.FormatUint(uint64(m), 10)
			d, ok := diffs[key]
			if !ok {
				d = CalculateDifficulty(bm, m)
				diffs[key] = d
			}
			p := CalculatePerformance(bm, d, ScoreParams{
				Mods:             m,
				MaxCombo:         c.Score.Combo,
				N300:             c.Score.N300,
				N100:             c.Score.N100,
				N50:              c.Score.N50,
				NMiss:            c.Score.NMiss,
				LegacyTotalScore: c.Score.LegacyTotalScore,
				SliderTailMiss:   c.Score.SliderTailMiss,
				LargeTickMiss:    c.Score.LargeTickMiss,
			})

			if d.MaxCombo != c.ExpectedDifficulty.MaxCombo {
				t.Errorf("max_combo = %d, want %d", d.MaxCombo, c.ExpectedDifficulty.MaxCombo)
			}

			check := func(name string, got, want *float64) {
				if want == nil || got == nil {
					if (want == nil) != (got == nil) {
						t.Errorf("%s = %v, want %v", name, deref(got), deref(want))
					}
					return
				}
				compared++
				var buf [8]byte
				binary.LittleEndian.PutUint64(buf[:], math.Float64bits(*got))
				h.Write(buf[:])
				e := relErr(*got, *want)
				if e == 0 {
					exact++
				}
				if e > maxErr {
					maxErr, maxErrAt = e, c.Name+" "+name
				}
				if e > tolerance || math.IsNaN(*got) {
					t.Errorf("%s = %.17g, want %.17g (rel err %.3g)", name, *got, *want, e)
				}
			}

			check("star_rating", &d.StarRating, &c.ExpectedDifficulty.StarRating)
			checkAll(t, "difficulty", difficultyFields(d), c.ExpectedDifficulty.Attributes, check)
			check("total", &p.Total, &c.ExpectedPerformance.Total)
			checkAll(t, "performance", performanceFields(p), c.ExpectedPerformance.Attributes, check)
			if !t.Failed() {
				passed++
			}
		})
	}

	t.Logf("%d/%d cases passed; %d/%d values bit-exact; max relative error %.3g (%s); output hash %016x",
		passed, len(cases), exact, compared, maxErr, maxErrAt, h.Sum64())
}

func checkAll(t *testing.T, kind string, got, want map[string]*float64, check func(string, *float64, *float64)) {
	t.Helper()
	names := make([]string, 0, len(want))
	for k := range want {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		g, ok := got[k]
		if !ok {
			t.Errorf("%s attribute %q not produced", kind, k)
			continue
		}
		check(k, g, want[k])
	}
	for k := range got {
		if _, ok := want[k]; !ok {
			t.Errorf("%s attribute %q missing from golden", kind, k)
		}
	}
}

func deref(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}
