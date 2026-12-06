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
