package rijndael

import (
	"bytes"
	"crypto/aes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
)

func seq(n int, start byte) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = start + byte(i)
	}
	return b
}

func TestSboxKnownValues(t *testing.T) {
	for in, want := range map[byte]byte{0x00: 0x63, 0x01: 0x7c, 0x53: 0xed, 0xff: 0x16} {
		if sbox[in] != want {
			t.Errorf("sbox[%#x] = %#x, want %#x", in, sbox[in], want)
		}
		if invSbox[want] != in {
			t.Errorf("invSbox[%#x] = %#x, want %#x", want, invSbox[want], in)
		}
	}
}

// With 4 columns the same code is AES, so crypto/aes checks the key schedule,
// S-box, MixColumns and round structure that Rijndael-256 shares.
func TestNb4MatchesAES(t *testing.T) {
	for _, keyLen := range []int{16, 24, 32} {
		key := make([]byte, keyLen)
		rand.Read(key)
		ref, err := aes.NewCipher(key)
		if err != nil {
			t.Fatal(err)
		}
		c, err := newCipher(key, 4)
		if err != nil {
			t.Fatal(err)
		}
		for range 20 {
			pt := make([]byte, 16)
			rand.Read(pt)
			want := make([]byte, 16)
			ref.Encrypt(want, pt)
			got := make([]byte, 16)
			c.encrypt(got, pt)
			if !bytes.Equal(got, want) {
				t.Fatalf("key %d: encrypt %x = %x, want %x", keyLen, pt, got, want)
			}
			back := make([]byte, 16)
			c.decrypt(back, got)
			if !bytes.Equal(back, pt) {
				t.Fatalf("key %d: decrypt roundtrip %x != %x", keyLen, back, pt)
			}
		}
	}
}

// FIPS-197 Appendix C.3 (AES-256) through the generic code.
func TestNb4FIPS197Vector(t *testing.T) {
	c, err := newCipher(seq(32, 0), 4)
	if err != nil {
		t.Fatal(err)
	}
	pt := []byte{0x00, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88, 0x99, 0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}
	want := []byte{0x8e, 0xa2, 0xb7, 0xca, 0x51, 0x67, 0x45, 0xbf, 0xea, 0xfc, 0x49, 0x90, 0x4b, 0x49, 0x60, 0x89}
	got := make([]byte, 16)
	c.encrypt(got, pt)
	if !bytes.Equal(got, want) {
		t.Fatalf("got %x, want %x", got, want)
	}
}

func TestShiftRowsNb8Offsets(t *testing.T) {
	c, err := newCipher(seq(32, 0), 8)
	if err != nil {
		t.Fatal(err)
	}
	s := seq(32, 0)
	c.shiftRows(s, false)
	for col := range 8 {
		for r, shift := range []int{0, 1, 3, 4} {
			want := byte(4*((col+shift)%8) + r)
			if s[4*col+r] != want {
				t.Fatalf("row %d col %d = %d, want %d", r, col, s[4*col+r], want)
			}
		}
	}
	c.shiftRows(s, true)
	if !bytes.Equal(s, seq(32, 0)) {
		t.Fatalf("inverse shiftRows did not restore state: %v", s)
	}
}

// Vectors from py3rijndael 0.3.3, the library bancho.py decrypts scores with.
func TestPy3RijndaelVectors(t *testing.T) {
	c, err := newCipher(seq(32, 0), 8)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]byte, 32)
	c.encrypt(got, seq(32, 0))
	if want := "623d2bd4ca3796dc3d02ecf2f37fb637fd3da58509cebb67ab9265b04db51e7d"; hex.EncodeToString(got) != want {
		t.Errorf("block: got %x, want %s", got, want)
	}

	key, _ := base64.StdEncoding.DecodeString("qBS8uRhEIBsr8jr8vuY9uUpGFefYRL2HSTtrKhaI1tk=")
	c, err = newCipher(key, 8)
	if err != nil {
		t.Fatal(err)
	}
	pt := append([]byte("Mahdi"), bytes.Repeat([]byte{0x1b}, 27)...)
	c.encrypt(got, pt)
	if want := "Kc8C3vjf+EpLRmgTZ5ckWTzJ/6n7WBHW8pkByDscI/E="; base64.StdEncoding.EncodeToString(got) != want {
		t.Errorf("Mahdi: got %s, want %s", base64.StdEncoding.EncodeToString(got), want)
	}

	ct, err := EncryptCBC([]byte("osu!-scoreburgr---------20210520"), seq(32, 7), []byte("hello osu score data that is longer than one block!!"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "0a03761b07177a4e0f14d441fb76992d3c45812c2930e7750c3125ef3d1bcfa924b524b33e0136bc84f4ac4c5d8acd64db154e7204ed51c26ea9fd54fa706413"; hex.EncodeToString(ct) != want {
		t.Errorf("CBC: got %x, want %s", ct, want)
	}
}

func TestBlockRoundtrip(t *testing.T) {
	c, err := newCipher(seq(32, 0x40), 8)
	if err != nil {
		t.Fatal(err)
	}
	if c.nr != 14 || len(c.rk) != 8*15 {
		t.Fatalf("nr=%d words=%d, want 14 rounds and 120 words", c.nr, len(c.rk))
	}
	pt := seq(32, 0)
	ct := make([]byte, 32)
	c.encrypt(ct, pt)
	if bytes.Equal(ct, pt) {
		t.Fatal("encryption is the identity")
	}
	// A 256-bit block must not encrypt as two independent AES-like halves.
	ct2 := make([]byte, 32)
	pt2 := bytes.Clone(pt)
	pt2[0] ^= 1
	c.encrypt(ct2, pt2)
	if bytes.Equal(ct[16:], ct2[16:]) {
		t.Fatal("flipping a bit in the first half left the second half unchanged")
	}
	back := make([]byte, 32)
	c.decrypt(back, ct)
	if !bytes.Equal(back, pt) {
		t.Fatalf("roundtrip %x != %x", back, pt)
	}
}

func TestCBCRoundtrip(t *testing.T) {
	key := []byte("osu!-scoreburgr---------20210520")
	iv := seq(32, 7)
	for _, n := range []int{0, 1, 31, 32, 33, 64, 100, 1000} {
		pt := make([]byte, n)
		rand.Read(pt)
		ct, err := EncryptCBC(key, iv, pt)
		if err != nil {
			t.Fatal(err)
		}
		if len(ct)%BlockSize != 0 || len(ct) <= n {
			t.Fatalf("len %d: ciphertext length %d", n, len(ct))
		}
		got, err := DecryptCBC(key, iv, ct)
		if err != nil {
			t.Fatalf("len %d: %v", n, err)
		}
		if !bytes.Equal(got, pt) {
			t.Fatalf("len %d: roundtrip mismatch", n)
		}
	}
}

func TestCBCChaining(t *testing.T) {
	key, iv := seq(32, 1), seq(32, 2)
	pt := bytes.Repeat([]byte("A"), 64)
	ct, err := EncryptCBC(key, iv, pt)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(ct[:32], ct[32:64]) {
		t.Fatal("identical plaintext blocks produced identical ciphertext blocks")
	}
	ct2, _ := EncryptCBC(key, seq(32, 3), pt)
	if bytes.Equal(ct, ct2) {
		t.Fatal("IV does not affect ciphertext")
	}
}

func TestErrors(t *testing.T) {
	key, iv := seq(32, 0), seq(32, 0)
	if _, err := DecryptCBC(seq(20, 0), iv, make([]byte, 32)); !errors.Is(err, ErrKeySize) {
		t.Errorf("bad key: %v", err)
	}
	if _, err := EncryptCBC(key, seq(16, 0), nil); !errors.Is(err, ErrIVSize) {
		t.Errorf("bad iv: %v", err)
	}
	for _, n := range []int{0, 16, 33} {
		if _, err := DecryptCBC(key, iv, make([]byte, n)); !errors.Is(err, ErrBlockSize) {
			t.Errorf("len %d: %v", n, err)
		}
	}

	ct, _ := EncryptCBC(key, iv, []byte("hello"))
	ct[len(ct)-1] ^= 0xff // corrupts the last block, so padding fails
	if _, err := DecryptCBC(key, iv, ct); !errors.Is(err, ErrInvalidPad) {
		t.Errorf("corrupted padding: %v", err)
	}

	c, _ := newCipher(key, 8)
	for _, pad := range []byte{0, 33} {
		blk := bytes.Repeat([]byte{pad}, 32)
		for i := range blk {
			blk[i] ^= iv[i]
		}
		enc := make([]byte, 32)
		c.encrypt(enc, blk)
		if _, err := DecryptCBC(key, iv, enc); !errors.Is(err, ErrInvalidPad) {
			t.Errorf("pad byte %d: %v", pad, err)
		}
	}
}

// The osu! client sends base64(Rijndael-256-CBC(scoredata)) keyed by
// "osu!-scoreburgr---------" + osuver.
func TestOsuScoreFormat(t *testing.T) {
	osuver := "20210520"
	key := []byte("osu!-scoreburgr---------" + osuver)
	if len(key) != 32 {
		t.Fatalf("key length %d", len(key))
	}
	iv := make([]byte, 32)
	rand.Read(iv)
	data := "a5b99395a42bd55bc5eb1d2411cbdf8b:cookiezi :abc:2001:12:0:301:8:0:52310021:2385:True:SH:72:True:0:240101120000:20210520  "
	ct, err := EncryptCBC(key, iv, []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	wire := base64.StdEncoding.EncodeToString(ct)
	ivWire := base64.StdEncoding.EncodeToString(iv)

	rawCT, _ := base64.StdEncoding.DecodeString(wire)
	rawIV, _ := base64.StdEncoding.DecodeString(ivWire)
	got, err := DecryptCBC(key, rawIV, rawCT)
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Split(string(got), ":")
	if len(fields) != 18 || fields[0] != "a5b99395a42bd55bc5eb1d2411cbdf8b" || fields[12] != "SH" {
		t.Fatalf("decoded fields %q", fields)
	}

	if out, err := DecryptCBC([]byte("osu!-scoreburgr---------20210521"), rawIV, rawCT); err == nil && string(out) == data {
		t.Fatal("wrong key decrypted to the original plaintext")
	}
}
