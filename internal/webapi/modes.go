package webapi

import api "github.com/heisannn/bonsai/internal/api/web"

type modeEntry struct {
	ruleset   api.Ruleset
	variant   api.RulesetVariant
	mode      int16
	rulesetID int32
}

var modeTable = []modeEntry{
	{api.Osu, api.Vanilla, 0, 0},
	{api.Taiko, api.Vanilla, 1, 1},
	{api.Fruits, api.Vanilla, 2, 2},
	{api.Mania, api.Vanilla, 3, 3},
	{api.Osu, api.Relax, 4, 0},
	{api.Taiko, api.Relax, 5, 1},
	{api.Fruits, api.Relax, 6, 2},
	{api.Mania, api.Relax, 7, 3},
	{api.Osu, api.Autopilot, 8, 0},
}

func toMode(ruleset api.Ruleset, variant *api.RulesetVariant) (int16, bool) {
	v := api.Vanilla
	if variant != nil {
		v = *variant
	}
	for _, e := range modeTable {
		if e.ruleset == ruleset && e.variant == v {
			return e.mode, true
		}
	}
	return 0, false
}

func modeToRuleset(mode int16) (api.Ruleset, int32) {
	for _, e := range modeTable {
		if e.mode == mode {
			return e.ruleset, e.rulesetID
		}
	}
	return api.Osu, 0
}

func modeVariant(mode int16) (api.RulesetVariant, bool) {
	for _, e := range modeTable {
		if e.mode == mode {
			return e.variant, true
		}
	}
	return "", false
}

func isVanilla(mode int16) bool {
	v, ok := modeVariant(mode)
	return ok && v == api.Vanilla
}

// ordersByPP reports whether mode ranks by pp; vanilla modes rank by score.
func ordersByPP(mode int16) bool {
	v, ok := modeVariant(mode)
	return ok && v != api.Vanilla
}
