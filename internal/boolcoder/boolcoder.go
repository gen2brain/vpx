// Package boolcoder is the boolean entropy decoder shared by VP8 and VP9.
package boolcoder

import (
	"encoding/binary"
)

var normShift = [256]uint8{
	8, 7, 6, 6, 5, 5, 5, 5, 4, 4, 4, 4, 4, 4, 4, 4,
	3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3,
	2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2,
	2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2,
	1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1,
	1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1,
	1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1,
	1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
}

var rngNorm = [256]uint8{
	255, 127, 127, 191, 127, 159, 191, 223, 127, 143, 159, 175, 191, 207, 223, 239,
	127, 135, 143, 151, 159, 167, 175, 183, 191, 199, 207, 215, 223, 231, 239, 247,
	127, 131, 135, 139, 143, 147, 151, 155, 159, 163, 167, 171, 175, 179, 183, 187,
	191, 195, 199, 203, 207, 211, 215, 219, 223, 227, 231, 235, 239, 243, 247, 251,
	127, 129, 131, 133, 135, 137, 139, 141, 143, 145, 147, 149, 151, 153, 155, 157,
	159, 161, 163, 165, 167, 169, 171, 173, 175, 177, 179, 181, 183, 185, 187, 189,
	191, 193, 195, 197, 199, 201, 203, 205, 207, 209, 211, 213, 215, 217, 219, 221,
	223, 225, 227, 229, 231, 233, 235, 237, 239, 241, 243, 245, 247, 249, 251, 253,
	127, 128, 129, 130, 131, 132, 133, 134, 135, 136, 137, 138, 139, 140, 141, 142,
	143, 144, 145, 146, 147, 148, 149, 150, 151, 152, 153, 154, 155, 156, 157, 158,
	159, 160, 161, 162, 163, 164, 165, 166, 167, 168, 169, 170, 171, 172, 173, 174,
	175, 176, 177, 178, 179, 180, 181, 182, 183, 184, 185, 186, 187, 188, 189, 190,
	191, 192, 193, 194, 195, 196, 197, 198, 199, 200, 201, 202, 203, 204, 205, 206,
	207, 208, 209, 210, 211, 212, 213, 214, 215, 216, 217, 218, 219, 220, 221, 222,
	223, 224, 225, 226, 227, 228, 229, 230, 231, 232, 233, 234, 235, 236, 237, 238,
	239, 240, 241, 242, 243, 244, 245, 246, 247, 248, 249, 250, 251, 252, 253, 254,
}

const boolBits = 56

// Decoder reads booleans coded at a given probability out of 256.
type Decoder struct {
	value uint64
	rng   uint32
	bits  int
	buf   []byte
	pos   int
	max   int
	eof   bool
}

// Init starts decoding b.
func (d *Decoder) Init(b []byte) {
	d.value = 0
	d.rng = 254
	d.bits = -8
	d.buf = b
	d.pos = 0
	d.eof = false

	d.max = 0
	if len(b) >= 8 {
		d.max = len(b) - 7
	}

	d.load()
}

func (d *Decoder) load() {
	if d.pos < d.max {
		d.value |= binary.BigEndian.Uint64(d.buf[d.pos:]) >> 8 << (uint(-d.bits) & 63)
		d.pos += boolBits / 8
		d.bits += boolBits

		return
	}

	d.loadFinal()
}

//go:noinline
func (d *Decoder) loadFinal() {
	switch {
	case d.pos < len(d.buf):
		d.value |= uint64(d.buf[d.pos]) << (uint(48-d.bits) & 63)
		d.bits += 8
		d.pos++
	case !d.eof:
		d.bits += 8
		d.eof = true
	default:
		d.bits = 0
	}
}

// Fill makes at least one more read safe for BitFast.
func (d *Decoder) Fill() {
	if d.bits < 0 {
		d.load()
	}
}

// Overrun reports whether a read has gone past the end of the data.
func (d *Decoder) Overrun() bool {
	return d.eof
}

// BitFast reads one boolean after a Fill.
func (d *Decoder) BitFast(prob uint32) int {
	if debug && d.bits < 0 {
		panic("boolcoder: fast read without fill")
	}

	r := d.rng
	split := r * prob >> 8

	bit := 0

	if uint32(d.value>>56) > split {
		bit = 1
		r -= split
		d.value -= uint64(split+1) << 56
	} else {
		r = split + 1
	}

	shift := uint(normShift[r])
	d.bits -= int(shift)
	d.rng = uint32(rngNorm[r])
	d.value <<= shift

	return bit
}

// Bit reads one boolean.
func (d *Decoder) Bit(prob uint8) int {
	d.Fill()

	return d.BitFast(uint32(prob))
}

// Flag reads one boolean at even probability.
func (d *Decoder) Flag() bool {
	return d.Bit(0x80) != 0
}

// Literal reads an n bit unsigned value, most significant bit first.
func (d *Decoder) Literal(n int) uint32 {
	var v uint32

	for n > 0 {
		n--
		v |= uint32(d.Bit(0x80)) << uint(n)
	}

	return v
}

// Signed negates v when a boolean at even probability is set.
func (d *Decoder) Signed(v int32) int32 {
	d.Fill()

	return d.SignedFast(v)
}

// SignedFast is Signed after a Fill.
func (d *Decoder) SignedFast(v int32) int32 {
	if debug && d.bits < 0 {
		panic("boolcoder: fast read without fill")
	}

	split := d.rng >> 1
	mask := int32(split-uint32(d.value>>56)) >> 31

	d.bits--
	d.rng += uint32(mask)
	d.rng |= 1
	d.value -= uint64((split+1)&uint32(mask)) << 56
	d.value <<= 1

	return (v ^ mask) - mask
}

// Tree reads a symbol coded with a tree whose leaves are stored negated.
func (d *Decoder) Tree(tree []int8, probs []uint8) int {
	i := 0
	for {
		i = int(tree[i+d.Bit(probs[i>>1])])
		if i <= 0 {
			return -i
		}
	}
}

// Len returns the length of the data being decoded.
func (d *Decoder) Len() int {
	return len(d.buf)
}
