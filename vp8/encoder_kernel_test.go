package vp8

import (
	"bytes"
	"math/rand/v2"
	"slices"
	"testing"
)

func TestSSEKernelMatchesScalar(t *testing.T) {
	if sseAsm == nil {
		t.Skip("no kernel compiled in")
	}

	r := rand.New(rand.NewPCG(15, 16))

	a := make([]byte, bps*24)
	b := make([]byte, bps*24)

	for iter := range 20000 {
		for i := range a {
			a[i] = uint8(r.IntN(256))
			b[i] = uint8(r.IntN(256))
		}

		size := [3]int{4, 8, 16}[r.IntN(3)]
		off := r.IntN(4)*bps + r.IntN(8)

		want := sseGo(a, b, off, size)
		got := sseAsm(a, b, off, size)

		if want != got {
			t.Fatalf("iter %d: sse(%d) = %d, want %d", iter, size, got, want)
		}
	}
}

func TestFTransformKernelMatchesScalar(t *testing.T) {
	if fTransformAsm == nil {
		t.Skip("no kernel compiled in")
	}

	r := rand.New(rand.NewPCG(17, 18))

	src := make([]byte, bps*8)
	ref := make([]byte, bps*8)

	var want, got [16]int16

	for iter := range 20000 {
		for i := range src {
			src[i] = uint8(r.IntN(256))
			ref[i] = uint8(r.IntN(256))
		}

		fTransformGo(src, ref, 0, 0, want[:])
		fTransformAsm(src, ref, 0, 0, got[:])

		if want != got {
			t.Fatalf("iter %d: fTransform = %v, want %v", iter, got, want)
		}
	}
}

func TestQuantizeKernelMatchesScalar(t *testing.T) {
	if quantizeAsm == nil {
		t.Skip("no kernel compiled in")
	}

	r := rand.New(rand.NewPCG(19, 20))

	var m qmatrix

	for iter := range 20000 {
		saturate := iter%4 == 0

		for i := range 2 {
			m.q[i] = uint32(4 + r.IntN(300))

			if saturate {
				m.q[i] = 4
			}
		}

		m.expand(r.IntN(3))

		if !m.narrow {
			t.Fatalf("iter %d: matrix not narrow for q %v", iter, m.q[:2])
		}

		var inA, inB, outA, outB [16]int16

		for i := range inA {
			inA[i] = int16(r.IntN(1<<14) - 1<<13)

			if saturate {
				inA[i] = int16(8000 + r.IntN(1000))

				if r.IntN(2) == 0 {
					inA[i] = -inA[i]
				}
			}
		}

		inB = inA
		fast := inA
		first := r.IntN(2)

		wantN := quantizeBlockGo(inA[:], outA[:], &m, first)
		gotN := quantizeBlock(inB[:], outB[:], &m, first)
		var outFast [16]int16
		fastN := quantizeBlockFast(fast[:], outFast[:], &m, first)
		if fastN != wantN || fast != inA || !slices.Equal(outFast[first:], outA[first:]) {
			t.Fatalf("iter %d: fused quantization and zigzag differ from scalar", iter)
		}

		if wantN != gotN || inA != inB {
			t.Fatalf("iter %d: n = %d, want %d; in = %v, want %v", iter, gotN, wantN, inB, inA)
		}

		for n := first; n < 16; n++ {
			if outA[n] != outB[n] {
				t.Fatalf("iter %d: out[%d] = %d, want %d", iter, n, outB[n], outA[n])
			}
		}
	}
}

func TestReplayTokenRows(t *testing.T) {
	rng := rand.New(rand.NewPCG(59, 60))
	var probs [2048]uint8
	for i := range probs {
		probs[i] = uint8(rng.Uint32())
	}
	var want, got boolEnc
	want.init(nil)
	got.init(nil)
	for _, n := range []int{0, 1, 31, 32, 33, 512, 32769} {
		row := make([]uint16, n)
		for i := range row {
			key, bit := rng.IntN(numSlots+256), rng.IntN(2)
			want.putBit(bit, probs[key])
			row[i] = uint16(key | bit<<11)
		}
		replayTokensFast(&got, row, &probs)
	}
	if !bytes.Equal(got.finish(), want.finish()) {
		t.Fatal("token replay across row boundaries differs from the bit writer")
	}
}

func TestFTransformPairMatchesScalar(t *testing.T) {
	if fTransform2Asm == nil {
		t.Skip("no paired transform kernel compiled in")
	}
	r := rand.New(rand.NewPCG(63, 64))
	var src, ref [4 * bps]byte
	for iter := range 2048 {
		for i := range src {
			src[i], ref[i] = byte(r.Uint32()), byte(r.Uint32())
		}
		// Equal first and last rows exercise masked rounding in pass two.
		if iter%2 == 0 {
			copy(src[3*bps:], src[:bps])
			copy(ref[3*bps:], ref[:bps])
		}
		s, d := r.IntN(bps-7), r.IntN(bps-7)
		var want, got [32]int16
		fTransformGo(src[:], ref[:], s, d, want[:16])
		fTransformGo(src[:], ref[:], s+4, d+4, want[16:])
		fTransform2Asm(src[:], ref[:], s, d, got[:])
		if got != want {
			t.Fatalf("iteration %d: pair = %v, want %v", iter, got, want)
		}
	}
}
