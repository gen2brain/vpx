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

//go:noescape
func idct8NEON(in, out *int32, n int, tmp *int32)

//go:noescape
func iadst8NEON(in, out *int32, n int, tmp *int32)

//go:noescape
func idct16NEON(in, out *int32, n int, tmp *int32)

//go:noescape
func iadst16NEON(in, out *int32, n int, tmp *int32)

//go:noescape
func idct32NEON(in, out *int32, n int, tmp *int32)

//go:noescape
func conv8wNEON(dst *uint16, dStride int, src *uint16, sStride, step, w, h int, f *int16, maxV int)

func dspInit() {
	conv8wAsm = func(dst []uint16, dOff, dStride int, src []uint16, sOff, sStride, step, w, h int, f *[8]int16, maxV int) {
		conv8wNEON(&dst[dOff], dStride, &src[sOff], sStride, step, w, h, &f[0], maxV)
	}

	itxAsm = [3][2]itxKernel{{idct8NEON, iadst8NEON}, {idct16NEON, iadst16NEON}, {idct32NEON, idct32NEON}}
	itxLanes = 4

	tr8x8Asm = tr8x8NEON
	lfAsm = [3]func(p *byte, s, lim, blim, thr int){lf4NEON, lf8NEON, lf16NEON}
	conv8Asm = func(dst []byte, dOff, dStride int, src []byte, sOff, sStride, step, w, h int, f *[8]int16) {
		conv8NEON(&dst[dOff], dStride, &src[sOff], sStride, step, w, h, &f[0])
	}
}
