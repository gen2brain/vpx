//go:build arm64 && !noasm

package vp8

//go:noescape
func quantizeZigzagNEON(in, out *int16, m *qmatrix, first int) int

//go:noescape
func replayTokensStepARM64(buf *uint16, n int, proba, shift, norm *uint8, state *[3]uint64) int

func replayTokensFast(w *boolEnc, buf []uint16, probaFlat *[2048]uint8) {
	state := [3]uint64{w.value, uint64(w.rng), uint64(int64(w.nbBits))}
	for len(buf) > 0 {
		n := replayTokensStepARM64(&buf[0], len(buf), &probaFlat[0], &encShift[0], &encNorm[0], &state)
		buf = buf[n:]
		nbBits := int(int64(state[2]))
		if nbBits > 32 {
			w.value = state[0]
			w.nbBits = nbBits
			w.flush()
			state[0] = w.value
			state[2] = uint64(int64(w.nbBits))
		}
	}
	w.value = state[0]
	w.rng = uint32(state[1])
	w.nbBits = int(int64(state[2]))
}

func quantizeBlockFast(in, out []int16, m *qmatrix, first int) int {
	if m.narrow {
		return quantizeZigzagNEON(&in[0], &out[0], m, first)
	}

	return quantizeBlockGo(in, out, m, first)
}

func fTransformFast(src, ref []byte, sOff, rOff int, out []int16) {
	fTransformNEON(&src[sOff], &ref[rOff], &out[0])
}

func transformOneFast(in []int16, b []byte, off int) {
	transformNEON(&in[0], &b[off], 0)
}

func sseFast(a, b []byte, off, size int) int {
	return sseNEON(&a[off], &b[off], size)
}
