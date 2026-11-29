package vp8

import (
	"math/rand/v2"
	"testing"
)

func randomBuf(r *rand.Rand, n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r.UintN(256))
	}

	return b
}

func skewedProbs(r *rand.Rand, n int) []byte {
	out := make([]byte, n)
	for i := range out {
		t := r.IntN(numBlockTypes)
		b := r.IntN(numBands)
		c := r.IntN(numCtx)
		out[i] = coeffProbs[t][b][c][r.IntN(numProbas)]
	}

	return out
}

func BenchmarkBoolDecLoop(b *testing.B) {
	const run = 1 << 13

	buf := randomBuf(rand.New(rand.NewPCG(7, 8)), 1<<20)
	probs := skewedProbs(rand.New(rand.NewPCG(9, 10)), 256)

	var d boolDec

	d.Init(buf)

	b.ReportAllocs()

	sink := 0

	for i := 0; b.Loop(); i++ {
		if i%run == 0 {
			d.Init(buf)
		}

		sink += int(probs[i&255])
	}

	boolSink = sink
}

var boolSink int

func BenchmarkBoolDecGetBit(b *testing.B) {
	const run = 1 << 13

	buf := randomBuf(rand.New(rand.NewPCG(7, 8)), 1<<20)
	probs := skewedProbs(rand.New(rand.NewPCG(9, 10)), 256)

	var d boolDec

	d.Init(buf)

	b.ReportAllocs()

	for i := 0; b.Loop(); i++ {
		if i%run == 0 {
			d.Init(buf)
		}

		d.Bit(probs[i&255])
	}
}

func TestBoolEncRoundTrip(t *testing.T) {
	rng := rand.New(rand.NewPCG(31, 32))

	for _, n := range []int{1, 2, 7, 64, 100000} {
		bits := make([]int, n)
		probs := make([]uint8, n)

		for i := range bits {
			bits[i] = rng.IntN(2)
			probs[i] = uint8(rng.IntN(255) + 1)
		}

		var e boolEnc

		e.init(nil)

		for i := range bits {
			e.putBit(bits[i], probs[i])
		}

		var d boolDec

		d.Init(e.finish())

		for i := range bits {
			if got := d.Bit(probs[i]); got != bits[i] {
				t.Fatalf("n=%d: bit %d decoded as %d, want %d", n, i, got, bits[i])
			}
		}

		if d.Overrun() {
			t.Errorf("n=%d: decoder ran past the end of what the encoder wrote", n)
		}
	}
}

func TestBoolEncCarry(t *testing.T) {
	var e boolEnc

	e.init(nil)

	for range 4096 {
		e.putBit(1, 254)
	}

	e.putBit(0, 2)

	var d boolDec

	d.Init(e.finish())

	for i := range 4096 {
		if got := d.Bit(254); got != 1 {
			t.Fatalf("bit %d decoded as %d, want 1", i, got)
		}
	}

	if got := d.Bit(2); got != 0 {
		t.Fatalf("last bit decoded as %d, want 0", got)
	}
}

func TestBoolEncUniform(t *testing.T) {
	rng := rand.New(rand.NewPCG(33, 34))

	values := make([]uint32, 500)

	var e boolEnc

	e.init(nil)

	for i := range values {
		values[i] = rng.Uint32() & 0xfff
		e.putBits(values[i], 12)
	}

	var d boolDec

	d.Init(e.finish())

	for i, want := range values {
		if got := d.Literal(12); got != want {
			t.Fatalf("value %d: %#x, want %#x", i, got, want)
		}
	}
}
