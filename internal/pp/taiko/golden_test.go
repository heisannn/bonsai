package taiko

import (
	"encoding/json"
	"math"
	"os"
	"testing"

	"github.com/heisannn/bonsai/internal/pp/beatmap"
	"github.com/heisannn/bonsai/internal/pp/mods"
)

const testdata = "../testdata/"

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
		NGeki int `json:"ngeki"`
		NKatu int `json:"nkatu"`
		NMiss int `json:"nmiss"`
	} `json:"score"`
	Difficulty struct {
		StarRating float64            `json:"star_rating"`
		MaxCombo   int                `json:"max_combo"`
		Attributes map[string]float64 `json:"attributes"`
	} `json:"expected_difficulty"`
	Performance struct {
		Total      float64             `json:"total"`
		Attributes map[string]*float64 `json:"attributes"`
	} `json:"expected_performance"`
}

const tolerance = 1e-7

func relErr(got, want float64) float64 {
	if got == want || (math.IsNaN(got) && math.IsNaN(want)) {
		return 0
	}
	return math.Abs(got-want) / math.Max(1, math.Abs(want))
}

func TestGolden(t *testing.T) {
	b, err := os.ReadFile(testdata + "golden/taiko.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []goldenCase
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("empty golden")
	}

	maps := map[string]*beatmap.Beatmap{}
	worst, worstName := 0.0, ""
	passed := 0

	for _, c := range cases {
		bm, ok := maps[c.MapFile]
		if !ok {
			raw, err := os.ReadFile(testdata + c.MapFile)
			if err != nil {
				t.Fatal(err)
			}
			if bm, err = beatmap.ParseBytes(raw); err != nil {
				t.Fatalf("%s: %v", c.MapFile, err)
			}
			maps[c.MapFile] = bm
		}

		ok = t.Run(c.Name, func(t *testing.T) {
			m := mods.Mods(c.Mods)
			if c.Classic {
				m |= mods.Classic
			}
			check := func(field string, got, want float64) {
				t.Helper()
				e := relErr(got, want)
				if e > worst {
					worst, worstName = e, c.Name+" "+field
				}
				if e > tolerance {
					t.Errorf("%s = %.17g, want %.17g (err %.3g)", field, got, want, e)
				}
			}

			d := CalculateDifficulty(bm, m)
			if d.MaxCombo != c.Difficulty.MaxCombo {
				t.Errorf("MaxCombo = %d, want %d", d.MaxCombo, c.Difficulty.MaxCombo)
			}
			check("StarRating", d.StarRating, c.Difficulty.StarRating)
			da := c.Difficulty.Attributes
			for field, got := range map[string]float64{
				"rhythm_difficulty":     d.RhythmDifficulty,
				"reading_difficulty":    d.ReadingDifficulty,
				"colour_difficulty":     d.ColourDifficulty,
				"stamina_difficulty":    d.StaminaDifficulty,
				"mechanical_difficulty": d.MechanicalDifficulty,
				"mono_stamina_factor":   d.MonoStaminaFactor,
				"stamina_top_strains":   d.StaminaTopStrains,
				"consistency_factor":    d.ConsistencyFactor,
			} {
				want, ok := da[field]
				if !ok {
					t.Fatalf("golden lacks %s", field)
				}
				check(field, got, want)
			}
			if len(da) != 8 {
				t.Errorf("golden has %d difficulty attributes, test checks 8", len(da))
			}

			s := c.Score
			p := CalculatePerformance(bm, d, ScoreParams{
				Mods: m, MaxCombo: s.Combo,
				N300: s.N300, N100: s.N100, N50: s.N50, NGeki: s.NGeki, NKatu: s.NKatu, NMiss: s.NMiss,
			})
			pa := c.Performance.Attributes
			check("Total", p.Total, c.Performance.Total)
			check("difficulty", p.Difficulty, *pa["difficulty"])
			check("accuracy", p.Accuracy, *pa["accuracy"])
			wantUR := pa["estimated_unstable_rate"]
			switch {
			case (wantUR == nil) != (p.EstimatedUnstableRate == nil):
				t.Errorf("EstimatedUnstableRate = %v, want %v", p.EstimatedUnstableRate, wantUR)
			case wantUR != nil:
				check("estimated_unstable_rate", *p.EstimatedUnstableRate, *wantUR)
			}
			if len(pa) != 3 {
				t.Errorf("golden has %d performance attributes, test checks 3", len(pa))
			}
		})
		if ok {
			passed++
		}
	}
	t.Logf("%d/%d cases passed; max relative error %.3g (%s)", passed, len(cases), worst, worstName)
}
