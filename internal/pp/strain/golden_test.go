package strain

import (
	"encoding/json"
	"math"
	"os"
	"strconv"
	"testing"
)

const goldenDir = "../beatmap/testdata/golden/"

func load(t *testing.T, name string, v any) {
	t.Helper()
	b, err := os.ReadFile(goldenDir + name)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}

func bits(t *testing.T, s string) float64 {
	t.Helper()
	u, err := strconv.ParseUint(s, 0, 64)
	if err != nil {
		t.Fatalf("bad golden double %q", s)
	}
	return math.Float64frombits(u)
}

func same(a, b float64) bool {
	return math.Float64bits(a) == math.Float64bits(b) || (math.IsNaN(a) && math.IsNaN(b))
}

func TestGoldenDiffUtils(t *testing.T) {
	var rows []map[string]any
	load(t, "diffutils.json", &rows)
	if len(rows) == 0 {
		t.Fatal("empty golden")
	}
	for _, r := range rows {
		x := bits(t, r["x"].(string))
		got := map[string]float64{
			"erf":                    Erf(x),
			"erfc":                   Erfc(x),
			"erfInv":                 ErfInv(x),
			"erfcInv":                ErfcInv(x),
			"logistic":               Logistic(x, 0.88, 10, 1.1),
			"logisticExp":            LogisticExp(x, 2.5),
			"bell":                   BellCurve(x, 0.4, 1.7, 3),
			"smoothstep":             Smoothstep(x, -0.5, 1.5),
			"smootherstep":           Smootherstep(x, -0.5, 1.5),
			"smoothstepBell":         SmoothstepBellCurve(x, 0.3, 0.9),
			"smoothstepBellUnit":     SmoothstepBellCurveUnit(x),
			"reverseLerp":            ReverseLerp(x, -0.5, 1.5),
			"norm":                   Norm(1.5, x, 2, 3.5),
			"bpmToMs":                BPMToMilliseconds(float64(x*100)+180, 4),
			"bpmToMs2":               BPMToMilliseconds(float64(x*100)+180, 2),
			"msToBpm":                MillisecondsToBPM(float64(x*10)+75, 4),
			"msToBpm3":               MillisecondsToBPM(float64(x*10)+75, 3),
			"pow3":                   PowInt(x, 3),
			"pow7":                   PowInt(x, 7),
			"powD":                   Pow(math.Abs(x), 0.83),
			"difficultyRange":        difficultyRange(float64(x*3)+5, 1800, 1200, 450),
			"inverseDifficultyRange": inverseDifficultyRange(float64(x*300)+1200, 1800, 1200, 450),
		}
		for key, g := range got {
			if want := bits(t, r[key].(string)); !same(g, want) {
				t.Errorf("%s(%v) = %v (%#x), want %v (%#x)", key, x, g, math.Float64bits(g), want, math.Float64bits(want))
			}
		}
	}
}

func difficultyRange(difficulty, min, mid, max float64) float64 {
	switch {
	case difficulty > 5:
		return mid + float64((max-mid)*((difficulty-5)/5))
	case difficulty < 5:
		return mid + float64((mid-min)*((difficulty-5)/5))
	}
	return mid
}

func inverseDifficultyRange(v, d0, d5, d10 float64) float64 {
	if signum(v-d5) == signum(d10-d5) {
		return float64((v-d5)/(d10-d5)*5) + 5
	}
	return float64((v-d5)/(d5-d0)*5) + 5
}

type testObject struct{ DifficultyHitObject }

func strainOf(o *testObject) float64 {
	return 100.0/(o.DeltaTime+25) + float64(float64(o.Index%7)*0.3)
}

type goldenSkills struct {
	ClockRate string   `json:"clockRate"`
	Times     []string `json:"times"`
	Deltas    []string `json:"deltas"`
	Decay     struct {
		Value   string   `json:"value"`
		Count   string   `json:"count"`
		Peaks   []string `json:"peaks"`
		Objects []string `json:"objects"`
	} `json:"decay"`
	Strain struct {
		Value   string   `json:"value"`
		Count   string   `json:"count"`
		Peaks   []string `json:"peaks"`
		Objects []string `json:"objects"`
	} `json:"strain"`
	Harmonic struct {
		Value     string   `json:"value"`
		Count     string   `json:"count"`
		WeightSum string   `json:"weightSum"`
		Objects   []string `json:"objects"`
	} `json:"harmonic"`
	Variable struct {
		Count   string     `json:"count"`
		Peaks   [][]string `json:"peaks"`
		Objects []string   `json:"objects"`
	} `json:"variable"`
}

func TestGoldenSkills(t *testing.T) {
	var cases []goldenSkills
	load(t, "skills.json", &cases)
	if len(cases) == 0 {
		t.Fatal("empty golden")
	}
	for _, c := range cases {
		t.Run(c.ClockRate, func(t *testing.T) { checkSkills(t, &c) })
	}
}

func checkSkills(t *testing.T, c *goldenSkills) {
	objects := make([]*testObject, len(c.Times))
	for i := range objects {
		objects[i] = &testObject{DifficultyHitObject{
			Index:     i,
			StartTime: bits(t, c.Times[i]),
			DeltaTime: bits(t, c.Deltas[i]),
		}}
	}

	decay := NewStrainDecaySkill(1.7, 0.3, strainOf)

	var strainCurrent float64
	strainDecay := func(ms float64) float64 { return Pow(0.2, ms/1000) }
	strain := NewStrainSkill(
		func(o *testObject) float64 {
			strainCurrent = float64(strainCurrent * strainDecay(o.DeltaTime))
			strainCurrent += float64(strainOf(o) * 2.3)
			return strainCurrent
		},
		func(time float64, o *testObject) float64 {
			return strainCurrent * strainDecay(time-objects[o.Index-1].StartTime)
		})
	strain.DecayWeight = 0.94
	strain.SectionLength = 750

	harmonic := NewHarmonicSkill(func(o *testObject) float64 {
		if o.Index%5 == 0 {
			return 0
		}
		return strainOf(o)
	})
	harmonic.HarmonicScale = 20

	var variableCurrent float64
	variableDecay := func(ms float64) float64 { return Pow(0.15, ms/1000) }
	variable := NewVariableLengthStrainSkill(0.9, 400,
		func(o *testObject) float64 {
			variableCurrent = float64(variableCurrent * variableDecay(o.DeltaTime))
			variableCurrent += float64(strainOf(o) * 25)
			return variableCurrent
		},
		func(time float64, o *testObject) float64 {
			return variableCurrent * variableDecay(time-objects[o.Index-1].StartTime)
		})

	for _, o := range objects {
		decay.Process(o)
		strain.Process(o)
		harmonic.Process(o)
		variable.Process(o)
	}

	checkSeries(t, "decay objects", decay.ObjectDifficulties(), c.Decay.Objects)
	checkSeries(t, "decay peaks", decay.GetCurrentStrainPeaks(), c.Decay.Peaks)
	dv := decay.DifficultyValue()
	checkValue(t, "decay value", dv, c.Decay.Value)
	checkValue(t, "decay count", decay.CountTopWeightedStrains(dv), c.Decay.Count)

	checkSeries(t, "strain objects", strain.ObjectDifficulties(), c.Strain.Objects)
	checkSeries(t, "strain peaks", strain.GetCurrentStrainPeaks(), c.Strain.Peaks)
	sv := strain.DifficultyValue()
	checkValue(t, "strain value", sv, c.Strain.Value)
	checkValue(t, "strain count", strain.CountTopWeightedStrains(sv), c.Strain.Count)

	checkSeries(t, "harmonic objects", harmonic.ObjectDifficulties(), c.Harmonic.Objects)
	hv := harmonic.DifficultyValue()
	checkValue(t, "harmonic value", hv, c.Harmonic.Value)
	checkValue(t, "harmonic weight sum", harmonic.ObjectWeightSum, c.Harmonic.WeightSum)
	checkValue(t, "harmonic count", harmonic.CountTopWeightedObjectDifficulties(hv), c.Harmonic.Count)

	checkSeries(t, "variable objects", variable.ObjectDifficulties(), c.Variable.Objects)
	checkValue(t, "variable count", variable.CountTopWeightedStrains(1234.5), c.Variable.Count)
	peaks := variable.GetCurrentStrainPeaks()
	if len(peaks) != len(c.Variable.Peaks) {
		t.Fatalf("variable peaks: got %d want %d", len(peaks), len(c.Variable.Peaks))
	}
	for i, w := range c.Variable.Peaks {
		if !same(peaks[i].Value, bits(t, w[0])) || !same(peaks[i].SectionLength, bits(t, w[1])) {
			t.Fatalf("variable peak %d: got %+v want (%v, %v)", i, peaks[i], bits(t, w[0]), bits(t, w[1]))
		}
	}
	if again := variable.GetCurrentStrainPeaks(); len(again) != len(peaks) {
		t.Fatalf("GetCurrentStrainPeaks is not idempotent: %d then %d", len(peaks), len(again))
	}
}

func checkValue(t *testing.T, label string, got float64, want string) {
	t.Helper()
	if w := bits(t, want); !same(got, w) {
		t.Errorf("%s: got %v want %v", label, got, w)
	}
}

func checkSeries(t *testing.T, label string, got []float64, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: got %d values want %d", label, len(got), len(want))
	}
	for i, w := range want {
		if !same(got[i], bits(t, w)) {
			t.Fatalf("%s[%d]: got %v want %v", label, i, got[i], bits(t, w))
		}
	}
}
