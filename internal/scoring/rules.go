// Package scoring defines the server's eligibility rules for stable scores.
package scoring

import "github.com/heisannn/bonsai/internal/pp/mods"

const (
	Ranked   int16 = 2
	Approved int16 = 3
	Loved    int16 = 5
)

func HasLeaderboard(status int16) bool {
	return status == Ranked || status == Approved || status == Loved
}

// Relax and autopilot have their own pp-ordered modes.
func RankedMods(bits int32) bool {
	return !mods.Mods(uint32(bits)).HasAny(mods.AT | mods.CN | mods.TP | mods.V2 | mods.RD)
}
