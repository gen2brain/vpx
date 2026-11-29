//go:build riscv64 && riscv64.rva23u64 && go1.26 && !noasm

package vp9

//go:noescape
func conv8RVV(dst *byte, dStride int, src *byte, sStride, step, w, h int, f *int16)

//go:noescape
func lf4RVV(p *byte, s, lim, blim, thr int)

//go:noescape
func lf8RVV(p *byte, s, lim, blim, thr int)

//go:noescape
func lf16RVV(p *byte, s, lim, blim, thr int)

//go:noescape
func tr8x8RVV(dst *byte, dStride int, src *byte, sStride int)

//go:noescape
func idct8RVV(in, out *int32, n int, tmp *int32)

//go:noescape
func iadst8RVV(in, out *int32, n int, tmp *int32)

//go:noescape
func idct16RVV(in, out *int32, n int, tmp *int32)

//go:noescape
func iadst16RVV(in, out *int32, n int, tmp *int32)

//go:noescape
func idct32RVV(in, out *int32, n int, tmp *int32)

//go:noescape
func conv8wRVV(dst *uint16, dStride int, src *uint16, sStride, step, w, h int, f *int16, maxV int)

//go:noescape
func tr8x8wRVV(dst *uint16, dStride int, src *uint16, sStride int)

//go:noescape
func lf4wRVV(p *uint16, s, lim, blim, thr, half, lo, hi, one int)

//go:noescape
func lf8wRVV(p *uint16, s, lim, blim, thr, half, lo, hi, one int)

//go:noescape
func lf16wRVV(p *uint16, s, lim, blim, thr, half, lo, hi, one int)

//go:noescape
func idct8RVVW(in, out *int64, n int, tmp *int64)

//go:noescape
func iadst8RVVW(in, out *int64, n int, tmp *int64)

//go:noescape
func idct16RVVW(in, out *int64, n int, tmp *int64)

//go:noescape
func iadst16RVVW(in, out *int64, n int, tmp *int64)

//go:noescape
func idct32RVVW(in, out *int64, n int, tmp *int64)

func dspInit() {
	itxwAsm = [3][2]itxwKernel{{idct8RVVW, iadst8RVVW}, {idct16RVVW, iadst16RVVW}, {idct32RVVW, idct32RVVW}}
	itxwLanes = 2

	tr8x8wAsm = tr8x8wRVV
	lfwAsm = [3]func(p *uint16, s, lim, blim, thr, half, lo, hi, one int){lf4wRVV, lf8wRVV, lf16wRVV}

	conv8wAsm = func(dst []uint16, dOff, dStride int, src []uint16, sOff, sStride, step, w, h int, f *[8]int16, maxV int) {
		conv8wRVV(&dst[dOff], dStride, &src[sOff], sStride, step, w, h, &f[0], maxV)
	}

	itxAsm = [3][2]itxKernel{{idct8RVV, iadst8RVV}, {idct16RVV, iadst16RVV}, {idct32RVV, idct32RVV}}
	itxLanes = 4

	tr8x8Asm = tr8x8RVV
	lfAsm = [3]func(p *byte, s, lim, blim, thr int){lf4RVV, lf8RVV, lf16RVV}
	conv8Asm = func(dst []byte, dOff, dStride int, src []byte, sOff, sStride, step, w, h int, f *[8]int16) {
		conv8RVV(&dst[dOff], dStride, &src[sOff], sStride, step, w, h, &f[0])
	}
}
