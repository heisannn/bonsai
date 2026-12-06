package strain

import (
	"math"
	"testing"
)

func TestGoldenLibm(t *testing.T) {
	var g struct {
		Unary [][4]string `json:"unary"`
		Pow   [][3]string `json:"pow"`
	}
	load(t, "libm.json", &g)
	if len(g.Unary) == 0 || len(g.Pow) == 0 {
		t.Fatal("empty golden")
	}
	fails := 0
	check := func(name string, in []float64, got, want float64) {
		if !same(got, want) {
			fails++
			if fails <= 20 {
				t.Errorf("%s%v = %v (%#x), want %v (%#x)", name, in, got, math.Float64bits(got), want, math.Float64bits(want))
			}
		}
	}
	for _, r := range g.Unary {
		x := bits(t, r[0])
		check("Exp", []float64{x}, Exp(x), bits(t, r[1]))
		check("Log", []float64{x}, Log(x), bits(t, r[2]))
		check("Log10", []float64{x}, Log10(x), bits(t, r[3]))
	}
	for _, r := range g.Pow {
		x, y := bits(t, r[0]), bits(t, r[1])
		check("Pow", []float64{x, y}, Pow(x, y), bits(t, r[2]))
	}
	if fails > 0 {
		t.Errorf("%d mismatches", fails)
	}
}
