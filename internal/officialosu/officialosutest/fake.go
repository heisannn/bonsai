// Package officialosutest provides a fake osu.ppy.sh for tests.
package officialosutest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/heisannn/bonsai/internal/config"
	"github.com/heisannn/bonsai/internal/officialosu"
)

// RankingPP is the pp of rank r on the fake performance ranking (1..10,000):
// rank r has exactly 20000-r pp, so the top 10,000 ends at 10,000 pp.
func RankingPP(rank int) float64 { return float64(20000 - rank) }

// Player is a user the fake knows, per ruleset name ("osu", "taiko", ...).
type Player struct {
	User  officialosu.User // Statistics are ignored; see Stats
	Stats map[string]officialosu.UserStatistics
	Best  map[string][]officialosu.Score
}

// Server is a fake osu.ppy.sh serving OAuth, users, best scores and the
// performance ranking. It records every request.
type Server struct {
	*httptest.Server
	t *testing.T

	mu       sync.Mutex
	players  []Player
	requests []string
}

// New starts a fake with players.
func New(t *testing.T, players ...Player) *Server {
	t.Helper()
	s := &Server{t: t, players: players}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

// Configure points cfg at the fake with credentials.
func (s *Server) Configure(cfg *config.Config) {
	cfg.OfficialOsuURL = s.URL
	cfg.OsuAPIClientID = "42"
	cfg.OsuAPIClientSecret = "secret"
}

// Client returns an officialosu.Client talking to the fake.
func (s *Server) Client() *officialosu.Client {
	var cfg config.Config
	s.Configure(&cfg)
	return officialosu.New(cfg, nil, nil, nil)
}

// Requests returns "METHOD URI" for every request so far.
func (s *Server) Requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.requests...)
}

// Writes returns every request other than POST /oauth/token and GET
// /api/v2/...: anything that could change state on osu.ppy.sh.
func (s *Server) Writes() []string {
	var out []string
	for _, r := range s.Requests() {
		if r == "POST /oauth/token" || strings.HasPrefix(r, "GET /api/v2/") {
			continue
		}
		out = append(out, r)
	}
	return out
}

// CountRequests counts requests whose "METHOD URI" contains substr.
func (s *Server) CountRequests(substr string) int {
	n := 0
	for _, r := range s.Requests() {
		if strings.Contains(r, substr) {
			n++
		}
	}
	return n
}

func (s *Server) player(key, mode string) (officialosu.User, bool) {
	for _, p := range s.players {
		match := strconv.Itoa(int(p.User.ID)) == key
		if !match {
			match = strings.EqualFold(p.User.Username, key)
		}
		if match {
			u := p.User
			u.Statistics = p.Stats[mode]
			return u, true
		}
	}
	return officialosu.User{}, false
}

func (s *Server) best(id, mode string) []officialosu.Score {
	for _, p := range s.players {
		if strconv.Itoa(int(p.User.ID)) == id {
			return p.Best[mode]
		}
	}
	return nil
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.requests = append(s.requests, r.Method+" "+r.URL.RequestURI())
	s.mu.Unlock()

	if r.Method == http.MethodPost && r.URL.Path == "/oauth/token" {
		fmt.Fprint(w, `{"token_type":"Bearer","expires_in":86400,"access_token":"fake-token"}`)
		return
	}
	if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer fake-token" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v2/"), "/")
	switch {
	case len(parts) == 3 && parts[0] == "users" && parts[2] != "scores":
		u, ok := s.player(parts[1], parts[2])
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"error":null}`)
			return
		}
		writeJSON(w, u)
	case len(parts) == 4 && parts[0] == "users" && parts[2] == "scores" && parts[3] == "best":
		scores := s.best(parts[1], r.URL.Query().Get("mode"))
		if limit, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && limit < len(scores) {
			scores = scores[:limit]
		}
		writeJSON(w, append([]officialosu.Score{}, scores...))
	case len(parts) == 3 && parts[0] == "rankings" && parts[2] == "performance":
		page, err := strconv.Atoi(r.URL.Query().Get("cursor[page]"))
		if err != nil || page < 1 || page > 200 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var p officialosu.RankingPage
		for i := range 50 {
			rank := (page-1)*50 + i + 1
			e := officialosu.RankingEntry{PP: RankingPP(rank), GlobalRank: int32(rank)}
			e.User.ID = int32(1_000_000 + rank)
			p.Ranking = append(p.Ranking, e)
		}
		writeJSON(w, p)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// Score builds a best score on beatmapID (with md5) worth pp and score,
// at accuracy (fraction 0..1).
func Score(id int64, beatmapID int32, md5 string, pp float64, score int64, accuracy float64) officialosu.Score {
	sc := officialosu.Score{ID: id, Score: score, PP: pp, Accuracy: accuracy, MaxCombo: 500, Rank: "S", Mods: []string{"HD"}}
	sc.Beatmap.ID = beatmapID
	sc.Beatmap.Checksum = md5
	sc.Statistics.N300 = 400
	sc.Statistics.N100 = 10
	return sc
}
