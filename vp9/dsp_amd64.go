//go:build amd64 && !noasm

package vp9

import "github.com/gen2brain/vpx/internal/cpu"

//go:noescape
func conv8AVX2(dst *byte, dStride int, src *byte, sStride, step, w, h int, f *int16)

//go:noescape
func conv8SSE(dst *byte, dStride int, src *byte, sStride, step, w, h int, f *int16)

//go:noescape
func lf4SSE(p *byte, s, lim, blim, thr int)

//go:noescape
func lf8SSE(p *byte, s, lim, blim, thr int)

//go:noescape
func lf16SSE(p *byte, s, lim, blim, thr int)

//go:noescape
func tr8x8SSE(dst *byte, dStride int, src *byte, sStride int)

func dspInit() {
	tr8x8Asm = tr8x8SSE
	lfAsm = [3]func(p *byte, s, lim, blim, thr int){lf4SSE, lf8SSE, lf16SSE}
	conv8Asm = func(dst []byte, dOff, dStride int, src []byte, sOff, sStride, step, w, h int, f *[8]int16) {
		if w >= 16 && cpu.AVX2 {
			conv8AVX2(&dst[dOff], dStride, &src[sOff], sStride, step, w, h, &f[0])

			return
		}
		conv8SSE(&dst[dOff], dStride, &src[sOff], sStride, step, w, h, &f[0])
	}
}
