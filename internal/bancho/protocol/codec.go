// Package protocol encodes and decodes the Bancho v19 binary packet stream
// spoken by the osu! stable client.
package protocol

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// HeaderSize is the size of a packet header: u16 id, u8 compression, u32 length.
const HeaderSize = 7

// Frame is one packet as sliced out of a request body.
type Frame struct {
	ID      uint16
	Payload []byte
}

// ErrTruncated reports a body or payload that ends before its declared size.
var ErrTruncated = errors.New("bancho: truncated data")

// ReadFrames splits data into packets using each header's length. It returns
// the frames read before the first malformed one together with the error, so
// callers can still serve a body with a broken tail.
func ReadFrames(data []byte) ([]Frame, error) {
	var frames []Frame
	for off := 0; off < len(data); {
		if len(data)-off < HeaderSize {
			return frames, fmt.Errorf("%w: %d trailing header bytes", ErrTruncated, len(data)-off)
		}
		id := binary.LittleEndian.Uint16(data[off:])
		length := binary.LittleEndian.Uint32(data[off+3:])
		off += HeaderSize
		if uint64(length) > uint64(len(data)-off) {
			return frames, fmt.Errorf("%w: packet %d declares %d bytes, %d left", ErrTruncated, id, length, len(data)-off)
		}
		end := off + int(length)
		frames = append(frames, Frame{ID: id, Payload: data[off:end:end]})
		off = end
	}
	return frames, nil
}

// WritePacket appends one packet (header and payload) to dst.
func WritePacket(dst *bytes.Buffer, id uint16, payload []byte) {
	var hdr [HeaderSize]byte
	binary.LittleEndian.PutUint16(hdr[0:], id)
	binary.LittleEndian.PutUint32(hdr[3:], uint32(len(payload)))
	dst.Write(hdr[:])
	dst.Write(payload)
}

// Packet returns one encoded packet.
func Packet(id uint16, payload []byte) []byte {
	var b bytes.Buffer
	b.Grow(HeaderSize + len(payload))
	WritePacket(&b, id, payload)
	return b.Bytes()
}

// Reader decodes Bancho primitives from a payload. The first failure is sticky:
// later reads return zero values and Err reports it.
type Reader struct {
	b   []byte
	off int
	err error
}

// NewReader returns a Reader over payload.
func NewReader(payload []byte) *Reader { return &Reader{b: payload} }

// Err returns the first decoding error.
func (r *Reader) Err() error { return r.err }

// Remaining returns the number of unread bytes.
func (r *Reader) Remaining() int { return len(r.b) - r.off }

func (r *Reader) take(n int) []byte {
	if r.err != nil {
		return nil
	}
	if n < 0 || r.Remaining() < n {
		r.err = ErrTruncated
		return nil
	}
	p := r.b[r.off : r.off+n]
	r.off += n
	return p
}

func (r *Reader) U8() uint8 {
	if p := r.take(1); p != nil {
		return p[0]
	}
	return 0
}

func (r *Reader) I8() int8 { return int8(r.U8()) }

func (r *Reader) U16() uint16 {
	if p := r.take(2); p != nil {
		return binary.LittleEndian.Uint16(p)
	}
	return 0
}

func (r *Reader) I16() int16 { return int16(r.U16()) }

func (r *Reader) U32() uint32 {
	if p := r.take(4); p != nil {
		return binary.LittleEndian.Uint32(p)
	}
	return 0
}

func (r *Reader) I32() int32 { return int32(r.U32()) }

func (r *Reader) I64() int64 {
	if p := r.take(8); p != nil {
		return int64(binary.LittleEndian.Uint64(p))
	}
	return 0
}

func (r *Reader) F32() float32 { return math.Float32frombits(r.U32()) }

func (r *Reader) uleb128() int {
	var v uint64
	for shift := 0; ; shift += 7 {
		if shift > 28 {
			if r.err == nil {
				r.err = errors.New("bancho: uleb128 too long")
			}
			return 0
		}
		b := r.U8()
		if r.err != nil {
			return 0
		}
		v |= uint64(b&0x7f) << shift
		if b&0x80 == 0 {
			return int(v)
		}
	}
}

// String reads 0x00 (empty) or 0x0B + ULEB128 length + UTF-8 bytes.
func (r *Reader) String() string {
	switch prefix := r.U8(); {
	case r.err != nil, prefix == 0x00:
		return ""
	case prefix == 0x0B:
		n := r.uleb128()
		return string(r.take(n))
	default:
		r.err = fmt.Errorf("bancho: bad string prefix 0x%02x", prefix)
		return ""
	}
}

// I32List reads u16 count followed by count i32 values.
func (r *Reader) I32List() []int32 {
	n := int(r.U16())
	if r.err != nil || r.Remaining() < n*4 {
		if r.err == nil {
			r.err = ErrTruncated
		}
		return nil
	}
	out := make([]int32, n)
	for i := range out {
		out[i] = r.I32()
	}
	return out
}

// Writer encodes Bancho primitives into a payload.
type Writer struct{ b []byte }

// Bytes returns the encoded payload.
func (w *Writer) Bytes() []byte { return w.b }

func (w *Writer) U8(v uint8) *Writer   { w.b = append(w.b, v); return w }
func (w *Writer) I8(v int8) *Writer    { return w.U8(uint8(v)) }
func (w *Writer) U16(v uint16) *Writer { w.b = binary.LittleEndian.AppendUint16(w.b, v); return w }
func (w *Writer) I16(v int16) *Writer  { return w.U16(uint16(v)) }
func (w *Writer) U32(v uint32) *Writer { w.b = binary.LittleEndian.AppendUint32(w.b, v); return w }
func (w *Writer) I32(v int32) *Writer  { return w.U32(uint32(v)) }
func (w *Writer) I64(v int64) *Writer {
	w.b = binary.LittleEndian.AppendUint64(w.b, uint64(v))
	return w
}
func (w *Writer) F32(v float32) *Writer { return w.U32(math.Float32bits(v)) }

func (w *Writer) String(s string) *Writer {
	if s == "" {
		return w.U8(0x00)
	}
	w.U8(0x0B)
	for n := uint64(len(s)); ; {
		b := byte(n & 0x7f)
		n >>= 7
		if n == 0 {
			w.U8(b)
			break
		}
		w.U8(b | 0x80)
	}
	w.b = append(w.b, s...)
	return w
}

func (w *Writer) I32List(vs []int32) *Writer {
	w.U16(uint16(len(vs)))
	for _, v := range vs {
		w.I32(v)
	}
	return w
}
