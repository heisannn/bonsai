package bancho

import (
	"fmt"
	"html"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/heisannn/bonsai/internal/bancho/protocol"
)

const (
	pageHead = "\n<!DOCTYPE html>\n<body style=\"font-family: monospace; white-space: pre-wrap;\">"
	listHead = "\n<!DOCTYPE html>\n<body style=\"font-family: monospace;  white-space: pre-wrap;\"><a href=\"/\">back</a>\n"
	pageTail = "</body>\n</html>"
)

func writeHTML(c *echo.Context, start time.Time, body string) error {
	setProcessTime(c, start)
	return c.HTML(http.StatusOK, body)
}

// GetBanchoStatus renders the diagnostic index page.
func (s *Server) GetBanchoStatus(c *echo.Context) error {
	start := time.Now()
	s.hub.mu.Lock()
	online, matches := len(s.hub.byUserID), len(s.hub.matches)
	s.hub.mu.Unlock()

	ids := slices.Sorted(maps.Keys(packetTable))
	var b strings.Builder
	b.WriteString(pageHead)
	fmt.Fprintf(&b, "Running bonsai\n\n<a href=\"online\">%d online players</a>\n<a href=\"matches\">%d matches</a>\n\n", online, matches)
	fmt.Fprintf(&b, "<b>packets handled (%d)</b>\n", len(ids))
	for _, id := range ids {
		fmt.Fprintf(&b, "%s (%d)\n", protocol.ClientPacketNames[id], id)
	}
	b.WriteString("\n<a href=\"https://github.com/heisannn/bonsai\">Source code</a>\n" + pageTail)
	return writeHTML(c, start, b.String())
}

// GetOnlineUsers lists online players.
func (s *Server) GetOnlineUsers(c *echo.Context) error {
	start := time.Now()
	var b strings.Builder
	b.WriteString(listHead + "users:\n")
	s.hub.mu.Lock()
	for _, p := range s.hub.sessionsLocked() {
		fmt.Fprintf(&b, "(%d): %s\n", p.UserID, html.EscapeString(p.SafeName))
	}
	s.hub.mu.Unlock()
	b.WriteString("bots:\n" + pageTail)
	return writeHTML(c, start, b.String())
}

// GetMatches lists multiplayer matches.
func (s *Server) GetMatches(c *echo.Context) error {
	start := time.Now()
	s.hub.mu.Lock()
	ms := make([]MatchState, 0, len(s.hub.matches))
	for _, m := range s.hub.matches {
		ms = append(ms, *m)
	}
	s.hub.mu.Unlock()
	slices.SortFunc(ms, func(a, b MatchState) int { return int(a.ID) - int(b.ID) })

	width := 0
	for _, m := range ms {
		width = max(width, len(strconv.Itoa(int(m.ID))))
	}
	var b strings.Builder
	b.WriteString(listHead + "matches:\n")
	for _, m := range ms {
		status := "idle"
		if m.InProgress {
			status = "ongoing"
		}
		fmt.Fprintf(&b, "%-7s (%*d): %s\n-- beatmap: %s\n-- host   : <%d> %s\n",
			status, width, m.ID, html.EscapeString(m.Name), html.EscapeString(m.MapName), m.HostID, html.EscapeString(m.HostName))
	}
	b.WriteString(pageTail)
	return writeHTML(c, start, b.String())
}
