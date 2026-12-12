package bancho

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	banchoapi "github.com/heisannn/bonsai/internal/api/bancho"
	"github.com/heisannn/bonsai/internal/auth"
	"github.com/heisannn/bonsai/internal/bancho/protocol"
	"github.com/heisannn/bonsai/internal/bot"
	"github.com/heisannn/bonsai/internal/db/sqlc"
	"github.com/heisannn/bonsai/internal/impersonate"
	"github.com/heisannn/bonsai/internal/ppy"
)

// wineAdapters is the adapter string osu! reports under Wine.
const wineAdapters = "runningunderwine"

var versionRe = regexp.MustCompile(`^b(\d{8})(?:\.(\d))?(beta|cuttingedge|dev|tourney)?$`)

// loginRequest is the parsed three-line login body.
type loginRequest struct {
	Username     string
	PasswordMD5  string
	Version      string
	Stream       string
	UTCOffset    int8
	DisplayCity  bool
	ClientHashes string
	Adapters     string
	PMPrivate    bool
}

// loginError is a rejected login: the cho-token value and the packets to send.
type loginError struct {
	token string
	body  []byte
}

func restartPrompt(token string) *loginError {
	return &loginError{token, concat(protocol.UserID(-1), protocol.Notification("Please restart your osu! and try again."))}
}

func parseLoginRequest(body []byte) (loginRequest, *loginError) {
	lines := strings.Split(strings.TrimSuffix(string(body), "\n"), "\n")
	if len(lines) != 3 {
		return loginRequest{}, restartPrompt("invalid-request")
	}
	info := strings.SplitN(lines[2], "|", 5)
	if len(info) != 5 {
		return loginRequest{}, restartPrompt("invalid-request")
	}
	req := loginRequest{
		Username:    lines[0],
		PasswordMD5: lines[1],
		Version:     info[0],
		DisplayCity: info[2] == "1",
		PMPrivate:   info[4] == "1",
	}
	m := versionRe.FindStringSubmatch(req.Version)
	if m == nil {
		return loginRequest{}, restartPrompt("invalid-request")
	}
	req.Stream = cmp.Or(m[3], "stable")
	offset, err := strconv.Atoi(strings.TrimSpace(info[1]))
	if err != nil || offset < -24 || offset > 24 {
		return loginRequest{}, restartPrompt("invalid-request")
	}
	req.UTCOffset = int8(offset)

	req.ClientHashes = info[3]
	hashes := strings.Split(strings.TrimSuffix(info[3], ":"), ":")
	if len(hashes) != 5 {
		return loginRequest{}, restartPrompt("invalid-request")
	}
	req.Adapters = hashes[1]
	if req.Adapters != wineAdapters {
		if !strings.HasSuffix(req.Adapters, ".") {
			return loginRequest{}, restartPrompt("invalid-adapters")
		}
		if !slices.ContainsFunc(strings.Split(req.Adapters[:len(req.Adapters)-1], "."), func(a string) bool { return a != "" }) {
			return loginRequest{}, restartPrompt("empty-adapters")
		}
	}
	return req, nil
}

// resolveLocation picks the first complete, valid header trio, else the
// user's stored country at 0,0.
func resolveLocation(p banchoapi.PostBanchoParams, fallback string) (string, float32, float32) {
	try := func(cc, lat, lon *string) (string, float32, float32, bool) {
		if cc == nil || lat == nil || lon == nil {
			return "", 0, 0, false
		}
		country := strings.ToUpper(strings.TrimSpace(*cc))
		la, err1 := strconv.ParseFloat(strings.TrimSpace(*lat), 32)
		lo, err2 := strconv.ParseFloat(strings.TrimSpace(*lon), 32)
		if !protocol.KnownCountry(country) || err1 != nil || err2 != nil {
			return "", 0, 0, false
		}
		return country, float32(la), float32(lo), true
	}
	if c, la, lo, ok := try(p.CFIPCountry, p.CFIPLatitude, p.CFIPLongitude); ok {
		return c, la, lo
	}
	if c, la, lo, ok := try(p.XCountryCode, p.XLatitude, p.XLongitude); ok {
		return c, la, lo
	}
	fallback = strings.ToUpper(strings.TrimSpace(fallback))
	if !protocol.KnownCountry(fallback) {
		fallback = "XX"
	}
	return fallback, 0, 0
}

func (s *Server) incorrectCredentials() *loginError {
	return &loginError{"incorrect-credentials",
		concat(protocol.Notification(s.cfg.Domain+": Incorrect credentials"), protocol.UserID(-1))}
}

func (s *Server) loadStats(ctx context.Context, userID int32, mode uint8, impersonated bool) (modeStats, error) {
	st, err := s.q.GetUserStats(ctx, sqlc.GetUserStatsParams{UserID: userID, Mode: int16(mode)})
	if err != nil && !isNoRows(err) {
		return modeStats{}, fmt.Errorf("get user stats: %w", err)
	}
	rank := st.BanchoRank
	if !impersonated || mode >= 4 {
		rank, err = s.q.GetGlobalRank(ctx, sqlc.GetGlobalRankParams{UserID: userID, Mode: int16(mode)})
		if err != nil && !isNoRows(err) {
			return modeStats{}, fmt.Errorf("get global rank: %w", err)
		}
	}
	return modeStats{
		RankedScore: st.RankedScore,
		TotalScore:  st.TotalScore,
		Accuracy:    st.Accuracy,
		PlayCount:   st.Plays,
		PP:          st.Pp,
		Rank:        rank,
	}, nil
}

// dropNormalLocked removes userID's non-tourney sessions from the hub and
// returns them so their rows can be deleted. Tourney sessions are kept: a
// user may run several tourney clients next to one normal client.
func (h *Hub) dropNormalLocked(userID int32) []*PlayerSession {
	var dropped []*PlayerSession
	for _, o := range h.byUserID[userID] {
		if !o.IsTourney {
			dropped = append(dropped, o)
		}
	}
	for _, o := range dropped {
		h.removeLocked(o)
	}
	return dropped
}

// deleteSessions deletes the rows of sessions already removed from the hub.
func (s *Server) deleteSessions(ctx context.Context, sessions []*PlayerSession) error {
	for _, o := range sessions {
		if err := s.q.DeleteSession(ctx, o.Token); err != nil {
			return fmt.Errorf("delete old session: %w", err)
		}
	}
	return nil
}

// login authenticates the client and returns the cho-token and packets. A
// non-nil error is an internal failure (HTTP 500).
func (s *Server) login(ctx context.Context, body []byte, params banchoapi.PostBanchoParams) (string, []byte, error) {
	req, lerr := parseLoginRequest(body)
	if lerr != nil {
		return lerr.token, lerr.body, nil
	}

	incorrect := s.incorrectCredentials()
	var (
		user       sqlc.User
		banchoUser *ppy.User
		err        error
	)
	if target, ok := impersonate.ParseUsername(req.Username); ok {
		var lerr *loginError
		user, banchoUser, lerr, err = s.impersonationUser(ctx, req, target)
		if err != nil {
			return "", nil, err
		}
		if lerr != nil {
			return lerr.token, lerr.body, nil
		}
	} else {
		user, err = s.q.GetUserBySafeName(ctx, auth.SafeName(req.Username))
		if isNoRows(err) {
			return incorrect.token, incorrect.body, nil
		}
		if err != nil {
			return "", nil, fmt.Errorf("get user: %w", err)
		}
		if !auth.VerifyPasswordMD5(req.PasswordMD5, user.PwBcrypt) {
			return incorrect.token, incorrect.body, nil
		}
	}
	privs := auth.Privileges(user.Privileges)
	isTourney := req.Stream == "tourney"
	if isTourney && (!privs.Has(auth.PrivSupporter) || !privs.Has(auth.PrivUnrestricted)) {
		return "no", protocol.UserID(-1), nil
	}

	now := s.now()
	var stale []*PlayerSession
	if !isTourney {
		s.hub.mu.Lock()
		if slices.ContainsFunc(s.hub.byUserID[user.ID], func(o *PlayerSession) bool {
			return !o.IsTourney && now.Sub(o.LastSeen) < reloginGrace
		}) {
			s.hub.mu.Unlock()
			return "user-already-logged-in", concat(protocol.UserID(-1), protocol.Notification("User already logged in.")), nil
		}
		stale = s.hub.dropNormalLocked(user.ID)
		s.hub.mu.Unlock()
	}
	if err := s.deleteSessions(ctx, stale); err != nil {
		return "", nil, err
	}
	if banchoUser != nil {
		if err := s.startImpersonation(ctx, user, req.PasswordMD5, banchoUser); err != nil {
			return "", nil, err
		}
	}

	country, lat, lon := resolveLocation(params, user.Country)
	if banchoUser != nil && strings.TrimSpace(user.Country) != "XX" {
		country = strings.ToUpper(strings.TrimSpace(user.Country))
	} else if strings.TrimSpace(user.Country) == "XX" && country != "XX" {
		if err := s.q.UpdateUserCountry(ctx, sqlc.UpdateUserCountryParams{ID: user.ID, Country: country}); err != nil {
			return "", nil, fmt.Errorf("update country: %w", err)
		}
	}
	if !privs.Has(auth.PrivVerified) {
		privs |= auth.PrivVerified
		if err := s.q.UpdateUserPrivileges(ctx, sqlc.UpdateUserPrivilegesParams{ID: user.ID, Privileges: int32(privs)}); err != nil {
			return "", nil, fmt.Errorf("verify user: %w", err)
		}
	}

	token := uuid.New()
	if _, err := s.q.CreateSession(ctx, sqlc.CreateSessionParams{
		Token: token, UserID: user.ID, ClientVersion: req.Version, ClientHash: req.ClientHashes,
		Country: country, Latitude: lat, Longitude: lon,
	}); err != nil {
		return "", nil, fmt.Errorf("create session: %w", err)
	}

	stats, err := s.loadStats(ctx, user.ID, 0, user.BanchoUserID != nil)
	if err != nil {
		return "", nil, err
	}
	friendIDs, err := s.q.ListFriendIDs(ctx, user.ID)
	if err != nil {
		return "", nil, fmt.Errorf("list friends: %w", err)
	}
	var unread []sqlc.ListUnreadDirectMessagesRow
	if privs.Has(auth.PrivUnrestricted) {
		if unread, err = s.q.ListUnreadDirectMessages(ctx, user.ID); err != nil {
			return "", nil, fmt.Errorf("list unread messages: %w", err)
		}
	}

	p := &PlayerSession{
		Token: token, UserID: user.ID, Name: user.Name, SafeName: user.SafeName, Privileges: privs,
		UTCOffset: req.UTCOffset, Country: country, Latitude: lat, Longitude: lon,
		Stats: stats, BlockNonFriendDMs: req.PMPrivate, IsTourney: isTourney, BanchoUserID: user.BanchoUserID,
		Friends: make(map[int32]struct{}, len(friendIDs)), JoinedChannels: map[string]struct{}{},
		LoginTime: now, LastSeen: now,
	}
	if user.SilenceEnd != nil {
		p.SilenceEnd = *user.SilenceEnd
	}
	for _, id := range friendIDs {
		p.Friends[id] = struct{}{}
	}

	var out bytes.Buffer
	write := func(pkts ...[]byte) {
		for _, pkt := range pkts {
			out.Write(pkt)
		}
	}
	write(
		protocol.ProtocolVersion(),
		protocol.UserID(user.ID),
		protocol.Privileges(privs.ClientPrivileges()|auth.ClientSupporter),
		protocol.Notification(cmp.Or(s.cfg.WelcomeMessage, "Welcome to bonsai!")),
	)

	s.hub.mu.Lock()
	var raced []*PlayerSession
	if !isTourney {
		raced = s.hub.dropNormalLocked(user.ID) // a concurrent login for the same user won the race
	}
	var autoJoin []*ChannelState
	for _, c := range s.hub.channels {
		if c.AutoJoin && canAccess(privs, c.ReadPriv) && c.Name != "#lobby" {
			autoJoin = append(autoJoin, c)
		}
	}
	slices.SortFunc(autoJoin, func(a, b *ChannelState) int { return strings.Compare(a.Name, b.Name) })
	for _, c := range autoJoin {
		c.Members[user.ID] = struct{}{}
		p.JoinedChannels[c.Name] = struct{}{}
		write(c.infoPacket())
	}
	write(protocol.ChannelInfoEnd())
	if s.cfg.MenuIconURL != "" {
		write(protocol.MainMenuIcon(s.cfg.MenuIconURL, s.cfg.MenuIconOnclickURL))
	}
	silence := int32(0)
	if left := p.SilenceEnd.Sub(now); left > 0 {
		silence = int32(min(math.Ceil(left.Seconds()), math.MaxInt32))
	}
	write(protocol.FriendsList(friendIDs), protocol.SilenceEnd(silence), p.presencePacket(), p.statsPacket())

	if s.chatBot.Name != bot.Name {
		write(protocol.Notification("Server commands: DM " + s.chatBot.Name + " (!help). BonsaiBot is a player."))
	}
	write(s.chatBot.presencePacket(), s.chatBot.statsPacket())
	for _, o := range s.hub.sessionsLocked() {
		if o.UserID != user.ID && !o.restricted() {
			write(o.presencePacket(), o.statsPacket())
		}
	}
	others := slices.Collect(maps.Values(s.hub.byToken))
	s.hub.addLocked(p)
	if !p.restricted() {
		announce := concat(p.presencePacket(), p.statsPacket())
		for _, o := range others {
			o.enqueue(announce)
		}
	}
	for _, c := range autoJoin {
		info := c.infoPacket()
		for _, o := range others {
			if canAccess(o.Privileges, c.ReadPriv) {
				o.enqueue(info)
			}
		}
	}
	s.hub.mu.Unlock()
	if err := s.deleteSessions(ctx, raced); err != nil {
		s.logger.Warn("delete raced sessions", "user_id", user.ID, "err", err)
	}

	if p.restricted() {
		write(protocol.AccountRestricted())
	} else if len(unread) > 0 {
		write(unreadMessages(user.Name, user.ID, unread)...)
		if err := s.q.MarkAllDirectMessagesRead(ctx, user.ID); err != nil {
			s.logger.Warn("mark messages read", "user_id", user.ID, "err", err)
		}
	}
	s.logger.Info("login", "user_id", user.ID, "name", user.Name, "version", req.Version, "country", country)
	return token.String(), out.Bytes(), nil
}

// unreadMessages groups offline DMs by sender, each group headed by
// "Unread messages" as bancho.py does.
func unreadMessages(toName string, toID int32, rows []sqlc.ListUnreadDirectMessagesRow) [][]byte {
	type group struct {
		name string
		id   int32
		msgs []sqlc.DirectMessage
	}
	var order []*group
	byFrom := map[int32]*group{}
	for _, r := range rows {
		g := byFrom[r.DirectMessage.FromID]
		if g == nil {
			g = &group{name: r.FromName, id: r.DirectMessage.FromID}
			byFrom[g.id] = g
			order = append(order, g)
		}
		g.msgs = append(g.msgs, r.DirectMessage)
	}
	var pkts [][]byte
	for _, g := range order {
		msg := func(text string) []byte {
			return protocol.SendMessage(protocol.Message{Sender: g.name, Text: text, Recipient: toName, SenderID: g.id})
		}
		pkts = append(pkts, msg("Unread messages"))
		for _, m := range g.msgs {
			// Python's "%a %b %d @ %H:%M%p": 24-hour clock followed by AM/PM.
			pkts = append(pkts, msg(fmt.Sprintf("[%s] %s", m.CreatedAt.Format("Mon Jan 02 @ 15:04PM"), m.Msg)))
		}
	}
	return pkts
}
