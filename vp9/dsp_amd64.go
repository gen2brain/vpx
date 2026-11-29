//go:build amd64 && !noasm

package vp9

//go:noescape
func conv8SSE(dst *byte, dStride int, src *byte, sStride, step, w, h int, f *int16)

func dspInit() {
	conv8Asm = func(dst []byte, dOff, dStride int, src []byte, sOff, sStride, step, w, h int, f *[8]int16) {
		conv8SSE(&dst[dOff], dStride, &src[sOff], sStride, step, w, h, &f[0])
	}
}
