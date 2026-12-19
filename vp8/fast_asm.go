//go:build (amd64 || arm64 || (riscv64 && riscv64.rva23u64 && go1.26)) && !noasm

package vp8

//go:noescape
func replayTokensStep(buf *uint16, n int, proba, shift, norm *uint8, state *[3]uint64) int

func replayTokensFast(w *boolEnc, buf []uint16, probaFlat *[2048]uint8) {
	state := [3]uint64{w.value, uint64(w.rng), uint64(int64(w.nbBits))}
	for len(buf) > 0 {
		n := replayTokensStep(&buf[0], len(buf), &probaFlat[0], &encShift[0], &encNorm[0], &state)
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
