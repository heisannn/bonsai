package pp

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/heisannn/bonsai/internal/pp/mods"
)

type goldenCase struct {
	Name    string `json:"name"`
	MapFile string `json:"map_file"`
	Mode    int    `json:"mode"`
	Mods    uint32 `json:"mods"`
	Classic bool   `json:"classic"`
	Score   struct {
		Combo            int   `json:"combo"`
		N300             int   `json:"n300"`
		N100             int   `json:"n100"`
		N50              int   `json:"n50"`
		NGeki            int   `json:"ngeki"`
		NKatu            int   `json:"nkatu"`
		NMiss            int   `json:"nmiss"`
		LegacyTotalScore int64 `json:"legacy_total_score"`
		SliderTailMiss   int   `json:"slider_tail_miss"`
		LargeTickMiss    int   `json:"large_tick_miss"`
	} `json:"score"`
	Difficulty struct {
		StarRating float64 `json:"star_rating"`
		MaxCombo   int     `json:"max_combo"`
	} `json:"expected_difficulty"`
	Performance struct {
		Total float64 `json:"total"`
	} `json:"expected_performance"`
}

func (c goldenCase) mods() mods.Mods {
	m := mods.Mods(c.Mods)
	if c.Classic {
		m |= mods.Classic
	}
	return m
}

func (c goldenCase) params() ScoreParams {
	s := c.Score
	return ScoreParams{
		Mode: c.Mode, Mods: c.mods(), MaxCombo: s.Combo,
		N300: s.N300, N100: s.N100, N50: s.N50, NGeki: s.NGeki, NKatu: s.NKatu, NMiss: s.NMiss,
		LegacyTotalScore: s.LegacyTotalScore, SliderTailMiss: s.SliderTailMiss, LargeTickMiss: s.LargeTickMiss,
	}
}

func relErr(got, want float64) float64 {
	d := math.Abs(got - want)
	if d == 0 {
		return 0
	}
	return d / math.Max(math.Abs(want), 1)
}

func loadGolden(t *testing.T, name string) []goldenCase {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "golden", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []goldenCase
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatalf("%s: no golden cases", name)
	}
	return cases
}

func TestGoldenThroughFacade(t *testing.T) {
	const tolerance = 1e-7
	for _, tc := range []struct {
		file string
		mode int
	}{{"osu", ModeOsu}, {"taiko", ModeTaiko}, {"catch", ModeCatch}, {"mania", ModeMania}} {
		t.Run(tc.file, func(t *testing.T) {
			raws := map[string][]byte{}
			for _, c := range loadGolden(t, tc.file) {
				if c.Mode != tc.mode {
					t.Fatalf("%s: mode %d in %s.json", c.Name, c.Mode, tc.file)
				}
				raw, ok := raws[c.MapFile]
				if !ok {
					var err error
					if raw, err = os.ReadFile(filepath.Join("testdata", c.MapFile)); err != nil {
						t.Fatal(err)
					}
					raws[c.MapFile] = raw
				}

				d, err := CalculateDifficulty(raw, c.Mode, c.mods())
				if err != nil {
					t.Fatalf("%s: %v", c.Name, err)
				}
				if e := relErr(d.StarRating, c.Difficulty.StarRating); e > tolerance || d.MaxCombo != c.Difficulty.MaxCombo {
					t.Errorf("%s: difficulty = %.17g/%d, want %.17g/%d", c.Name, d.StarRating, d.MaxCombo,
						c.Difficulty.StarRating, c.Difficulty.MaxCombo)
				}
				checkOneSet(t, c.Name, c.Mode, d.Osu != nil, d.Taiko != nil, d.Catch != nil, d.Mania != nil)

				p, err := CalculatePerformance(raw, c.params())
				if err != nil {
					t.Fatalf("%s: %v", c.Name, err)
				}
				if e := relErr(p.Total, c.Performance.Total); e > tolerance {
					t.Errorf("%s: pp = %.17g, want %.17g", c.Name, p.Total, c.Performance.Total)
				}
				if p.Difficulty.StarRating != d.StarRating {
					t.Errorf("%s: performance difficulty %v != %v", c.Name, p.Difficulty.StarRating, d.StarRating)
				}
				checkOneSet(t, c.Name, c.Mode, p.Osu != nil, p.Taiko != nil, p.Catch != nil, p.Mania != nil)
			}
		})
	}
}

func checkOneSet(t *testing.T, name string, mode int, set ...bool) {
	t.Helper()
	for i, ok := range set {
		if ok != (i == mode) {
			t.Errorf("%s: mode %d result has attribute set %d = %v", name, mode, i, ok)
		}
	}
}

func TestErrors(t *testing.T) {
	osuMap, err := os.ReadFile("testdata/maps/osu/diffcalc-test.osu")
	if err != nil {
		t.Fatal(err)
	}
	maniaMap, err := os.ReadFile("testdata/maps/mania/4K.osu")
	if err != nil {
		t.Fatal(err)
	}

	for _, mode := range []int{-1, 4, 8} {
		if _, err := CalculateDifficulty(osuMap, mode, 0); !errors.Is(err, ErrUnsupportedMode) {
			t.Errorf("difficulty mode %d: err = %v", mode, err)
		}
		if _, err := CalculatePerformance(osuMap, ScoreParams{Mode: mode}); !errors.Is(err, ErrUnsupportedMode) {
			t.Errorf("performance mode %d: err = %v", mode, err)
		}
	}

	for _, mode := range []int{ModeOsu, ModeTaiko, ModeCatch} {
		if _, err := CalculatePerformance(maniaMap, ScoreParams{Mode: mode}); !errors.Is(err, ErrNotConvertible) {
			t.Errorf("mania map as mode %d: err = %v", mode, err)
		}
	}

	for name, raw := range map[string][]byte{
		"empty":   nil,
		"corrupt": []byte("osu file format vNaN\n[HitObjects]\n1,2,3"),
	} {
		if _, err := CalculateDifficulty(raw, ModeOsu, 0); err == nil {
			t.Errorf("%s: difficulty returned no error", name)
		}
		if _, err := CalculatePerformance(raw, ScoreParams{Mode: ModeOsu}); err == nil {
			t.Errorf("%s: performance returned no error", name)
		}
	}

	if _, err := CalculateDifficultyFromBeatmap(nil, ModeOsu, 0); err == nil {
		t.Error("nil beatmap returned no error")
	}
}

func craftedSliderMap(sliders int) []byte {
	var b strings.Builder
	b.WriteString("osu file format v14\n\n[General]\nMode: 0\n\n[Difficulty]\n" +
		"HPDrainRate:5\nCircleSize:4\nOverallDifficulty:8\nApproachRate:9\n" +
		"SliderMultiplier:3.6\nSliderTickRate:8\n\n[TimingPoints]\n0,300,4,2,0,100,1,0\n\n[HitObjects]\n")
	for i := range sliders {
		fmt.Fprintf(&b, "100,100,%d,2,0,L|400:100,9000,100000\n", 1000+i*1000)
	}
	return []byte(b.String())
}

func TestTooComplex(t *testing.T) {
	raw := craftedSliderMap(5)
	start := time.Now()
	if _, err := CalculateDifficulty(raw, ModeOsu, 0); !errors.Is(err, ErrTooComplex) {
		t.Errorf("difficulty: err = %v", err)
	}
	for mode := ModeOsu; mode <= ModeMania; mode++ {
		if _, err := CalculatePerformance(raw, ScoreParams{Mode: mode, N300: 5}); !errors.Is(err, ErrTooComplex) {
			t.Errorf("performance mode %d: err = %v", mode, err)
		}
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("rejection took %v", d)
	}
}

func TestEstimateFC(t *testing.T) {
	for mode, name := range []string{"osu", "taiko", "catch", "mania"} {
		raw, err := os.ReadFile(filepath.Join("testdata", "maps", name, "diffcalc-test.osu"))
		if err != nil {
			t.Fatal(err)
		}
		perfect, err := EstimateFC(raw, mode, 0, 100)
		if err != nil || !(perfect.Total > 0) {
			t.Fatalf("%s perfect: %v, %v", name, perfect.Total, err)
		}
		estimate, err := EstimateFC(raw, mode, 0, 98.5)
		if err != nil || !(estimate.Total > 0 && estimate.Total <= perfect.Total) {
			t.Errorf("%s: %v vs %v, %v", name, estimate.Total, perfect.Total, err)
		}
		if _, err := EstimateFC(raw, mode, 0, 1); !errors.Is(err, ErrImpossibleFC) {
			t.Errorf("%s impossible FC: %v", name, err)
		}
	}
}

func TestFitJudgements(t *testing.T) {
	var s ScoreParams
	if acc := fitJudgements(&s, 100, 100, 100, 0.985); acc != 98.5 || s.N300 != 98 || s.N100 != 1 || s.N50 != 1 {
		t.Fatalf("98.5%%: %v %+v", acc, s)
	}
	for _, mode := range []int{ModeOsu, ModeMania} {
		for n := 1; n <= 12; n++ {
			attainable := map[int]bool{0: true}
			for range n {
				next := map[int]bool{}
				for sum := range attainable {
					for _, points := range []int{1, 2, 4, 6} {
						if mode == ModeOsu && points == 4 {
							continue
						}
						next[sum+points] = true
					}
				}
				attainable = next
			}
			for target := 17; target <= 100; target++ {
				score := ScoreParams{Mode: mode}
				got := fitJudgements(&score, n, n, n, float64(target)/100)
				points := score.N50 + 2*score.N100 + 4*score.NKatu + 6*(score.N300+score.NGeki)
				if score.N50+score.N100+score.NKatu+score.N300+score.NGeki != n || got != 100*float64(points)/float64(6*n) {
					t.Fatalf("inconsistent %v %+v", got, score)
				}
				for possible := range attainable {
					if math.Abs(100*float64(possible)/float64(6*n)-float64(target))+1e-9 < math.Abs(got-float64(target)) {
						t.Fatalf("mode %d notes %d target %d: %v", mode, n, target, got)
					}
				}
			}
		}
	}
}

func TestPerfectEstimate(t *testing.T) {
	for mode, name := range []string{"osu", "taiko", "catch", "mania"} {
		raw, err := os.ReadFile(filepath.Join("testdata", "maps", name, "diffcalc-test.osu"))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range []mods.Mods{mods.PF, mods.SD | mods.PF} {
			perfect, err := EstimateFC(raw, mode, m, 100)
			if err != nil {
				t.Fatal(err)
			}
			got, err := EstimateFC(raw, mode, m, 98.5)
			if err != nil || got.Accuracy != 100 || got.Total != perfect.Total {
				t.Errorf("%s +%d: got %v%% %vpp, want 100%% %vpp: %v", name, m, got.Accuracy, got.Total, perfect.Total, err)
			}
		}
	}
}

func TestMaxComboEstimates(t *testing.T) {
	raw, err := os.ReadFile("testdata/maps/osu/repeat-slider.osu")
	if err != nil {
		t.Fatal(err)
	}
	slider, err := EstimateFC(raw, ModeOsu, 0, 33.33)
	if err != nil || slider.Accuracy != 100 || slider.Difficulty.MaxCombo != 36 {
		t.Fatalf("repeat slider: %+v %v", slider, err)
	}
	// One circle can lose accuracy, but the slider must remain a 300.
	mixed := append(raw, []byte("\n128,128,5000,1,0,0:0:0:0:\n")...)
	for _, tc := range []struct {
		mods         mods.Mods
		target, want float64
	}{
		{0, 33.33, 100 * 7.0 / 12},
		{mods.SD, 66.67, 100 * 8.0 / 12},
		{mods.SD | mods.PF, 66.67, 100},
	} {
		got, err := EstimateFC(mixed, ModeOsu, tc.mods, tc.target)
		if err != nil || got.Accuracy != tc.want || got.Difficulty.MaxCombo != 37 {
			t.Errorf("%+v: got %+v %v", tc, got, err)
		}
	}
}

func TestSpinnerEstimates(t *testing.T) {
	for _, tc := range []struct {
		duration int
		m        mods.Mods
		want     float64
	}{
		{50, 0, 100}, {450, 0, 100.0 / 3}, {1000, 0, 100.0 / 6}, {1000, mods.SO, 100}, {450, mods.EZ, 100},
	} {
		raw := fmt.Appendf(nil, "osu file format v14\n[Difficulty]\nOverallDifficulty:5\n[HitObjects]\n256,192,1000,8,0,%d,0:0:0:0:\n", 1000+tc.duration)
		got, err := EstimateFC(raw, ModeOsu, tc.m, 17)
		if err != nil || got.Accuracy != tc.want {
			t.Errorf("%+v: got %v%% %v", tc, got.Accuracy, err)
		}
	}
}
