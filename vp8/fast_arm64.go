//go:build arm64 && !noasm

package vp8

//go:noescape
func quantizeZigzagNEON(in, out *int16, m *qmatrix, first int) int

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
