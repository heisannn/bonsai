package protocol

// Client → server packet IDs.
const (
	PacketChangeAction                uint16 = 0
	PacketSendPublicMessage           uint16 = 1
	PacketLogout                      uint16 = 2
	PacketRequestStatusUpdate         uint16 = 3
	PacketPing                        uint16 = 4
	PacketStartSpectating             uint16 = 16
	PacketStopSpectating              uint16 = 17
	PacketSpectateFrames              uint16 = 18
	PacketErrorReport                 uint16 = 20
	PacketCantSpectate                uint16 = 21
	PacketSendPrivateMessage          uint16 = 25
	PacketPartLobby                   uint16 = 29
	PacketJoinLobby                   uint16 = 30
	PacketCreateMatch                 uint16 = 31
	PacketJoinMatch                   uint16 = 32
	PacketPartMatch                   uint16 = 33
	PacketMatchChangeSlot             uint16 = 38
	PacketMatchReady                  uint16 = 39
	PacketMatchLock                   uint16 = 40
	PacketMatchChangeSettings         uint16 = 41
	PacketMatchStart                  uint16 = 44
	PacketMatchScoreUpdate            uint16 = 47
	PacketMatchComplete               uint16 = 49
	PacketMatchChangeMods             uint16 = 51
	PacketMatchLoadComplete           uint16 = 52
	PacketMatchNoBeatmap              uint16 = 54
	PacketMatchNotReady               uint16 = 55
	PacketMatchFailed                 uint16 = 56
	PacketMatchHasBeatmap             uint16 = 59
	PacketMatchSkipRequest            uint16 = 60
	PacketChannelJoin                 uint16 = 63
	PacketBeatmapInfoRequest          uint16 = 68
	PacketMatchTransferHost           uint16 = 70
	PacketFriendAdd                   uint16 = 73
	PacketFriendRemove                uint16 = 74
	PacketMatchChangeTeam             uint16 = 77
	PacketChannelPart                 uint16 = 78
	PacketReceiveUpdates              uint16 = 79
	PacketSetAwayMessage              uint16 = 82
	PacketIRCOnly                     uint16 = 84
	PacketUserStatsRequest            uint16 = 85
	PacketMatchInvite                 uint16 = 87
	PacketMatchChangePassword         uint16 = 90
	PacketTournamentMatchInfoRequest  uint16 = 93
	PacketUserPresenceRequest         uint16 = 97
	PacketUserPresenceRequestAll      uint16 = 98
	PacketToggleBlockNonFriendDMs     uint16 = 99
	PacketTournamentJoinMatchChannel  uint16 = 108
	PacketTournamentLeaveMatchChannel uint16 = 109
)

// ClientPacketNames maps client → server packet IDs to their bancho.py names.
var ClientPacketNames = map[uint16]string{
	PacketChangeAction:                "CHANGE_ACTION",
	PacketSendPublicMessage:           "SEND_PUBLIC_MESSAGE",
	PacketLogout:                      "LOGOUT",
	PacketRequestStatusUpdate:         "REQUEST_STATUS_UPDATE",
	PacketPing:                        "PING",
	PacketStartSpectating:             "START_SPECTATING",
	PacketStopSpectating:              "STOP_SPECTATING",
	PacketSpectateFrames:              "SPECTATE_FRAMES",
	PacketErrorReport:                 "ERROR_REPORT",
	PacketCantSpectate:                "CANT_SPECTATE",
	PacketSendPrivateMessage:          "SEND_PRIVATE_MESSAGE",
	PacketPartLobby:                   "PART_LOBBY",
	PacketJoinLobby:                   "JOIN_LOBBY",
	PacketCreateMatch:                 "CREATE_MATCH",
	PacketJoinMatch:                   "JOIN_MATCH",
	PacketPartMatch:                   "PART_MATCH",
	PacketMatchChangeSlot:             "MATCH_CHANGE_SLOT",
	PacketMatchReady:                  "MATCH_READY",
	PacketMatchLock:                   "MATCH_LOCK",
	PacketMatchChangeSettings:         "MATCH_CHANGE_SETTINGS",
	PacketMatchStart:                  "MATCH_START",
	PacketMatchScoreUpdate:            "MATCH_SCORE_UPDATE",
	PacketMatchComplete:               "MATCH_COMPLETE",
	PacketMatchChangeMods:             "MATCH_CHANGE_MODS",
	PacketMatchLoadComplete:           "MATCH_LOAD_COMPLETE",
	PacketMatchNoBeatmap:              "MATCH_NO_BEATMAP",
	PacketMatchNotReady:               "MATCH_NOT_READY",
	PacketMatchFailed:                 "MATCH_FAILED",
	PacketMatchHasBeatmap:             "MATCH_HAS_BEATMAP",
	PacketMatchSkipRequest:            "MATCH_SKIP_REQUEST",
	PacketChannelJoin:                 "CHANNEL_JOIN",
	PacketBeatmapInfoRequest:          "BEATMAP_INFO_REQUEST",
	PacketMatchTransferHost:           "MATCH_TRANSFER_HOST",
	PacketFriendAdd:                   "FRIEND_ADD",
	PacketFriendRemove:                "FRIEND_REMOVE",
	PacketMatchChangeTeam:             "MATCH_CHANGE_TEAM",
	PacketChannelPart:                 "CHANNEL_PART",
	PacketReceiveUpdates:              "RECEIVE_UPDATES",
	PacketSetAwayMessage:              "SET_AWAY_MESSAGE",
	PacketIRCOnly:                     "IRC_ONLY",
	PacketUserStatsRequest:            "USER_STATS_REQUEST",
	PacketMatchInvite:                 "MATCH_INVITE",
	PacketMatchChangePassword:         "MATCH_CHANGE_PASSWORD",
	PacketTournamentMatchInfoRequest:  "TOURNAMENT_MATCH_INFO_REQUEST",
	PacketUserPresenceRequest:         "USER_PRESENCE_REQUEST",
	PacketUserPresenceRequestAll:      "USER_PRESENCE_REQUEST_ALL",
	PacketToggleBlockNonFriendDMs:     "TOGGLE_BLOCK_NON_FRIEND_DMS",
	PacketTournamentJoinMatchChannel:  "TOURNAMENT_JOIN_MATCH_CHANNEL",
	PacketTournamentLeaveMatchChannel: "TOURNAMENT_LEAVE_MATCH_CHANNEL",
}

// Server → client packet IDs.
const (
	ServerUserID            uint16 = 5
	ServerSendMessage       uint16 = 7
	ServerPong              uint16 = 8
	ServerUserStats         uint16 = 11
	ServerUserLogout        uint16 = 12
	ServerVersionUpdate     uint16 = 19
	ServerNotification      uint16 = 24
	ServerChannelJoinSucc   uint16 = 64
	ServerChannelInfo       uint16 = 65
	ServerChannelKick       uint16 = 66
	ServerChannelAutoJoin   uint16 = 67
	ServerPrivileges        uint16 = 71
	ServerFriendsList       uint16 = 72
	ServerProtocolVersion   uint16 = 75
	ServerMainMenuIcon      uint16 = 76
	ServerUserPresence      uint16 = 83
	ServerRestart           uint16 = 86
	ServerChannelInfoEnd    uint16 = 89
	ServerSilenceEnd        uint16 = 92
	ServerUserDMBlocked     uint16 = 100
	ServerAccountRestricted uint16 = 104
)

// ProtocolVersionNumber is the Bancho protocol version bonsai speaks.
const ProtocolVersionNumber = 19

// Message is the shared shape of chat packets.
type Message struct {
	Sender    string
	Text      string
	Recipient string
	SenderID  int32
}

// ReadMessage decodes a message payload.
func ReadMessage(r *Reader) Message {
	return Message{Sender: r.String(), Text: r.String(), Recipient: r.String(), SenderID: r.I32()}
}

func writeMessage(w *Writer, m Message) *Writer {
	return w.String(m.Sender).String(m.Text).String(m.Recipient).I32(m.SenderID)
}

// ChangeAction is the CHANGE_ACTION payload.
type ChangeAction struct {
	Action   uint8
	InfoText string
	MapMD5   string
	Mods     uint32
	Mode     uint8
	MapID    int32
}

// ReadChangeAction decodes a CHANGE_ACTION payload.
func ReadChangeAction(payload []byte) (ChangeAction, error) {
	r := NewReader(payload)
	a := ChangeAction{Action: r.U8(), InfoText: r.String(), MapMD5: r.String(), Mods: r.U32(), Mode: r.U8(), MapID: r.I32()}
	return a, r.Err()
}

// UserStats is the USER_STATS payload. Accuracy is 0..1.
type UserStats struct {
	UserID      int32
	Action      uint8
	InfoText    string
	MapMD5      string
	Mods        int32
	Mode        uint8
	MapID       int32
	RankedScore int64
	Accuracy    float32
	PlayCount   int32
	TotalScore  int64
	Rank        int32
	PP          int32
}

// UserPresence is the USER_PRESENCE payload.
type UserPresence struct {
	UserID           int32
	Name             string
	UTCOffset        int8
	CountryCode      uint8
	BanchoPrivileges uint8
	Mode             uint8
	Longitude        float32
	Latitude         float32
	Rank             int32
}

func i32Packet(id uint16, v int32) []byte  { return Packet(id, new(Writer).I32(v).Bytes()) }
func strPacket(id uint16, s string) []byte { return Packet(id, new(Writer).String(s).Bytes()) }
func emptyPacket(id uint16) []byte         { return Packet(id, nil) }
func channelPayload(name, topic string, n uint16) []byte {
	return new(Writer).String(name).String(topic).U16(n).Bytes()
}

func UserID(id int32) []byte { return i32Packet(ServerUserID, id) }
func SendMessage(m Message) []byte {
	return Packet(ServerSendMessage, writeMessage(new(Writer), m).Bytes())
}
func Pong() []byte                          { return emptyPacket(ServerPong) }
func Notification(msg string) []byte        { return strPacket(ServerNotification, msg) }
func ChannelJoinSuccess(name string) []byte { return strPacket(ServerChannelJoinSucc, name) }
func ChannelKick(name string) []byte        { return strPacket(ServerChannelKick, name) }
func Privileges(p int32) []byte             { return i32Packet(ServerPrivileges, p) }
func FriendsList(ids []int32) []byte {
	return Packet(ServerFriendsList, new(Writer).I32List(ids).Bytes())
}
func ProtocolVersion() []byte         { return i32Packet(ServerProtocolVersion, ProtocolVersionNumber) }
func Restart(ms int32) []byte         { return i32Packet(ServerRestart, ms) }
func ChannelInfoEnd() []byte          { return emptyPacket(ServerChannelInfoEnd) }
func SilenceEnd(seconds int32) []byte { return i32Packet(ServerSilenceEnd, seconds) }
func AccountRestricted() []byte       { return emptyPacket(ServerAccountRestricted) }
func VersionUpdate() []byte           { return emptyPacket(ServerVersionUpdate) }

// UserLogout tells clients that userID went offline.
func UserLogout(userID int32) []byte {
	return Packet(ServerUserLogout, new(Writer).I32(userID).U8(0).Bytes())
}

// ChannelInfo announces a channel and its player count.
func ChannelInfo(name, topic string, players uint16) []byte {
	return Packet(ServerChannelInfo, channelPayload(name, topic, players))
}

// ChannelAutoJoin announces a channel the client should join on its own.
func ChannelAutoJoin(name, topic string, players uint16) []byte {
	return Packet(ServerChannelAutoJoin, channelPayload(name, topic, players))
}

// MainMenuIcon sets the main menu image and its click target.
func MainMenuIcon(iconURL, onclickURL string) []byte {
	return strPacket(ServerMainMenuIcon, iconURL+"|"+onclickURL)
}

// UserDMBlocked tells the sender that recipient refuses DMs from non-friends.
func UserDMBlocked(recipient string) []byte {
	return Packet(ServerUserDMBlocked, writeMessage(new(Writer), Message{Recipient: recipient}).Bytes())
}

// Stats encodes USER_STATS. pp does not fit in u16 above 65535, so the client
// reads it from ranked_score instead.
func Stats(s UserStats) []byte {
	ranked, pp := s.RankedScore, s.PP
	if pp > 65535 {
		ranked, pp = int64(pp), 0
	}
	w := new(Writer).I32(s.UserID).U8(s.Action).String(s.InfoText).String(s.MapMD5).
		I32(s.Mods).U8(s.Mode).I32(s.MapID).I64(ranked).F32(s.Accuracy).
		I32(s.PlayCount).I64(s.TotalScore).I32(s.Rank).U16(uint16(pp))
	return Packet(ServerUserStats, w.Bytes())
}

// Presence encodes USER_PRESENCE.
func Presence(p UserPresence) []byte {
	w := new(Writer).I32(p.UserID).String(p.Name).U8(uint8(int16(p.UTCOffset) + 24)).
		U8(p.CountryCode).U8(p.BanchoPrivileges | p.Mode<<5).
		F32(p.Longitude).F32(p.Latitude).I32(p.Rank)
	return Packet(ServerUserPresence, w.Bytes())
}
