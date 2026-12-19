//go:build amd64 && !noasm

package vp8

//go:noescape
func quantizeZigzagAVX2(in, out *int16, m *qmatrix, first int) int

func quantizeBlockFast(in, out []int16, m *qmatrix, first int) int {
	if hasAVX2 && m.narrow {
		return quantizeZigzagAVX2(&in[0], &out[0], m, first)
	}
	return quantizeBlock(in, out, m, first)
}

func fTransformFast(src, ref []byte, sOff, rOff int, out []int16) {
	fTransformSSE(&src[sOff], &ref[rOff], &out[0])
}

func transformOneFast(in []int16, b []byte, off int) {
	transformSSE(&in[0], &b[off], 0)
}

func sseFast(a, b []byte, off, size int) int {
	if hasAVX2 && size == 16 {
		return sseAVX2(&a[off], &b[off], size)
	}
	return sseSSE(&a[off], &b[off], size)
}
