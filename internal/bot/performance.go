package bot

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/heisannn/bonsai/internal/pp"
	"github.com/heisannn/bonsai/internal/pp/mods"
	"github.com/heisannn/bonsai/internal/ppy"
	"github.com/heisannn/bonsai/internal/scoring"
)

func (b Bot) performance(ctx context.Context, p Player, args []string) (string, error) {
	const usage = "Usage: !pp 98.5% (accuracy above 0 and up to 100)"

	acc, err := strconv.ParseFloat(strings.TrimSuffix(args[0], "%"), 64)
	if err != nil || !(acc > 0 && acc <= 100) {
		return usage, nil
	}
	bm, err := b.beatmap(ctx, p.Map)
	if errors.Is(err, pgx.ErrNoRows) {
		return noMap, nil
	}
	if err != nil {
		return "", err
	}
	if !scoring.HasLeaderboard(bm.Status) || !scoring.RankedMods(p.Map.Mods) {
		return "0pp: this beatmap or mod combination does not award pp.", nil
	}
	raw, err := b.Files.Read(ctx, bm)
	if err != nil {
		return "Couldn't load this beatmap for pp calculation.", err
	}
	m := mods.Mods(uint32(p.Map.Mods))
	result, err := pp.EstimateFC(raw, int(p.Map.Mode), m, acc)
	if errors.Is(err, pp.ErrImpossibleFC) {
		return "That accuracy isn't possible for a full combo on this map.", nil
	}
	if err != nil {
		return "Couldn't calculate pp for this map and mode.", err
	}
	prefix := ""
	switch {
	case m.Has(mods.PF) && acc < 100:
		prefix = "Perfect requires 100% accuracy. "
	case fmt.Sprintf("%.2f", result.Accuracy) != fmt.Sprintf("%.2f", acc):
		prefix = fmt.Sprintf("Closest to %.2f%% at max combo: ", acc)
	}
	return fmt.Sprintf("%s[https://osu.ppy.sh/b/%d %s] +%s | %.2f★ | %.2f%% FC estimate: %.2fpp", prefix, bm.ID, bm.Version, strings.Join(ppy.ModsToAcronyms(p.Map.Mods), ""), result.Difficulty.StarRating, result.Accuracy, result.Total), nil
}
