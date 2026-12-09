package webapi

import api "github.com/heisannn/bonsai/internal/api/web"

// modeEntry ties a (ruleset, variant) pair to the scores.mode / user_stats.mode
// value bonsai stores. rulesetID is osu!api's ruleset_id.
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

// toMode returns the stored mode for ruleset and variant; a nil variant is
// vanilla. ok is false for unknown pairs such as taiko autopilot.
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

// modeToRuleset returns the ruleset and osu!api ruleset_id of a stored mode.
// Unknown modes fall back to osu.
func modeToRuleset(mode int16) (api.Ruleset, int32) {
	for _, e := range modeTable {
		if e.mode == mode {
			return e.ruleset, e.rulesetID
		}
	}
	return api.Osu, 0
}

// isVanilla reports whether mode is one of the four non-relax, non-autopilot
// modes, the only ones synced from Bancho for impersonation users.
func isVanilla(mode int16) bool { return mode >= 0 && mode <= 3 }

// ordersByPP reports whether leaderboards in mode rank by pp (relax,
// autopilot) rather than score.
func ordersByPP(mode int16) bool { return mode >= 4 }
