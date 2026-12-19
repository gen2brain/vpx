//go:build riscv64 && riscv64.rva23u64 && go1.26 && !noasm

package vp8

//go:noescape
func quantizeZigzagRVV(in, out *int16, m *qmatrix, first int) int

func quantizeBlockFast(in, out []int16, m *qmatrix, first int) int {
	if m.narrow {
		return quantizeZigzagRVV(&in[0], &out[0], m, first)
	}
	return quantizeBlockGo(in, out, m, first)
}

func fTransformFast(src, ref []byte, sOff, rOff int, out []int16) {
	fTransformRVV(&src[sOff], &ref[rOff], &out[0], 4)
}

func transformOneFast(in []int16, b []byte, off int) {
	transformRVV(&in[0], &b[off])
}

func sseFast(a, b []byte, off, size int) int {
	return sseRVV(&a[off], &b[off], size)
}
