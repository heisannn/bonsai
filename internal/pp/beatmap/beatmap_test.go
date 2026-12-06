package beatmap

import (
	"os"
	"testing"
)

func parseMap(t *testing.T, name string) *Beatmap {
	t.Helper()
	f, err := os.Open("testdata/maps/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b, err := Parse(f)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return b
}

func TestRenatus(t *testing.T) {
	b := parseMap(t, "renatus.osu")
	if b.FormatVersion != 14 || b.Mode != ModeOsu || b.StackLeniency != 0.7 {
		t.Errorf("general: version %d mode %d stack %v", b.FormatVersion, b.Mode, b.StackLeniency)
	}
	d := b.Difficulty
	if d.HP != 6.5 || d.CS != 4 || d.OD != 8 || d.AR != 9 || d.SliderMultiplier != 1.8 || d.SliderTickRate != 2 {
		t.Errorf("difficulty: %+v", d)
	}
	if len(b.Breaks) != 1 || b.Breaks[0].StartTime != 122474 || b.Breaks[0].EndTime != 140135 {
		t.Errorf("breaks: %+v", b.Breaks)
	}
	if n := [4]int{len(b.TimingPoints), len(b.DifficultyPoints), len(b.SamplePoints), len(b.EffectPoints)}; n != [4]int{4, 5, 34, 8} {
		t.Errorf("control point counts %v want [4 5 34 8]", n)
	}
	if tp := b.TimingPointAt(0); tp.Time != 956 || tp.BeatLength != 329.67032967033 || tp.TimeSignature != 4 {
		t.Errorf("TimingPointAt(0) = %+v", tp)
	}
	if tp := b.TimingPointAt(48428); tp.Time != 956 {
		t.Errorf("TimingPointAt(48428) = %+v", tp)
	}
	if tp := b.TimingPointAt(119637); tp.Time != 119637 || tp.BeatLength != 659.340659340659 {
		t.Errorf("TimingPointAt(119637) = %+v", tp)
	}
	if dp := b.DifficultyPointAt(0); dp.Time != 0 || dp.SliderVelocity != 1 {
		t.Errorf("DifficultyPointAt(0) = %+v", dp)
	}
	if dp := b.DifficultyPointAt(48428); dp.Time != 0 || dp.SliderVelocity != 1 {
		t.Errorf("DifficultyPointAt(48428) = %+v", dp)
	}
	if dp := b.DifficultyPointAt(116999); dp.Time != 116999 || dp.SliderVelocity < 0.7499 || dp.SliderVelocity > 0.7501 {
		t.Errorf("DifficultyPointAt(116999) = %+v", dp)
	}
	if ep := b.EffectPointAt(53703); !ep.KiaiMode {
		t.Errorf("EffectPointAt(53703) should be kiai")
	}
	if ep := b.EffectPointAt(116637); ep.KiaiMode {
		t.Errorf("EffectPointAt(116637) should not be kiai")
	}

	ho := b.HitObjects
	if !ho[0].IsSlider() || ho[0].StartTime != 956 || ho[0].Position != (Vec2{192, 168}) {
		t.Errorf("object 0: %+v", ho[0])
	}
	if !ho[1].IsCircle() || ho[1].StartTime != 1285 || ho[1].Position != (Vec2{304, 56}) {
		t.Errorf("object 1: %+v", ho[1])
	}
	if !ho[0].NewCombo {
		t.Error("first object should start a combo")
	}
}

func TestNaNControlPoints(t *testing.T) {
	b := parseMap(t, "nan-control-points.osu")
	if len(b.TimingPoints) != 1 || len(b.DifficultyPoints) != 2 {
		t.Fatalf("counts %d %d", len(b.TimingPoints), len(b.DifficultyPoints))
	}
	if b.TimingPointAt(1000).BeatLength != 500 {
		t.Error("beat length")
	}
	if d := b.DifficultyPointAt(2000); d.SliderVelocity != 1 || d.GenerateTicks {
		t.Errorf("DifficultyPointAt(2000) = %+v", d)
	}
	if d := b.DifficultyPointAt(3000); d.SliderVelocity != 1 || !d.GenerateTicks {
		t.Errorf("DifficultyPointAt(3000) = %+v", d)
	}
}

func TestDifficultyMultiplier(t *testing.T) {
	b := parseMap(t, "controlpoint-difficulty-multiplier.osu")
	for at, want := range map[float64]float64{5: 1, 1000: 10, 2000: 1.8518518518518519, 3000: 0.5} {
		if got := b.DifficultyPointAt(at).SliderVelocity; got != want {
			t.Errorf("SV at %v = %v want %v", at, got, want)
		}
	}
}

func TestApproachRate(t *testing.T) {
	for name, want := range map[string][2]float32{
		"undefined-approach-rate.osu":                 {1, 1},
		"approach-rate-before-overall-difficulty.osu": {9, 1},
		"approach-rate-after-overall-difficulty.osu":  {9, 1},
	} {
		d := parseMap(t, name).Difficulty
		if d.AR != want[0] || d.OD != want[1] {
			t.Errorf("%s: AR %v OD %v want %v", name, d.AR, d.OD, want)
		}
	}
}

func TestDifficultyClamps(t *testing.T) {
	d := parseMap(t, "out-of-range-difficulties.osu").Difficulty
	if d.HP != 10 || d.CS != 10 || d.OD != 10 || d.AR != 10 || d.SliderMultiplier != 3.6 || d.SliderTickRate != 8 {
		t.Errorf("clamped: %+v", d)
	}
	if cs := parseMap(t, "out-of-range-difficulties-mania.osu").Difficulty.CS; cs != 14 {
		t.Errorf("mania CS = %v want 14", cs)
	}
}

func TestCoordinates(t *testing.T) {
	if p := parseMap(t, "hitobject-coordinates-legacy.osu").HitObjects[0].Position; p != (Vec2{256, 256}) {
		t.Errorf("legacy coordinates truncate: %v", p)
	}
	if p := parseMap(t, "hitobject-coordinates-lazer.osu").HitObjects[0].Position; p != (Vec2{256.99853, 256.001}) {
		t.Errorf("lazer coordinates keep precision: %v", p)
	}
}

func TestAdjacentCatmullMerged(t *testing.T) {
	cps := parseMap(t, "adjacent-catmull-segments.osu").HitObjects[0].Slider.Path.ControlPoints
	if len(cps) != 6 {
		t.Fatalf("got %d control points want 6", len(cps))
	}
	typed := 0
	for _, c := range cps {
		if c.Type != nil {
			typed++
			if *c.Type != PathCatmull {
				t.Errorf("type %+v", *c.Type)
			}
		}
	}
	if typed != 1 {
		t.Errorf("typed points %d want 1", typed)
	}
}

func TestHeaders(t *testing.T) {
	for _, name := range []string{"corrupted-header.osu", "missing-header.osu", "empty-lines-at-start.osu", "empty-line-instead-of-header.osu", "no-empty-line-after-header.osu"} {
		parseMap(t, name)
	}
	if _, err := ParseBytes(nil); err == nil {
		t.Error("empty input should fail")
	}
	if _, err := ParseBytes([]byte("\xef\xbb\xbf\n\n")); err == nil {
		t.Error("blank input should fail")
	}
}

func TestSliderVelocityAndEnd(t *testing.T) {
	b := parseMap(t, "renatus.osu")
	s := b.HitObjects[0]
	want := 100 * 1.8 * 1 / 329.67032967033
	if diff := s.Slider.Velocity - want; diff > 1e-12 || diff < -1e-12 {
		t.Errorf("velocity %v want %v", s.Slider.Velocity, want)
	}
	if s.EndTime <= s.StartTime || s.Duration() != s.EndTime-s.StartTime {
		t.Errorf("end time %v start %v", s.EndTime, s.StartTime)
	}
	if s.Slider.SpanCount() != s.Slider.RepeatCount+1 {
		t.Error("span count")
	}
}

func TestVec2(t *testing.T) {
	a, b := Vec2{3, 4}, Vec2{1, 1}
	if a.Len() != 5 || a.LenSq() != 25 || a.Add(b) != (Vec2{4, 5}) || a.Sub(b) != (Vec2{2, 3}) || a.Dot(b) != 7 {
		t.Error("basic ops")
	}
	if a.Normalized() != (Vec2{0.6, 0.8}) || a.Dist(b) != (Vec2{2, 3}).Len() {
		t.Error("normalize/dist")
	}
	if saturatingInt(1e300) != 2147483647 || saturatingInt(-1e300) != -2147483648 || saturatingInt(nan()) != 0 || saturatingInt(-2.7) != -2 {
		t.Error("saturatingInt")
	}
}

func nan() float64 { var z float64; return z / z }
