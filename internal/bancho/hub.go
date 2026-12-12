// Package bancho serves the osu! stable client's Bancho endpoint
// (c.*, ce.*, c4.*, c5.*, c6.*).
package bancho

import (
	"bytes"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/heisannn/bonsai/internal/auth"
	"github.com/heisannn/bonsai/internal/bancho/protocol"
	"github.com/heisannn/bonsai/internal/bot"
	"github.com/heisannn/bonsai/internal/ranking"
)

// modeStats is the leaderboard part of USER_STATS for the session's mode.
type modeStats struct {
	RankedScore int64
	TotalScore  int64
	Accuracy    float64 // percent, 0..100
	PlayCount   int32
	PP          int32
	Rank        int32
}

// PlayerSession is one logged-in client. Every field is guarded by Hub.mu.
type PlayerSession struct {
	Token      uuid.UUID
	UserID     int32
	Name       string
	SafeName   string
	Privileges auth.Privileges
	SilenceEnd time.Time

	UTCOffset int8
	Country   string
	Latitude  float32
	Longitude float32

	Action   uint8
	InfoText string
	MapMD5   string
	Mods     int32
	Mode     uint8
	MapID    int32
	LastMap  bot.Map
	Stats    modeStats

	AwayMessage       string
	BlockNonFriendDMs bool
	PresenceFilter    int32
	Friends           map[int32]struct{}

	// IsTourney marks a tournament-client session; a user may hold several.
	IsTourney     bool
	BanchoUserID  *int32
	UseBanchoRank bool

	LoginTime time.Time
	LastSeen  time.Time

	JoinedChannels map[string]struct{}

	queue bytes.Buffer
}

func (s *PlayerSession) restricted() bool   { return !s.Privileges.Has(auth.PrivUnrestricted) }
func (s *PlayerSession) impersonated() bool { return s.BanchoUserID != nil }

func (s *PlayerSession) rankPlayer() ranking.Player {
	return ranking.Player{ID: s.UserID, Impersonated: s.impersonated(), UseBanchoRank: s.UseBanchoRank}
}

func (s *PlayerSession) enqueue(pkts ...[]byte) {
	for _, p := range pkts {
		s.queue.Write(p)
	}
}

func (s *PlayerSession) presencePacket() []byte {
	return protocol.Presence(protocol.UserPresence{
		UserID:           s.UserID,
		Name:             s.Name,
		UTCOffset:        s.UTCOffset,
		CountryCode:      protocol.CountryCode(s.Country),
		BanchoPrivileges: uint8(s.Privileges.ClientPrivileges()),
		Mode:             s.Mode,
		Longitude:        s.Longitude,
		Latitude:         s.Latitude,
		Rank:             s.Stats.Rank,
	})
}

func (s *PlayerSession) statsPacket() []byte {
	return protocol.Stats(protocol.UserStats{
		UserID:      s.UserID,
		Action:      s.Action,
		InfoText:    s.InfoText,
		MapMD5:      s.MapMD5,
		Mods:        s.Mods,
		Mode:        s.Mode,
		MapID:       s.MapID,
		RankedScore: s.Stats.RankedScore,
		Accuracy:    float32(s.Stats.Accuracy / 100),
		PlayCount:   s.Stats.PlayCount,
		TotalScore:  s.Stats.TotalScore,
		Rank:        s.Stats.Rank,
		PP:          s.Stats.PP,
	})
}

// ChannelState is a chat channel and its current members.
type ChannelState struct {
	Name      string
	Topic     string
	AutoJoin  bool
	ReadPriv  auth.Privileges
	WritePriv auth.Privileges
	Members   map[int32]struct{}
}

func canAccess(have, need auth.Privileges) bool { return need == 0 || have&need != 0 }

func (c *ChannelState) infoPacket() []byte {
	return protocol.ChannelInfo(c.Name, c.Topic, uint16(min(len(c.Members), 0xffff)))
}

// MatchState is a multiplayer lobby as shown on /matches.
type MatchState struct {
	ID         int32
	Name       string
	InProgress bool
	MapName    string
	HostID     int32
	HostName   string
}

// Hub holds every online session, channel and match. byToken has one entry
// per connection; byUserID lists every connection of a user (several only
// for tourney clients). ChannelState.Members is keyed by user, so a user stays
// a member while any of their sessions has joined the channel.
type Hub struct {
	mu            sync.Mutex
	byToken       map[uuid.UUID]*PlayerSession
	byUserID      map[int32][]*PlayerSession
	channels      map[string]*ChannelState
	matches       map[int32]*MatchState
	rankReloading map[int32]bool
	rankDirty     map[int32]bool
}

// NewHub returns an empty Hub.
func NewHub() *Hub {
	return &Hub{
		byToken:       map[uuid.UUID]*PlayerSession{},
		byUserID:      map[int32][]*PlayerSession{},
		channels:      map[string]*ChannelState{},
		matches:       map[int32]*MatchState{},
		rankReloading: map[int32]bool{},
		rankDirty:     map[int32]bool{},
	}
}

// SetChannels replaces the channel list, keeping members of channels that remain.
func (h *Hub) SetChannels(chs []ChannelState) {
	h.mu.Lock()
	defer h.mu.Unlock()
	next := make(map[string]*ChannelState, len(chs))
	for _, c := range chs {
		c.Members = map[int32]struct{}{}
		if old, ok := h.channels[c.Name]; ok {
			c.Members = old.Members
		}
		next[c.Name] = &c
	}
	h.channels = next
}

// sessionsLocked returns one session per online user, ordered by user ID.
func (h *Hub) sessionsLocked() []*PlayerSession {
	out := make([]*PlayerSession, 0, len(h.byUserID))
	for _, ss := range h.byUserID {
		out = append(out, ss[0])
	}
	slices.SortFunc(out, func(a, b *PlayerSession) int { return int(a.UserID) - int(b.UserID) })
	return out
}

// get returns the session for token, or nil.
func (h *Hub) get(token uuid.UUID) *PlayerSession {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.byToken[token]
}

// addLocked registers s as one more session of its user.
func (h *Hub) addLocked(s *PlayerSession) {
	h.byToken[s.Token] = s
	h.byUserID[s.UserID] = append(h.byUserID[s.UserID], s)
}

// userInChannelLocked reports whether any session of userID has joined name.
func (h *Hub) userInChannelLocked(userID int32, name string) bool {
	return slices.ContainsFunc(h.byUserID[userID], func(o *PlayerSession) bool {
		_, ok := o.JoinedChannels[name]
		return ok
	})
}

// partLocked takes s out of c, dropping the user from c.Members (and telling
// readers the new count) once none of the user's sessions remain in it.
func (h *Hub) partLocked(s *PlayerSession, c *ChannelState) {
	delete(s.JoinedChannels, c.Name)
	if h.userInChannelLocked(s.UserID, c.Name) {
		return
	}
	delete(c.Members, s.UserID)
	h.broadcastChannelInfoLocked(c)
}

// broadcastChannelInfoLocked sends c's CHANNEL_INFO to every session that can read it.
func (h *Hub) broadcastChannelInfoLocked(c *ChannelState) {
	pkt := c.infoPacket()
	for _, o := range h.byToken {
		if canAccess(o.Privileges, c.ReadPriv) {
			o.enqueue(pkt)
		}
	}
}

// removeLocked drops s from the hub and its channels. Others are told the user
// logged out only when s was the user's last session.
func (h *Hub) removeLocked(s *PlayerSession) {
	if h.byToken[s.Token] != s {
		return
	}
	delete(h.byToken, s.Token)
	rest := slices.DeleteFunc(h.byUserID[s.UserID], func(o *PlayerSession) bool { return o == s })
	if len(rest) == 0 {
		delete(h.byUserID, s.UserID)
	} else {
		h.byUserID[s.UserID] = rest
	}
	for name := range s.JoinedChannels {
		if c, ok := h.channels[name]; ok {
			h.partLocked(s, c)
		}
	}
	s.JoinedChannels = map[string]struct{}{}
	if len(rest) == 0 && !s.restricted() {
		pkt := protocol.UserLogout(s.UserID)
		for _, o := range h.byToken {
			o.enqueue(pkt)
		}
	}
}

// remove is removeLocked under the lock.
func (h *Hub) remove(s *PlayerSession) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.removeLocked(s)
}
