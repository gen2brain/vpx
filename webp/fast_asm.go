//go:build (amd64 || arm64 || (riscv64 && riscv64.rva23u64 && go1.26)) && !noasm

package webp

//go:noescape
func fillChainMatchesAsm(argb, chain *uint32, size, xsize, window, iterMax, lowEffort int)

//go:noescape
func nrgbaToARGBAsm(dst *uint32, src *byte, n int)

//go:noescape
func argbRowToYAsm(src *uint32, y *byte, n int)

func fillChainMatches(argb, chain []uint32, xsize, window, iterMax int, lowEffort bool) {
	le := 0
	if lowEffort {
		le = 1
	}
	fillChainMatchesAsm(&argb[0], &chain[0], len(argb), xsize, window, iterMax, le)
}

func nrgbaRowToARGB(dst []uint32, src []byte, n int) {
	if n > 0 {
		_ = dst[n-1]
		_ = src[4*n-1]
		nrgbaToARGBAsm(&dst[0], &src[0], n)
	}
}

func argbRowToYFast(src []uint32, y []byte) {
	if len(src) > 0 {
		_ = y[len(src)-1]
		argbRowToYAsm(&src[0], &y[0], len(src))
	}
}
