// Package rijndael implements Rijndael with a 256-bit block, which the osu!
// client uses to encrypt score submissions. crypto/aes only supports the
// 128-bit block that AES standardised.
package rijndael

import (
	"errors"
	"fmt"
)

// BlockSize is the Rijndael-256 block size in bytes.
const BlockSize = 32

var (
	ErrKeySize     = errors.New("rijndael: key must be 16, 24 or 32 bytes")
	ErrIVSize      = errors.New("rijndael: IV must be 32 bytes")
	ErrBlockSize   = errors.New("rijndael: ciphertext is not a multiple of the block size")
	ErrInvalidPad  = errors.New("rijndael: invalid PKCS7 padding")
	errUnsupported = errors.New("rijndael: unsupported block size")
)

var sbox, invSbox [256]byte

func init() {
	// Build the S-box from GF(2^8) inverses and the affine transform rather
	// than pasting 512 opaque bytes.
	p, q := byte(1), byte(1)
	for {
		p = p ^ (p << 1) ^ boolByte(p&0x80 != 0)*0x1b // p *= 3
		q ^= q << 1                                   // q /= 3
		q ^= q << 2
		q ^= q << 4
		if q&0x80 != 0 {
			q ^= 0x09
		}
		x := q ^ rotl8(q, 1) ^ rotl8(q, 2) ^ rotl8(q, 3) ^ rotl8(q, 4) ^ 0x63
		sbox[p] = x
		if p == 1 {
			break
		}
	}
	sbox[0] = 0x63
	for i, v := range sbox {
		invSbox[v] = byte(i)
	}
}

func boolByte(b bool) byte {
	if b {
		return 1
	}
	return 0
}

func rotl8(x byte, n uint) byte { return x<<n | x>>(8-n) }

func xtime(b byte) byte { return b<<1 ^ boolByte(b&0x80 != 0)*0x1b }

func gmul(a, b byte) byte {
	var p byte
	for b != 0 {
		if b&1 != 0 {
			p ^= a
		}
		a = xtime(a)
		b >>= 1
	}
	return p
}

// cipher is Rijndael for nb 4-byte columns per block (4 = AES, 8 = Rijndael-256).
type cipher struct {
	nb, nr int
	shifts [4]int
	rk     [][4]byte // round key words; nb*(nr+1) of them
}

func newCipher(key []byte, nb int) (*cipher, error) {
	nk := len(key) / 4
	if len(key)%4 != 0 || nk < 4 || nk > 8 || nk == 5 || nk == 7 {
		return nil, ErrKeySize
	}
	c := &cipher{nb: nb, nr: max(nk, nb) + 6}
	switch nb {
	case 4:
		c.shifts = [4]int{0, 1, 2, 3}
	case 8:
		c.shifts = [4]int{0, 1, 3, 4}
	default:
		return nil, errUnsupported
	}

	total := nb * (c.nr + 1)
	c.rk = make([][4]byte, total)
	for i := range nk {
		copy(c.rk[i][:], key[4*i:])
	}
	rcon := byte(1)
	for i := nk; i < total; i++ {
		t := c.rk[i-1]
		switch {
		case i%nk == 0:
			t = [4]byte{sbox[t[1]] ^ rcon, sbox[t[2]], sbox[t[3]], sbox[t[0]]}
			rcon = xtime(rcon)
		case nk > 6 && i%nk == 4:
			t = [4]byte{sbox[t[0]], sbox[t[1]], sbox[t[2]], sbox[t[3]]}
		}
		for j := range 4 {
			c.rk[i][j] = c.rk[i-nk][j] ^ t[j]
		}
	}
	return c, nil
}

func (c *cipher) blockSize() int { return 4 * c.nb }

// The state is column-major: byte r of column col is s[4*col+r].

func (c *cipher) addRoundKey(s []byte, round int) {
	for col := range c.nb {
		w := c.rk[round*c.nb+col]
		for r := range 4 {
			s[4*col+r] ^= w[r]
		}
	}
}

func (c *cipher) shiftRows(s []byte, inverse bool) {
	var tmp [BlockSize]byte
	copy(tmp[:], s)
	for r := 1; r < 4; r++ {
		for col := range c.nb {
			src := (col + c.shifts[r]) % c.nb
			if inverse {
				src = (col - c.shifts[r] + c.nb) % c.nb
			}
			s[4*col+r] = tmp[4*src+r]
		}
	}
}

func (c *cipher) mixColumns(s []byte) {
	for col := range c.nb {
		a := s[4*col : 4*col+4]
		a0, a1, a2, a3 := a[0], a[1], a[2], a[3]
		a[0] = xtime(a0) ^ xtime(a1) ^ a1 ^ a2 ^ a3
		a[1] = a0 ^ xtime(a1) ^ xtime(a2) ^ a2 ^ a3
		a[2] = a0 ^ a1 ^ xtime(a2) ^ xtime(a3) ^ a3
		a[3] = xtime(a0) ^ a0 ^ a1 ^ a2 ^ xtime(a3)
	}
}

func (c *cipher) invMixColumns(s []byte) {
	for col := range c.nb {
		a := s[4*col : 4*col+4]
		a0, a1, a2, a3 := a[0], a[1], a[2], a[3]
		a[0] = gmul(a0, 14) ^ gmul(a1, 11) ^ gmul(a2, 13) ^ gmul(a3, 9)
		a[1] = gmul(a0, 9) ^ gmul(a1, 14) ^ gmul(a2, 11) ^ gmul(a3, 13)
		a[2] = gmul(a0, 13) ^ gmul(a1, 9) ^ gmul(a2, 14) ^ gmul(a3, 11)
		a[3] = gmul(a0, 11) ^ gmul(a1, 13) ^ gmul(a2, 9) ^ gmul(a3, 14)
	}
}

func subBytes(s []byte, box *[256]byte) {
	for i, b := range s {
		s[i] = box[b]
	}
}

func (c *cipher) encrypt(dst, src []byte) {
	s := dst[:c.blockSize()]
	copy(s, src)
	c.addRoundKey(s, 0)
	for round := 1; round < c.nr; round++ {
		subBytes(s, &sbox)
		c.shiftRows(s, false)
		c.mixColumns(s)
		c.addRoundKey(s, round)
	}
	subBytes(s, &sbox)
	c.shiftRows(s, false)
	c.addRoundKey(s, c.nr)
}

func (c *cipher) decrypt(dst, src []byte) {
	s := dst[:c.blockSize()]
	copy(s, src)
	c.addRoundKey(s, c.nr)
	for round := c.nr - 1; round > 0; round-- {
		c.shiftRows(s, true)
		subBytes(s, &invSbox)
		c.addRoundKey(s, round)
		c.invMixColumns(s)
	}
	c.shiftRows(s, true)
	subBytes(s, &invSbox)
	c.addRoundKey(s, 0)
}

// EncryptCBC pads plaintext with PKCS7 and encrypts it with Rijndael-256-CBC.
func EncryptCBC(key, iv, plaintext []byte) ([]byte, error) {
	c, err := newCipher(key, 8)
	if err != nil {
		return nil, err
	}
	if len(iv) != BlockSize {
		return nil, ErrIVSize
	}
	pad := BlockSize - len(plaintext)%BlockSize
	buf := make([]byte, len(plaintext)+pad)
	copy(buf, plaintext)
	for i := len(plaintext); i < len(buf); i++ {
		buf[i] = byte(pad)
	}
	prev := iv
	for off := 0; off < len(buf); off += BlockSize {
		blk := buf[off : off+BlockSize]
		for i := range blk {
			blk[i] ^= prev[i]
		}
		c.encrypt(blk, blk)
		prev = blk
	}
	return buf, nil
}

// DecryptCBC decrypts Rijndael-256-CBC ciphertext and strips PKCS7 padding.
func DecryptCBC(key, iv, ciphertext []byte) ([]byte, error) {
	c, err := newCipher(key, 8)
	if err != nil {
		return nil, err
	}
	if len(iv) != BlockSize {
		return nil, ErrIVSize
	}
	if len(ciphertext) == 0 || len(ciphertext)%BlockSize != 0 {
		return nil, ErrBlockSize
	}
	out := make([]byte, len(ciphertext))
	prev := iv
	for off := 0; off < len(ciphertext); off += BlockSize {
		blk := out[off : off+BlockSize]
		c.decrypt(blk, ciphertext[off:off+BlockSize])
		for i := range blk {
			blk[i] ^= prev[i]
		}
		prev = ciphertext[off : off+BlockSize]
	}
	pad := int(out[len(out)-1])
	if pad == 0 || pad > BlockSize {
		return nil, fmt.Errorf("%w: pad byte %d", ErrInvalidPad, pad)
	}
	for _, b := range out[len(out)-pad:] {
		if int(b) != pad {
			return nil, ErrInvalidPad
		}
	}
	return out[:len(out)-pad], nil
}
