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
	Stats    modeStats

	AwayMessage       string
	BlockNonFriendDMs bool
	PresenceFilter    int32
	Friends           map[int32]struct{}

	LoginTime time.Time
	LastSeen  time.Time

	JoinedChannels map[string]struct{}

	queue bytes.Buffer
}

func (s *PlayerSession) restricted() bool { return !s.Privileges.Has(auth.PrivUnrestricted) }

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

// Hub holds every online session, channel and match.
type Hub struct {
	mu       sync.Mutex
	byToken  map[uuid.UUID]*PlayerSession
	byUserID map[int32]*PlayerSession
	channels map[string]*ChannelState
	matches  map[int32]*MatchState
}

// NewHub returns an empty Hub.
func NewHub() *Hub {
	return &Hub{
		byToken:  map[uuid.UUID]*PlayerSession{},
		byUserID: map[int32]*PlayerSession{},
		channels: map[string]*ChannelState{},
		matches:  map[int32]*MatchState{},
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

// sessionsLocked returns the sessions ordered by user ID.
func (h *Hub) sessionsLocked() []*PlayerSession {
	out := make([]*PlayerSession, 0, len(h.byUserID))
	for _, s := range h.byUserID {
		out = append(out, s)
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

// broadcastChannelInfoLocked sends c's CHANNEL_INFO to every session that can read it.
func (h *Hub) broadcastChannelInfoLocked(c *ChannelState) {
	pkt := c.infoPacket()
	for _, o := range h.byUserID {
		if canAccess(o.Privileges, c.ReadPriv) {
			o.enqueue(pkt)
		}
	}
}

// removeLocked drops s from the hub and its channels and tells the others.
func (h *Hub) removeLocked(s *PlayerSession) {
	if h.byToken[s.Token] != s {
		return
	}
	delete(h.byToken, s.Token)
	delete(h.byUserID, s.UserID)
	for name := range s.JoinedChannels {
		if c, ok := h.channels[name]; ok {
			delete(c.Members, s.UserID)
			h.broadcastChannelInfoLocked(c)
		}
	}
	s.JoinedChannels = map[string]struct{}{}
	if !s.restricted() {
		pkt := protocol.UserLogout(s.UserID)
		for _, o := range h.byUserID {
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
