// Package bot handles BonsaiBot commands independently of the chat transport.
package bot

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/heisannn/bonsai/internal/db/sqlc"
	"github.com/heisannn/bonsai/internal/osufile"
	"github.com/heisannn/bonsai/internal/ppy"
)

const Name = "BonsaiBot"

type Bot struct {
	DB                sqlc.Querier
	Files             osufile.Store
	OfficialAvailable bool
}

type Map struct {
	ID   int32
	MD5  string
	Mode uint8
	Mods int32
}

type Player struct {
	ID           int32
	StatsMode    int16
	Map          Map
	Impersonated bool
}

type command struct {
	usage string
	argc  int
	run   func(Bot, context.Context, Player, []string) (string, error)
}

var commands = map[string]command{
	"!leaderboard": {"!leaderboard toggle | status", 1, Bot.leaderboard},
	"!np":          {"!np", 0, Bot.nowPlaying},
	"!pp":          {"!pp 98.5%", 1, Bot.performance},
	"!rank":        {"!rank toggle | status", 1, Bot.rank},
	"!recent":      {"!recent", 0, Bot.recent},
	"!stats":       {"!stats", 0, Bot.stats},
}

const help = "Commands: !help, !leaderboard toggle, !leaderboard status, !np, !pp 98.5%, !rank toggle, !rank status, !recent, !stats"

func Recognizes(text string) bool {
	if !strings.HasPrefix(text, "!") {
		return false
	}
	name := strings.ToLower(strings.Fields(text)[0])
	_, ok := commands[name]
	return ok || name == "!help"
}

func (b Bot) Reply(ctx context.Context, p Player, text string) (string, error) {
	fields := strings.Fields(strings.ToLower(text))
	if len(fields) == 0 || fields[0] == "!help" {
		return help, nil
	}
	cmd, ok := commands[fields[0]]
	if !ok {
		return "Unknown command. " + help, nil
	}
	if len(fields)-1 != cmd.argc {
		return "Usage: " + cmd.usage, nil
	}
	return cmd.run(b, ctx, p, fields[1:])
}

func (b Bot) leaderboard(ctx context.Context, p Player, args []string) (string, error) {
	var hidden bool
	var err error
	switch args[0] {
	case "toggle":
		hidden, err = b.DB.ToggleOfficialLeaderboard(ctx, p.ID)
	case "status":
		var user sqlc.User
		user, err = b.DB.GetUserByID(ctx, p.ID)
		hidden = user.HideOfficialLeaderboard
	default:
		return "Usage: !leaderboard toggle | status", nil
	}
	if err != nil {
		return "", err
	}
	if hidden {
		return "Official leaderboard disabled. Showing bonsai scores only.", nil
	}
	if !b.OfficialAvailable {
		return "Official leaderboard enabled, but the server has no osu! API configured. Showing bonsai scores only.", nil
	}
	return "Official leaderboard enabled where available. Refresh the leaderboard to see changes.", nil
}

func (b Bot) rank(ctx context.Context, p Player, args []string) (string, error) {
	if args[0] != "toggle" && args[0] != "status" {
		return "Usage: !rank toggle | status", nil
	}
	if p.Impersonated {
		return "Bancho impersonation accounts always use Bancho ranking.", nil
	}
	var enabled bool
	var err error
	if args[0] == "toggle" {
		enabled, err = b.DB.ToggleBanchoRank(ctx, p.ID)
	} else {
		var user sqlc.User
		user, err = b.DB.GetUserByID(ctx, p.ID)
		enabled = user.UseBanchoRank
	}
	if err != nil {
		return "", err
	}
	if !enabled {
		return "Pseudo-Bancho ranking disabled. Showing bonsai ranking.", nil
	}
	if !b.OfficialAvailable {
		return "Pseudo-Bancho ranking enabled, but the server has no osu! API configured. Showing bonsai ranking.", nil
	}
	return "Pseudo-Bancho ranking enabled for vanilla modes (osu!/taiko/catch/mania).", nil
}

func (b Bot) stats(ctx context.Context, p Player, _ []string) (string, error) {
	st, err := b.DB.GetUserStats(ctx, sqlc.GetUserStatsParams{UserID: p.ID, Mode: p.StatsMode})
	if errors.Is(err, pgx.ErrNoRows) {
		return "No stats yet for this mode.", nil
	}
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s | %dpp | %.2f%% accuracy | %d plays | %dx max combo", modeName(p.StatsMode), st.Pp, st.Accuracy, st.Plays, st.MaxCombo), nil
}

func modeName(mode int16) string {
	name, _ := ppy.ModeName(mode % 4)
	switch mode / 4 {
	case 1:
		return name + " RX"
	case 2:
		return name + " AP"
	}
	return name
}

func (b Bot) recent(ctx context.Context, p Player, _ []string) (string, error) {
	row, err := b.DB.GetLatestPlay(ctx, sqlc.GetLatestPlayParams{UserID: p.ID, Mode: p.StatsMode})
	if errors.Is(err, pgx.ErrNoRows) {
		return "No recent scores for this mode.", nil
	}
	if err != nil {
		return "", err
	}
	title := "Beatmap unavailable"
	if row.BeatmapID > 0 {
		title = mapLink(row.BeatmapID, row.Artist, row.Title, row.Version)
	}
	sc := row.Score
	return fmt.Sprintf("%s +%s | %s | %.2f%% | %dx | %d misses | %.2fpp", title, strings.Join(ppy.ModsToAcronyms(sc.Mods), ""), sc.Grade, sc.Accuracy, sc.MaxCombo, sc.Nmiss, sc.Pp), nil
}

func mapLink(id int32, artist, title, version string) string {
	return fmt.Sprintf("[https://osu.ppy.sh/b/%d %s - %s] [%s]", id, artist, title, version)
}

const noMap = "No beatmap available. Play a submitted beatmap first."

func (b Bot) beatmap(ctx context.Context, m Map) (sqlc.Beatmap, error) {
	if m.MD5 != "" {
		return b.DB.GetBeatmapByMD5(ctx, m.MD5)
	}
	if m.ID > 0 {
		return b.DB.GetBeatmapByID(ctx, m.ID)
	}
	return sqlc.Beatmap{}, pgx.ErrNoRows
}

func (b Bot) nowPlaying(ctx context.Context, p Player, _ []string) (string, error) {
	bm, err := b.beatmap(ctx, p.Map)
	if errors.Is(err, pgx.ErrNoRows) {
		return noMap, nil
	}
	if err != nil {
		return "", err
	}
	set, err := b.DB.GetBeatmapset(ctx, bm.SetID)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s +%s | %s | %.1f BPM | %d:%02d", mapLink(bm.ID, set.Artist, set.Title, bm.Version), strings.Join(ppy.ModsToAcronyms(p.Map.Mods), ""), modeName(int16(p.Map.Mode)), bm.Bpm, bm.LengthSec/60, bm.LengthSec%60), nil
}
