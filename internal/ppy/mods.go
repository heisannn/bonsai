package ppy

type modDef struct {
	bit     int32
	acronym string
}

var legacyMods = []modDef{
	{1 << 0, "NF"}, {1 << 1, "EZ"}, {1 << 2, "TD"}, {1 << 3, "HD"}, {1 << 4, "HR"}, {1 << 5, "SD"},
	{1 << 6, "DT"}, {1 << 7, "RX"}, {1 << 8, "HT"}, {1 << 9, "NC"}, {1 << 10, "FL"}, {1 << 11, "AT"},
	{1 << 12, "SO"}, {1 << 13, "AP"}, {1 << 14, "PF"}, {1 << 15, "4K"}, {1 << 16, "5K"}, {1 << 17, "6K"},
	{1 << 18, "7K"}, {1 << 19, "8K"}, {1 << 20, "FI"}, {1 << 21, "RD"}, {1 << 22, "CN"}, {1 << 23, "TP"},
	{1 << 24, "9K"}, {1 << 25, "CP"}, {1 << 26, "1K"}, {1 << 27, "3K"}, {1 << 28, "2K"}, {1 << 29, "V2"},
	{1 << 30, "MR"},
}

const (
	modSuddenDeath int32 = 1 << 5
	modDoubleTime  int32 = 1 << 6
	modNightcore   int32 = 1 << 9
	modPerfect     int32 = 1 << 14
)

// ModsToAcronyms converts a stable bitmask to API v2 acronyms. Stable sets
// DT alongside NC and SD alongside PF; the API wants only the stronger mod.
func ModsToAcronyms(mods int32) []string {
	if mods == 0 {
		return []string{"NM"}
	}
	if mods&modNightcore != 0 {
		mods &^= modDoubleTime
	}
	if mods&modPerfect != 0 {
		mods &^= modSuddenDeath
	}
	var out []string
	for _, m := range legacyMods {
		if mods&m.bit != 0 {
			out = append(out, m.acronym)
		}
	}
	return out
}

// KnownAcronym reports whether a is NM or a stable mod's acronym.
func KnownAcronym(a string) bool {
	if a == "NM" {
		return true
	}
	for _, m := range legacyMods {
		if m.acronym == a {
			return true
		}
	}
	return false
}

// AcronymsToMods converts API v2 acronyms to a stable bitmask, restoring the
// implied DT and SD bits stable expects with NC and PF.
func AcronymsToMods(acronyms []string) int32 {
	var mods int32
	for _, a := range acronyms {
		for _, m := range legacyMods {
			if m.acronym == a {
				mods |= m.bit
				break
			}
		}
	}
	if mods&modNightcore != 0 {
		mods |= modDoubleTime
	}
	if mods&modPerfect != 0 {
		mods |= modSuddenDeath
	}
	return mods
}
