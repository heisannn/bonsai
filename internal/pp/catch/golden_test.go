package catch

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/heisannn/bonsai/internal/pp/beatmap"
	"github.com/heisannn/bonsai/internal/pp/mods"
)

type goldenCase struct {
	Name    string `json:"name"`
	MapFile string `json:"map_file"`
	Mods    uint32 `json:"mods"`
	Classic bool   `json:"classic"`
	Score   struct {
		Combo int `json:"combo"`
		N300  int `json:"n300"`
		N100  int `json:"n100"`
		N50   int `json:"n50"`
		NKatu int `json:"nkatu"`
		NMiss int `json:"nmiss"`
	} `json:"score"`
	Difficulty struct {
		StarRating float64 `json:"star_rating"`
		MaxCombo   int     `json:"max_combo"`
	} `json:"expected_difficulty"`
	Performance struct {
		Total float64 `json:"total"`
	} `json:"expected_performance"`
}

const goldenTolerance = 1e-7

func relErr(got, want float64) float64 {
	d := math.Abs(got - want)
	if d == 0 {
		return 0
	}
	return d / math.Max(math.Abs(want), 1)
}

func TestGolden(t *testing.T) {
	data, err := os.ReadFile("../testdata/golden/catch.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []goldenCase
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("no golden cases")
	}

	maps := map[string]*beatmap.Beatmap{}
	var maxSR, maxPP float64
	passed := 0

	for _, c := range cases {
		bm, ok := maps[c.MapFile]
		if !ok {
			b, err := os.ReadFile(filepath.Join("../testdata", c.MapFile))
			if err != nil {
				t.Fatal(err)
			}
			if bm, err = beatmap.ParseBytes(b); err != nil {
				t.Fatalf("%s: %v", c.MapFile, err)
			}
			maps[c.MapFile] = bm
		}

		m := mods.Mods(c.Mods)
		if c.Classic {
			m |= mods.Classic
		}

		ok = t.Run(c.Name, func(t *testing.T) {
			attrs := CalculateDifficulty(bm, m)
			if attrs.MaxCombo != c.Difficulty.MaxCombo {
				t.Errorf("max combo = %d, want %d", attrs.MaxCombo, c.Difficulty.MaxCombo)
			}
			srErr := relErr(attrs.StarRating, c.Difficulty.StarRating)
			maxSR = math.Max(maxSR, srErr)
			if srErr > goldenTolerance {
				t.Errorf("star rating = %.17g, want %.17g (err %.3g)", attrs.StarRating, c.Difficulty.StarRating, srErr)
			}

			perf := CalculatePerformance(bm, attrs, ScoreParams{
				Mods:     m,
				MaxCombo: c.Score.Combo,
				N300:     c.Score.N300,
				N100:     c.Score.N100,
				N50:      c.Score.N50,
				NKatu:    c.Score.NKatu,
				NMiss:    c.Score.NMiss,
			})
			ppErr := relErr(perf.Total, c.Performance.Total)
			maxPP = math.Max(maxPP, ppErr)
			if ppErr > goldenTolerance {
				t.Errorf("pp = %.17g, want %.17g (err %.3g)", perf.Total, c.Performance.Total, ppErr)
			}
		})
		if ok {
			passed++
		}
	}

	t.Logf("passed %d/%d cases; max star rating error %.3g, max pp error %.3g", passed, len(cases), maxSR, maxPP)
}
