//go:build amd64 && !noasm

package webp

import "github.com/gen2brain/vpx/internal/cpu"

var hasAVX2 = cpu.AVX2

//go:noescape
func matchLengthSSE(a, b *uint32, limit int) int

//go:noescape
func matchLengthAVX2(a, b *uint32, limit int) int

//go:noescape
func argbToRGBASSE(dst *byte, px *uint32, n int)

//go:noescape
func argbToRGBAAVX2(dst *byte, px *uint32, n int)

//go:noescape
func upsample16SSE(top, cur, out *byte)

//go:noescape
func yuvToRGBA32SSE(dst, y, u, v *byte)

func dspInit() {
	matchLengthAsm = func(a, b []uint32, limit int) int {
		if hasAVX2 {
			return matchLengthAVX2(&a[0], &b[0], limit)
		}

		return matchLengthSSE(&a[0], &b[0], limit)
	}

	argbToRGBAAsm = func(dst []byte, px []uint32) {
		if hasAVX2 {
			argbToRGBAAVX2(&dst[0], &px[0], len(px))

			return
		}

		argbToRGBASSE(&dst[0], &px[0], len(px))
	}

	upsample16Asm = func(top, cur, out []byte) {
		_, _ = top[16], cur[16]
		_ = out[63]

		upsample16SSE(&top[0], &cur[0], &out[0])
	}

	yuvToRGBA32Asm = func(dst, y, u, v []byte) {
		_, _ = y[31], u[31]
		_, _ = v[31], dst[127]

		yuvToRGBA32SSE(&dst[0], &y[0], &u[0], &v[0])
	}
}
