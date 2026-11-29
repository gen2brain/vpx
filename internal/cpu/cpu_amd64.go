//go:build amd64 && !noasm

// Package cpu reports the x86 vector extensions the kernels may use.
package cpu

var (
	// AVX2 reports AVX2 with OS support for the YMM state.
	AVX2 = avx2()
	// AVX512 reports AVX-512 F, DQ and BW with OS support for the ZMM state.
	AVX512 = avx512()
)

func avx2() bool

func avx512() bool
