//go:build !amd64 || noasm

// Package cpu reports the x86 vector extensions the kernels may use.
package cpu

const (
	// AVX2 reports AVX2 with OS support for the YMM state.
	AVX2 = false
	// AVX512 reports AVX-512 F, DQ and BW with OS support for the ZMM state.
	AVX512 = false
)
