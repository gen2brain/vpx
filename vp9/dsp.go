package vp9

import (
	"encoding/binary"
	"unsafe"
)

var lfAsm [3]func(p *byte, s, lim, blim, thr int)

var conv8Asm func(dst []byte, dOff, dStride int, src []byte, sOff, sStride, step, w, h int, f *[8]int16)

func init() {
	dspInit()
}

func conv8Fits(dst []byte, dOff, dStride int, src []byte, sOff, sStride, step, w, h int) bool {
	need := (w + 15) &^ 15

	return sOff >= 0 && dOff >= 0 && len(src)-sOff >= (h-1)*sStride+7*step+need && len(dst)-dOff >= (h-1)*dStride+w
}

func transpose8(r *[8]uint64) {
	for i := 0; i < 8; i += 2 {
		t := (r[i]>>8 ^ r[i+1]) & 0x00ff00ff00ff00ff
		r[i+1] ^= t
		r[i] ^= t << 8
	}
	for i := range 8 {
		if i&2 == 0 {
			t := (r[i]>>16 ^ r[i+2]) & 0x0000ffff0000ffff
			r[i+2] ^= t
			r[i] ^= t << 16
		}
	}
	for i := range 4 {
		t := (r[i]>>32 ^ r[i+4]) & 0x00000000ffffffff
		r[i+4] ^= t
		r[i] ^= t << 32
	}
}

func loadRows(r *[8]uint64, buf []byte, off, stride int) {
	for i := range r {
		r[i] = binary.LittleEndian.Uint64(buf[off+i*stride:])
	}
}

func storeRows(r *[8]uint64, buf []byte, off, stride int) {
	for i := range r {
		binary.LittleEndian.PutUint64(buf[off+i*stride:], r[i])
	}
}

func filterRun8(buf []byte, off, along, s, size, lim, blim, thr int) bool {
	k := lfAsm[min(size, 2)]
	if k == nil {
		return false
	}
	taps := 4
	if size == tx16x16 {
		taps = 8
	}
	if along == 1 {
		if off-taps*s < 0 || off+(taps-1)*s+8 > len(buf) {
			return false
		}
		k(&buf[off], s, lim, blim, thr)

		return true
	}
	if off-taps < 0 || off+7*along+taps > len(buf) {
		return false
	}
	var t [16]uint64
	lo := (*[8]uint64)(t[:8])
	hi := (*[8]uint64)(t[8:])
	if taps == 4 {
		loadRows(lo, buf, off-4, along)
		transpose8(lo)
		b := (*[64]byte)(unsafe.Pointer(lo))
		k(&b[32], 8, lim, blim, thr)
		transpose8(lo)
		storeRows(lo, buf, off-4, along)

		return true
	}
	loadRows(lo, buf, off-8, along)
	loadRows(hi, buf, off, along)
	transpose8(lo)
	transpose8(hi)
	b := (*[128]byte)(unsafe.Pointer(&t))
	k(&b[64], 8, lim, blim, thr)
	transpose8(lo)
	transpose8(hi)
	storeRows(lo, buf, off-8, along)
	storeRows(hi, buf, off, along)

	return true
}
