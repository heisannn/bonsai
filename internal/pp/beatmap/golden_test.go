package beatmap

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

type goldenMap struct {
	Error         string            `json:"error"`
	FormatVersion int               `json:"formatVersion"`
	Mode          int               `json:"mode"`
	StackLeniency uint32            `json:"stackLeniency"`
	SpecialStyle  bool              `json:"specialStyle"`
	Difficulty    map[string]any    `json:"difficulty"`
	Timing        [][]any           `json:"timing"`
	Difficulties  [][]any           `json:"difficultyPoints"`
	Effect        [][]any           `json:"effect"`
	Sample        [][]any           `json:"sample"`
	Breaks        [][]string        `json:"breaks"`
	Probes        [][]string        `json:"probes"`
	Objects       []goldenHitObject `json:"objects"`
}

type goldenHitObject struct {
	Kind        string        `json:"kind"`
	X           uint32        `json:"x"`
	Y           uint32        `json:"y"`
	Start       string        `json:"start"`
	End         string        `json:"end"`
	Type        int           `json:"type"`
	NewCombo    bool          `json:"newCombo"`
	ComboOffset int           `json:"comboOffset"`
	Samples     [][]any       `json:"samples"`
	Slider      *goldenSlider `json:"slider"`
}

type goldenSlider struct {
	ControlPoints [][]any    `json:"controlPoints"`
	Expected      *string    `json:"expectedDistance"`
	RepeatCount   int        `json:"repeatCount"`
	Velocity      string     `json:"velocity"`
	SVMultiplier  string     `json:"sliderVelocityMultiplier"`
	GenerateTicks bool       `json:"generateTicks"`
	NodeSamples   [][][]any  `json:"nodeSamples"`
	Path          goldenPath `json:"path"`
	Optimised     goldenPath `json:"optimisedPath"`
}

type goldenPath struct {
	Distance           string   `json:"distance"`
	CalculatedDistance string   `json:"calculatedDistance"`
	VertexCount        int      `json:"vertexCount"`
	VertexHash         string   `json:"vertexHash"`
	Positions          [][]any  `json:"positions"`
	SegmentEnds        []string `json:"segmentEnds"`
}

func bitsOf(t *testing.T, s string) float64 {
	t.Helper()
	u, err := strconv.ParseUint(s, 0, 64)
	if err != nil {
		t.Fatalf("bad golden double %q: %v", s, err)
	}
	return math.Float64frombits(u)
}

func sameF64(a, b float64) bool {
	return math.Float64bits(a) == math.Float64bits(b) || (math.IsNaN(a) && math.IsNaN(b))
}

func sameF32(a float32, bits uint32) bool {
	b := math.Float32frombits(bits)
	return math.Float32bits(a) == bits || (a != a && b != b)
}

func num(v any) float64 { return v.(float64) }

func loadGolden(t *testing.T, path string, v any) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

func TestGoldenMaps(t *testing.T) {
	files, _ := filepath.Glob("testdata/golden/*.json")
	n := 0
	for _, g := range files {
		name := strings.TrimSuffix(filepath.Base(g), ".json")
		osu := filepath.Join("testdata/maps", name+".osu")
		if _, err := os.Stat(osu); err != nil {
			continue // not a map golden
		}
		n++
		t.Run(name, func(t *testing.T) { checkGoldenMap(t, osu, g) })
	}
	if n == 0 {
		t.Fatal("no map goldens found; run testdata/goldengen/gen.sh")
	}
}

func TestGoldenSharedMaps(t *testing.T) {
	files, _ := filepath.Glob("testdata/golden/shared/*/*.json")
	for _, g := range files {
		rel, _ := filepath.Rel("testdata/golden/shared", g)
		osu := filepath.Join("../testdata/maps", strings.TrimSuffix(rel, ".json")+".osu")
		if _, err := os.Stat(osu); err != nil {
			t.Logf("skipping %s: %v", rel, err)
			continue
		}
		t.Run(rel, func(t *testing.T) { checkGoldenMap(t, osu, g) })
	}
}

func checkGoldenMap(t *testing.T, osuPath, goldenPath string) {
	var want goldenMap
	loadGolden(t, goldenPath, &want)

	raw, err := os.ReadFile(osuPath)
	if err != nil {
		t.Fatal(err)
	}
	bm, err := ParseBytes(raw)
	if want.Error != "" {
		if err == nil {
			t.Fatalf("osu! failed with %s, Go decoded successfully", want.Error)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}

	errs := 0
	fail := func(format string, args ...any) {
		t.Helper()
		if errs++; errs <= 20 {
			t.Errorf(format, args...)
		}
	}

	if bm.FormatVersion != want.FormatVersion || bm.Mode != want.Mode || bm.SpecialStyle != want.SpecialStyle {
		fail("header: got v%d mode %d special %v, want v%d mode %d special %v",
			bm.FormatVersion, bm.Mode, bm.SpecialStyle, want.FormatVersion, want.Mode, want.SpecialStyle)
	}
	if !sameF32(bm.StackLeniency, want.StackLeniency) {
		fail("stack leniency %v", bm.StackLeniency)
	}

	diff := bm.Difficulty
	for key, got := range map[string]float32{"hp": diff.HP, "cs": diff.CS, "od": diff.OD, "ar": diff.AR} {
		if !sameF32(got, uint32(num(want.Difficulty[key]))) {
			fail("difficulty %s: got %v want %v", key, got, math.Float32frombits(uint32(num(want.Difficulty[key]))))
		}
	}
	if !sameF64(diff.SliderMultiplier, bitsOf(t, want.Difficulty["sliderMultiplier"].(string))) ||
		!sameF64(diff.SliderTickRate, bitsOf(t, want.Difficulty["sliderTickRate"].(string))) {
		fail("slider multiplier/tick rate %v/%v", diff.SliderMultiplier, diff.SliderTickRate)
	}

	checkControlPoints(t, bm, &want, fail)

	if len(bm.Breaks) != len(want.Breaks) {
		fail("breaks: got %d want %d", len(bm.Breaks), len(want.Breaks))
	} else {
		for i, b := range want.Breaks {
			if !sameF64(bm.Breaks[i].StartTime, bitsOf(t, b[0])) || !sameF64(bm.Breaks[i].EndTime, bitsOf(t, b[1])) {
				fail("break %d: got %+v", i, bm.Breaks[i])
			}
		}
	}

	if len(bm.HitObjects) != len(want.Objects) {
		t.Fatalf("hit objects: got %d want %d", len(bm.HitObjects), len(want.Objects))
	}
	for i, w := range want.Objects {
		checkHitObject(t, i, &bm.HitObjects[i], &w, fail)
	}
}

func checkControlPoints(t *testing.T, bm *Beatmap, want *goldenMap, fail func(string, ...any)) {
	t.Helper()
	if len(bm.TimingPoints) != len(want.Timing) || len(bm.DifficultyPoints) != len(want.Difficulties) ||
		len(bm.EffectPoints) != len(want.Effect) || len(bm.SamplePoints) != len(want.Sample) {
		fail("control point counts: got %d/%d/%d/%d want %d/%d/%d/%d",
			len(bm.TimingPoints), len(bm.DifficultyPoints), len(bm.EffectPoints), len(bm.SamplePoints),
			len(want.Timing), len(want.Difficulties), len(want.Effect), len(want.Sample))
		return
	}
	for i, w := range want.Timing {
		g := bm.TimingPoints[i]
		if !sameF64(g.Time, bitsOf(t, w[0].(string))) || !sameF64(g.BeatLength, bitsOf(t, w[1].(string))) ||
			g.TimeSignature != int(num(w[2])) || g.OmitFirstBarLine != w[3].(bool) {
			fail("timing %d: got %+v want %v", i, g, w)
		}
	}
	for i, w := range want.Difficulties {
		g := bm.DifficultyPoints[i]
		if !sameF64(g.Time, bitsOf(t, w[0].(string))) || !sameF64(g.SliderVelocity, bitsOf(t, w[1].(string))) || g.GenerateTicks != w[2].(bool) {
			fail("difficulty point %d: got %+v want %v", i, g, w)
		}
	}
	for i, w := range want.Effect {
		g := bm.EffectPoints[i]
		if !sameF64(g.Time, bitsOf(t, w[0].(string))) || g.KiaiMode != w[1].(bool) || !sameF64(g.ScrollSpeed, bitsOf(t, w[2].(string))) {
			fail("effect point %d: got %+v want %v", i, g, w)
		}
	}
	for i, w := range want.Sample {
		g := bm.SamplePoints[i]
		if !sameF64(g.Time, bitsOf(t, w[0].(string))) || g.SampleBank != w[1].(string) ||
			g.SampleVolume != int(num(w[2])) || g.CustomSampleBank != int(num(w[3])) {
			fail("sample point %d: got %+v want %v", i, g, w)
		}
	}
	for _, p := range want.Probes {
		at := bitsOf(t, p[0])
		got := []float64{bm.TimingPointAt(at).Time, bm.DifficultyPointAt(at).Time, bm.EffectPointAt(at).Time, bm.SamplePointAt(at).Time}
		for k, g := range got {
			if !sameF64(g, bitsOf(t, p[k+1])) {
				fail("probe %v kind %d: got point at %v want %v", at, k, g, bitsOf(t, p[k+1]))
			}
		}
	}
}

var kindNames = map[string]HitObjectType{
	"ConvertHitCircle": TypeCircle, "ConvertSlider": TypeSlider, "ConvertSpinner": TypeSpinner, "ConvertHold": TypeHold,
}

func checkHitObject(t *testing.T, i int, h *HitObject, w *goldenHitObject, fail func(string, ...any)) {
	t.Helper()
	if h.kind != kindNames[w.Kind] {
		fail("object %d: kind %v want %s", i, h.kind, w.Kind)
		return
	}
	if !sameF32(h.Position.X, w.X) || !sameF32(h.Position.Y, w.Y) {
		fail("object %d: position %v want (%v, %v)", i, h.Position, math.Float32frombits(w.X), math.Float32frombits(w.Y))
	}
	if !sameF64(h.StartTime, bitsOf(t, w.Start)) || !sameF64(h.EndTime, bitsOf(t, w.End)) {
		fail("object %d: time %v-%v want %v-%v", i, h.StartTime, h.EndTime, bitsOf(t, w.Start), bitsOf(t, w.End))
	}
	if int(h.Type) != w.Type || h.NewCombo != w.NewCombo || h.ComboOffset != w.ComboOffset {
		fail("object %d: type %d combo %v/%d want %d %v/%d", i, h.Type, h.NewCombo, h.ComboOffset, w.Type, w.NewCombo, w.ComboOffset)
	}
	checkSamples(fmt.Sprintf("object %d samples", i), h.Samples, w.Samples, fail)

	if w.Slider == nil {
		if h.Slider != nil {
			fail("object %d: unexpected slider", i)
		}
		return
	}
	s := h.Slider
	ws := w.Slider
	if s.RepeatCount != ws.RepeatCount || s.GenerateTicks != ws.GenerateTicks ||
		!sameF64(s.Velocity, bitsOf(t, ws.Velocity)) || !sameF64(s.SliderVelocityMultiplier, bitsOf(t, ws.SVMultiplier)) {
		fail("object %d slider: repeats %d ticks %v velocity %v sv %v; want %d %v %v %v", i,
			s.RepeatCount, s.GenerateTicks, s.Velocity, s.SliderVelocityMultiplier,
			ws.RepeatCount, ws.GenerateTicks, bitsOf(t, ws.Velocity), bitsOf(t, ws.SVMultiplier))
	}
	if (s.Path.ExpectedDistance == nil) != (ws.Expected == nil) ||
		(ws.Expected != nil && !sameF64(*s.Path.ExpectedDistance, bitsOf(t, *ws.Expected))) {
		fail("object %d slider: expected distance mismatch", i)
	}
	if len(s.Path.ControlPoints) != len(ws.ControlPoints) {
		fail("object %d slider: %d control points want %d", i, len(s.Path.ControlPoints), len(ws.ControlPoints))
	} else {
		for k, cp := range ws.ControlPoints {
			got := s.Path.ControlPoints[k]
			wantType, _ := cp[2].(string)
			if !sameF32(got.Position.X, uint32(num(cp[0]))) || !sameF32(got.Position.Y, uint32(num(cp[1]))) || pathTypeName(got.Type) != wantType {
				fail("object %d control point %d: got %v %q want %v", i, k, got.Position, pathTypeName(got.Type), cp)
			}
		}
	}
	if len(s.NodeSamples) != len(ws.NodeSamples) {
		fail("object %d slider: %d node samples want %d", i, len(s.NodeSamples), len(ws.NodeSamples))
	} else {
		for k := range ws.NodeSamples {
			checkSamples(fmt.Sprintf("object %d node %d", i, k), s.NodeSamples[k], ws.NodeSamples[k], fail)
		}
	}

	checkPath(t, fmt.Sprintf("object %d path", i), s.Path, &ws.Path, fail)
	checkPath(t, fmt.Sprintf("object %d optimised path", i), s.Path.WithOptimiseCatmull(true), &ws.Optimised, fail)
}

func vertexHash(vertices []Vec2) string {
	h := fnv.New64a()
	var buf [4]byte
	for _, v := range vertices {
		for _, f := range []float32{v.X, v.Y} {
			binary.LittleEndian.PutUint32(buf[:], math.Float32bits(f))
			h.Write(buf[:])
		}
	}
	return fmt.Sprintf("0x%016x", h.Sum64())
}

func pathTypeName(t *PathType) string {
	if t == nil {
		return ""
	}
	switch t.Type {
	case Catmull:
		return "C"
	case Linear:
		return "L"
	case PerfectCurve:
		return "P"
	}
	if t.Degree > 0 {
		return "B" + strconv.Itoa(t.Degree)
	}
	return "B"
}

func checkSamples(label string, got []Sample, want [][]any, fail func(string, ...any)) {
	if len(got) != len(want) {
		fail("%s: got %d samples want %d", label, len(got), len(want))
		return
	}
	for i, w := range want {
		g := got[i]
		filename, _ := w[6].(string)
		if g.Name != w[0].(string) || g.Bank != w[1].(string) || g.Volume != int(num(w[2])) || g.EditorAutoBank != w[3].(bool) ||
			g.CustomSampleBank != int(num(w[4])) || g.IsLayered != w[5].(bool) || g.Filename != filename {
			fail("%s[%d]: got %+v want %v", label, i, g, w)
		}
	}
}

func checkPath(t *testing.T, label string, p *SliderPath, w *goldenPath, fail func(string, ...any)) {
	t.Helper()
	if !sameF64(p.Distance(), bitsOf(t, w.Distance)) || !sameF64(p.CalculatedDistance(), bitsOf(t, w.CalculatedDistance)) {
		fail("%s: distance %v (calculated %v) want %v (%v)", label, p.Distance(), p.CalculatedDistance(),
			bitsOf(t, w.Distance), bitsOf(t, w.CalculatedDistance))
	}
	verts := p.CalculatedPath()
	if len(verts) != w.VertexCount || vertexHash(verts) != w.VertexHash {
		fail("%s: %d vertices (hash %s) want %d (%s)", label, len(verts), vertexHash(verts), w.VertexCount, w.VertexHash)
	}
	for _, pos := range w.Positions {
		progress := bitsOf(t, pos[0].(string))
		got := p.PositionAt(progress)
		if !sameF32(got.X, uint32(num(pos[1]))) || !sameF32(got.Y, uint32(num(pos[2]))) {
			fail("%s: PositionAt(%v) %v want (%v, %v)", label, progress, got,
				math.Float32frombits(uint32(num(pos[1]))), math.Float32frombits(uint32(num(pos[2]))))
		}
	}
	ends := p.SegmentEnds()
	if len(ends) != len(w.SegmentEnds) {
		fail("%s: %d segment ends want %d", label, len(ends), len(w.SegmentEnds))
	} else {
		for k, e := range w.SegmentEnds {
			if !sameF64(ends[k], bitsOf(t, e)) {
				fail("%s: segment end %d %v want %v", label, k, ends[k], bitsOf(t, e))
			}
		}
	}
}

func TestGoldenLegacyRandom(t *testing.T) {
	var seeds []struct {
		Seed int32   `json:"seed"`
		Ops  [][]any `json:"ops"`
	}
	loadGolden(t, "testdata/golden/legacy-random.json", &seeds)
	if len(seeds) == 0 {
		t.Fatal("empty golden")
	}
	for _, s := range seeds {
		r := NewLegacyRandom(s.Seed)
		for i, op := range s.Ops {
			var got, want any
			switch op[0].(string) {
			case "uint":
				got, want = float64(r.NextUInt()), num(op[1])
			case "next":
				got, want = float64(r.Next()), num(op[1])
			case "double":
				got, want = math.Float64bits(r.NextDouble()), math.Float64bits(bitsOf(t, op[1].(string)))
			case "upper":
				got, want = float64(r.NextN(1000)), num(op[1])
			case "range":
				got, want = float64(r.NextRange(-50, 70)), num(op[1])
			case "rangeF":
				got, want = float64(r.NextRangeF(0.5, 7.25)), num(op[1])
			case "bool":
				got, want = r.NextBool(), op[1].(bool)
			}
			if got != want {
				t.Fatalf("seed %d op %d (%s): got %v want %v", s.Seed, i, op[0], got, want)
			}
		}
	}
}
