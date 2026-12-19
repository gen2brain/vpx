//go:build noasm || (!amd64 && !arm64 && !(riscv64 && riscv64.rva23u64 && go1.26))

package webp

func fillChainMatches(argb, chain []uint32, xsize, window, iterMax int, lowEffort bool) {
	fillChainMatchesGo(argb, chain, xsize, window, iterMax, lowEffort)
}

func nrgbaRowToARGB(dst []uint32, src []byte, n int) {
	for x := range n {
		p := src[4*x : 4*x+4 : 4*x+4]
		dst[x] = uint32(p[3])<<24 | uint32(p[0])<<16 | uint32(p[1])<<8 | uint32(p[2])
	}
}

func argbRowToYFast(src []uint32, y []byte) {
	argbRowToY(src, y)
}
