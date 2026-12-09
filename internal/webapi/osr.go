package webapi

import (
	"bytes"
	"encoding/binary"
	"time"
)

// OSRHeader is everything in a .osr file besides the LZMA replay frames.
type OSRHeader struct {
	Mode          uint8 // osu!api ruleset_id (0..3)
	Version       int32
	MapMD5        string
	PlayerName    string
	ReplayMD5     string
	N300          uint16
	N100          uint16
	N50           uint16
	NGeki         uint16
	NKatu         uint16
	NMiss         uint16
	Score         int32
	MaxCombo      uint16
	Perfect       bool
	Mods          int32
	PlayedAt      time.Time
	OnlineScoreID int64
}

// osrVersion is the client version written into served replays.
const osrVersion int32 = 20240101

// windowsEpochTicks is 0001-01-01 to 1970-01-01 in 100 ns ticks (.NET DateTime).
const windowsEpochTicks = 621355968000000000

// EncodeOSR builds a .osr file from h and the LZMA-compressed frames the
// client uploaded, following https://osu.ppy.sh/wiki/en/Client/File_formats/osr_(file_format).
func EncodeOSR(h OSRHeader, lzmaFrames []byte) []byte {
	var b bytes.Buffer
	le := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }

	b.WriteByte(h.Mode)
	le(h.Version)
	writeOsuString(&b, h.MapMD5)
	writeOsuString(&b, h.PlayerName)
	writeOsuString(&b, h.ReplayMD5)
	le([]uint16{h.N300, h.N100, h.N50, h.NGeki, h.NKatu, h.NMiss})
	le(h.Score)
	le(h.MaxCombo)
	if h.Perfect {
		b.WriteByte(1)
	} else {
		b.WriteByte(0)
	}
	le(h.Mods)
	writeOsuString(&b, "") // life bar graph
	le(h.PlayedAt.UnixNano()/100 + windowsEpochTicks)
	le(int32(len(lzmaFrames)))
	b.Write(lzmaFrames)
	le(h.OnlineScoreID)
	return b.Bytes()
}

// writeOsuString writes 0x00 for an empty string, else 0x0b, the ULEB128
// byte length and the UTF-8 bytes.
func writeOsuString(b *bytes.Buffer, s string) {
	if s == "" {
		b.WriteByte(0x00)
		return
	}
	b.WriteByte(0x0b)
	b.Write(binary.AppendUvarint(nil, uint64(len(s))))
	b.WriteString(s)
}
