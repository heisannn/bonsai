package officialosu

import (
	"slices"
	"testing"
)

func TestModConversion(t *testing.T) {
	for _, tc := range []struct {
		mods     int32
		acronyms []string
	}{
		{0, []string{"NM"}},
		{8 | 64, []string{"HD", "DT"}},
		{8 | 64 | 512, []string{"HD", "NC"}},
		{32 | 16384, []string{"PF"}},
		{1 << 15, []string{"4K"}},
		{1<<29 | 1<<30, []string{"V2", "MR"}},
	} {
		if got := ModsToAcronyms(tc.mods); !slices.Equal(got, tc.acronyms) {
			t.Errorf("ModsToAcronyms(%d) = %v, want %v", tc.mods, got, tc.acronyms)
		}
		if tc.mods != 0 {
			if got := AcronymsToMods(tc.acronyms); got != tc.mods {
				t.Errorf("AcronymsToMods(%v) = %d, want %d", tc.acronyms, got, tc.mods)
			}
		}
	}
	if got := AcronymsToMods([]string{"NM", "CL", "HD"}); got != 8 {
		t.Errorf("unknown acronyms: got %d, want 8", got)
	}
}
