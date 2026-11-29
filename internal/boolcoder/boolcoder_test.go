package boolcoder

import (
	"math/rand/v2"
	"testing"
)

type boolRef struct {
	buf   []byte
	pos   int
	value uint32
	rng   uint32
	count int
}

func (d *boolRef) byteAt() uint32 {
	if d.pos >= len(d.buf) {
		d.pos++

		return 0
	}

	b := d.buf[d.pos]
	d.pos++

	return uint32(b)
}

func (d *boolRef) init(b []byte) {
	d.buf = b
	d.pos = 0
	d.value = d.byteAt()<<8 | d.byteAt()
	d.rng = 255
	d.count = 0
}

func (d *boolRef) getBit(prob uint8) int {
	split := 1 + (d.rng-1)*uint32(prob)>>8
	bigsplit := split << 8

	retval := 0
	rng := split

	if d.value >= bigsplit {
		retval = 1
		rng = d.rng - split
		d.value -= bigsplit
	}

	for rng < 128 {
		d.value <<= 1
		rng <<= 1

		d.count++
		if d.count == 8 {
			d.count = 0
			d.value |= d.byteAt()
		}
	}

	d.rng = rng

	return retval
}

func (d *boolRef) getBits(n int) uint32 {
	var v uint32

	for n > 0 {
		n--
		v |= uint32(d.getBit(0x80)) << uint(n)
	}

	return v
}

func randomBuf(r *rand.Rand, n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r.UintN(256))
	}

	return b
}

func TestBoolDecMatchesReference(t *testing.T) {
	const (
		size    = 4096
		decodes = 1000
	)

	for seed := range uint64(64) {
		r := rand.New(rand.NewPCG(seed, 0x9d012a))
		buf := randomBuf(r, size)

		var got Decoder

		var want boolRef

		got.Init(buf)
		want.init(buf)

		for i := range decodes {
			prob := uint8(r.UintN(256))

			g, w := got.Bit(prob), want.getBit(prob)
			if g != w {
				t.Fatalf("seed %d decode %d prob %d: bit %d, want %d", seed, i, prob, g, w)
			}
		}
	}
}

func TestBoolDecGetBits(t *testing.T) {
	for seed := range uint64(16) {
		r := rand.New(rand.NewPCG(seed, 1))
		buf := randomBuf(r, 4096)

		var got Decoder

		var want boolRef

		got.Init(buf)
		want.init(buf)

		for i := range 300 {
			n := 1 + int(r.UintN(8))

			g, w := got.Literal(n), want.getBits(n)
			if g != w {
				t.Fatalf("seed %d read %d of %d bits: %d, want %d", seed, i, n, g, w)
			}
		}
	}
}

func TestBoolDecGetSigned(t *testing.T) {
	for seed := range uint64(16) {
		r := rand.New(rand.NewPCG(seed, 2))
		buf := randomBuf(r, 4096)

		var folded, plain Decoder

		folded.Init(buf)
		plain.Init(buf)

		folded.Bit(0x80)
		plain.Bit(0x80)

		for i := range 500 {
			v := int32(r.UintN(2048))

			got := folded.Signed(v)

			want := v
			if plain.Bit(0x80) != 0 {
				want = -v
			}

			if got != want {
				t.Fatalf("seed %d decode %d of %d: %d, want %d", seed, i, v, got, want)
			}

			if folded.value != plain.value || folded.rng != plain.rng ||
				folded.bits != plain.bits || folded.pos != plain.pos {
				t.Fatalf("seed %d decode %d: state diverged", seed, i)
			}
		}
	}
}

func TestBoolDecTruncated(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))

	for n := range 16 {
		buf := randomBuf(r, n)

		var d Decoder

		d.Init(buf)

		for range 200 {
			d.Bit(0x80)
		}

		if !d.eof {
			t.Errorf("length %d: not at eof after 200 decodes", n)
		}
	}
}

func TestBoolDecNoAlloc(t *testing.T) {
	buf := randomBuf(rand.New(rand.NewPCG(5, 6)), 4096)

	var d Decoder

	n := testing.AllocsPerRun(100, func() {
		d.Init(buf)

		for range 1000 {
			d.Bit(0x80)
		}
	})

	if n != 0 {
		t.Errorf("%v allocations, want 0", n)
	}
}

func TestBoolDecGetSignedUnsettled(t *testing.T) {
	buf := []byte{0x00, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88}

	var folded, plain Decoder

	folded.Init(buf)
	plain.Init(buf)

	folded.Signed(1)
	plain.Bit(0x80)

	if folded.rng == plain.rng {
		t.Error("folded sign read agrees on an unsettled range; the precondition can be dropped")
	}
}
