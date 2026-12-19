//go:build amd64 && !noasm

package vp8

import (
	"slices"
	"testing"
)

func TestQuantizeZigzagAVX2(t *testing.T) {
	if !hasAVX2 {
		t.Skip("AVX2 unavailable")
	}
	var m qmatrix
	m.q[0], m.q[1] = 8, 8
	m.expand(0)
	for first := range 2 {
		for pos := -1; pos < 16; pos++ {
			var src, got, want [16]int16
			if pos >= 0 {
				src[pos] = -256
			}
			ref := src
			n := quantizeZigzagAVX2(&src[0], &got[0], &m, first)
			expect := quantizeBlockGo(ref[:], want[:], &m, first)
			if n != expect || ref != src || !slices.Equal(got[first:], want[first:]) {
				t.Fatalf("pos=%d first=%d: got %v (%d), want %v (%d)", pos, first, got, n, want, expect)
			}
		}
	}
}
