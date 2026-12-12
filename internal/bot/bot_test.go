package bot

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/heisannn/bonsai/internal/db/sqlc"
	"github.com/heisannn/bonsai/internal/osufile"
	"github.com/heisannn/bonsai/internal/pp/mods"
)

type fakeDB struct {
	sqlc.Querier
	recent sqlc.GetLatestPlayParams
	status int16
}

func (f *fakeDB) GetBeatmapByID(_ context.Context, id int32) (sqlc.Beatmap, error) {
	return sqlc.Beatmap{ID: id, Status: f.status, Version: "Expert", Bpm: 180, LengthSec: 129}, nil
}
func (f *fakeDB) GetBeatmapset(context.Context, int32) (sqlc.Beatmapset, error) {
	return sqlc.Beatmapset{Artist: "Artist", Title: "Song"}, nil
}
func (f *fakeDB) GetLatestPlay(_ context.Context, p sqlc.GetLatestPlayParams) (sqlc.GetLatestPlayRow, error) {
	f.recent = p
	return sqlc.GetLatestPlayRow{Score: sqlc.Score{Grade: "A", Accuracy: 96.75, Pp: 123.45}}, nil
}
func TestMapCommands(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "osu"), 0755); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../pp/testdata/maps/osu/diffcalc-test.osu")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "osu", "77.osu"), raw, 0644); err != nil {
		t.Fatal(err)
	}
	db := &fakeDB{status: 2}
	b := Bot{DB: db, Files: osufile.Store{DataDir: dir}}
	p := Player{ID: 123, Map: Map{ID: 77, Mods: 8}, StatsMode: 4}
	for cmd, want := range map[string]string{"!np": "Artist - Song] [Expert] +HD", "!pp 98.5%": "98.39% FC estimate:", "!recent": "Beatmap unavailable +NM | A | 96.75%", "!pp 101%": "Usage:"} {
		reply, err := b.Reply(t.Context(), p, cmd)
		if err != nil || !strings.Contains(reply, want) {
			t.Errorf("%s: %s, %v", cmd, reply, err)
		}
	}
	db.status = 0
	reply, err := b.Reply(t.Context(), p, "!pp 98.5%")
	if err != nil || !strings.Contains(reply, "98.39% FC estimate:") || strings.HasSuffix(reply, " 0.00pp") {
		t.Errorf("unranked beatmap: %q, %v", reply, err)
	}
	if db.recent != (sqlc.GetLatestPlayParams{UserID: 123, Mode: 4}) {
		t.Fatalf("recent: %+v", db.recent)
	}
}

func TestUnrankedModsPP(t *testing.T) {
	db := &fakeDB{status: 2}
	b := Bot{DB: db}
	p := Player{Map: Map{ID: 77}}
	for _, mod := range []mods.Mods{mods.AT, mods.CN, mods.TP, mods.V2, mods.RD} {
		p.Map.Mods = int32(mod)
		text, err := b.Reply(t.Context(), p, "!pp 98.5%")
		if err != nil || !strings.HasPrefix(text, "0pp:") {
			t.Errorf("status %d mods %d: %q %v", db.status, mod, text, err)
		}
	}
}

func TestMaxComboReplies(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "osu"), 0755); err != nil {
		t.Fatal(err)
	}
	b := Bot{DB: &fakeDB{status: 2}, Files: osufile.Store{DataDir: dir}}
	for _, tc := range []struct {
		file      string
		m         mods.Mods
		cmd, want string
	}{
		{"diffcalc-test", mods.PF | mods.SD, "!pp 98.5%", "Perfect requires 100% accuracy."},
		{"diffcalc-test", mods.PF, "!pp 100%", "100.00% FC estimate:"},
		{"repeat-slider", 0, "!pp 33.33%", "Closest to 33.33% at max combo:"},
	} {
		raw, err := os.ReadFile("../pp/testdata/maps/osu/" + tc.file + ".osu")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "osu", "77.osu"), raw, 0644); err != nil {
			t.Fatal(err)
		}
		reply, err := b.Reply(t.Context(), Player{Map: Map{ID: 77, Mods: int32(tc.m)}}, tc.cmd)
		if err != nil || !strings.Contains(reply, tc.want) || !strings.Contains(reply, "100.00% FC estimate:") {
			t.Errorf("%+v: %q %v", tc, reply, err)
		}
	}
}

type rankDB struct {
	sqlc.Querier
	enabled bool
	toggles int
}

func (f *rankDB) ToggleBanchoRank(context.Context, int32) (bool, error) {
	f.toggles++
	f.enabled = !f.enabled
	return f.enabled, nil
}

func (f *rankDB) GetUserByID(_ context.Context, id int32) (sqlc.User, error) {
	return sqlc.User{ID: id, UseBanchoRank: f.enabled}, nil
}

func TestRankCommand(t *testing.T) {
	db := &rankDB{}
	b := Bot{DB: db, OfficialAvailable: true}
	p := Player{ID: 3}
	for _, tc := range []struct{ cmd, want string }{
		{"!rank status", "Pseudo-Bancho ranking disabled."},
		{"!rank toggle", "Pseudo-Bancho ranking enabled for vanilla modes"},
		{"!RANK status", "Pseudo-Bancho ranking enabled for vanilla modes"},
		{"!rank", "Usage: !rank toggle | status"},
		{"!rank on", "Usage: !rank toggle | status"},
		{"!help", "!rank toggle, !rank status"},
	} {
		if reply, err := b.Reply(t.Context(), p, tc.cmd); err != nil || !strings.Contains(reply, tc.want) {
			t.Errorf("%s: %q, %v", tc.cmd, reply, err)
		}
	}
	b.OfficialAvailable = false
	if reply, err := b.Reply(t.Context(), p, "!rank status"); err != nil || !strings.Contains(reply, "no osu! API configured") {
		t.Errorf("unconfigured: %q, %v", reply, err)
	}
	if reply, err := b.Reply(t.Context(), p, "!rank toggle"); err != nil || !strings.Contains(reply, "disabled") {
		t.Errorf("toggle off: %q, %v", reply, err)
	}
	p.Impersonated = true
	for _, cmd := range []string{"!rank toggle", "!rank status"} {
		if reply, err := b.Reply(t.Context(), p, cmd); err != nil || reply != "Bancho impersonation accounts always use Bancho ranking." {
			t.Errorf("impersonated %s: %q, %v", cmd, reply, err)
		}
	}
	if db.toggles != 2 || db.enabled {
		t.Fatalf("toggles = %d, enabled = %v", db.toggles, db.enabled)
	}
}
