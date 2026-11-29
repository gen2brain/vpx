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

//go:noescape
func idct8AVX2(in, out *int32, n int, tmp *int32)

//go:noescape
func iadst8AVX2(in, out *int32, n int, tmp *int32)

//go:noescape
func idct16AVX2(in, out *int32, n int, tmp *int32)

//go:noescape
func iadst16AVX2(in, out *int32, n int, tmp *int32)

//go:noescape
func idct32AVX2(in, out *int32, n int, tmp *int32)

//go:noescape
func conv8wSSE(dst *uint16, dStride int, src *uint16, sStride, step, w, h int, f *int16, maxV int)

//go:noescape
func conv8wAVX2(dst *uint16, dStride int, src *uint16, sStride, step, w, h int, f *int16, maxV int)

//go:noescape
func tr8x8wSSE(dst *uint16, dStride int, src *uint16, sStride int)

//go:noescape
func lf4wSSE(p *uint16, s, lim, blim, thr, half, lo, hi, one int)

//go:noescape
func lf8wSSE(p *uint16, s, lim, blim, thr, half, lo, hi, one int)

//go:noescape
func lf16wSSE(p *uint16, s, lim, blim, thr, half, lo, hi, one int)

//go:noescape
func idct8AVX2W(in, out *int64, n int, tmp *int64)

//go:noescape
func iadst8AVX2W(in, out *int64, n int, tmp *int64)

//go:noescape
func idct16AVX2W(in, out *int64, n int, tmp *int64)

//go:noescape
func iadst16AVX2W(in, out *int64, n int, tmp *int64)

//go:noescape
func idct32AVX2W(in, out *int64, n int, tmp *int64)

func dspInit() {
	tr8x8wAsm = tr8x8wSSE
	lfwAsm = [3]func(p *uint16, s, lim, blim, thr, half, lo, hi, one int){lf4wSSE, lf8wSSE, lf16wSSE}

	conv8wAsm = func(dst []uint16, dOff, dStride int, src []uint16, sOff, sStride, step, w, h int, f *[8]int16, maxV int) {
		if w >= 16 && cpu.AVX2 {
			conv8wAVX2(&dst[dOff], dStride, &src[sOff], sStride, step, w, h, &f[0], maxV)

			return
		}
		conv8wSSE(&dst[dOff], dStride, &src[sOff], sStride, step, w, h, &f[0], maxV)
	}

	if cpu.AVX2 {
		itxwAsm = [3][2]itxwKernel{{idct8AVX2W, iadst8AVX2W}, {idct16AVX2W, iadst16AVX2W}, {idct32AVX2W, idct32AVX2W}}
		itxwLanes = 4
		itxAsm = [3][2]itxKernel{{idct8AVX2, iadst8AVX2}, {idct16AVX2, iadst16AVX2}, {idct32AVX2, idct32AVX2}}
		itxLanes = 8
	}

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
