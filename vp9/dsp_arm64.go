//go:build arm64 && !noasm

package vp9

//go:noescape
func conv8NEON(dst *byte, dStride int, src *byte, sStride, step, w, h int, f *int16)

//go:noescape
func lf4NEON(p *byte, s, lim, blim, thr int)

//go:noescape
func lf8NEON(p *byte, s, lim, blim, thr int)

//go:noescape
func lf16NEON(p *byte, s, lim, blim, thr int)

//go:noescape
func tr8x8NEON(dst *byte, dStride int, src *byte, sStride int)

func dspInit() {
	tr8x8Asm = tr8x8NEON
	lfAsm = [3]func(p *byte, s, lim, blim, thr int){lf4NEON, lf8NEON, lf16NEON}
	conv8Asm = func(dst []byte, dOff, dStride int, src []byte, sOff, sStride, step, w, h int, f *[8]int16) {
		conv8NEON(&dst[dOff], dStride, &src[sOff], sStride, step, w, h, &f[0])
	}
}
