//go:build noasm || (!amd64 && !arm64 && !(riscv64 && riscv64.rva23u64 && go1.26))

package vp8

func quantizeBlockFast(in, out []int16, m *qmatrix, first int) int {
	return quantizeBlock(in, out, m, first)
}

func fTransformFast(src, ref []byte, sOff, rOff int, out []int16) {
	fTransform(src, ref, sOff, rOff, out)
}

func transformOneFast(in []int16, b []byte, off int) {
	transformOne(in, b, off)
}

func sseFast(a, b []byte, off, size int) int {
	return sse(a, b, off, size)
}

func replayTokensFast(w *boolEnc, buf []uint16, probaFlat *[2048]uint8) {
	replayTokensGo(w, buf, probaFlat)
}
