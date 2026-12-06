package mania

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
		NGeki int `json:"ngeki"`
		NKatu int `json:"nkatu"`
		NMiss int `json:"nmiss"`
	} `json:"score"`
	ExpectedDifficulty struct {
		StarRating *float64 `json:"star_rating"`
		MaxCombo   int      `json:"max_combo"`
	} `json:"expected_difficulty"`
	ExpectedPerformance struct {
		Total      *float64 `json:"total"`
		Attributes struct {
			Difficulty *float64 `json:"difficulty"`
		} `json:"attributes"`
	} `json:"expected_performance"`
}

const tolerance = 1e-7

func relErr(got, want float64) float64 {
	if math.IsNaN(got) && math.IsNaN(want) {
		return 0
	}
	d := math.Abs(got - want)
	if math.Abs(want) > 1 {
		d /= math.Abs(want)
	}
	return d
}

func TestGolden(t *testing.T) {
	raw, err := os.ReadFile("../testdata/golden/mania.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []goldenCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}

	maps := map[string]*beatmap.Beatmap{}
	maxErr, passed := 0.0, 0

	for _, tc := range cases {
		bm, ok := maps[tc.MapFile]
		if !ok {
			b, err := os.ReadFile(filepath.Join("../testdata", tc.MapFile))
			if err != nil {
				t.Fatal(err)
			}
			bm, err = beatmap.ParseBytes(b)
			if err != nil {
				t.Fatalf("%s: %v", tc.MapFile, err)
			}
			maps[tc.MapFile] = bm
		}

		m := mods.Mods(tc.Mods)
		if tc.Classic {
			m |= mods.Classic
		}

		ok = t.Run(tc.Name, func(t *testing.T) {
			d := CalculateDifficulty(bm, m)
			if d.MaxCombo != tc.ExpectedDifficulty.MaxCombo {
				t.Errorf("max combo = %d, want %d", d.MaxCombo, tc.ExpectedDifficulty.MaxCombo)
			}
			p := CalculatePerformance(bm, d, ScoreParams{
				Mods: m, MaxCombo: tc.Score.Combo,
				NGeki: tc.Score.NGeki, N300: tc.Score.N300, NKatu: tc.Score.NKatu,
				N100: tc.Score.N100, N50: tc.Score.N50, NMiss: tc.Score.NMiss,
			})
			for _, c := range []struct {
				name string
				got  float64
				want *float64
			}{
				{"star rating", d.StarRating, tc.ExpectedDifficulty.StarRating},
				{"total pp", p.Total, tc.ExpectedPerformance.Total},
				{"difficulty pp", p.Difficulty, tc.ExpectedPerformance.Attributes.Difficulty},
			} {
				want := math.NaN()
				if c.want != nil {
					want = *c.want
				}
				e := relErr(c.got, want)
				if math.IsNaN(e) || e > tolerance {
					t.Errorf("%s = %v, want %v (err %.3g)", c.name, c.got, want, e)
					continue
				}
				maxErr = max(maxErr, e)
			}
		})
		if ok {
			passed++
		}
	}
	t.Logf("%d/%d cases passed, max relative error %.3g", passed, len(cases), maxErr)
}
