package vp9

var tr8x8Asm func(dst *byte, dStride int, src *byte, sStride int)

var lfAsm [3]func(p *byte, s, lim, blim, thr int)

var conv8Asm func(dst []byte, dOff, dStride int, src []byte, sOff, sStride, step, w, h int, f *[8]int16)

func init() {
	dspInit()
}

func conv8Fits(dst []byte, dOff, dStride int, src []byte, sOff, sStride, step, w, h int) bool {
	need := (w + 15) &^ 15

	return sOff >= 0 && dOff >= 0 && len(src)-sOff >= (h-1)*sStride+7*step+need && len(dst)-dOff >= (h-1)*dStride+w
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
	var b [128]byte
	tr := tr8x8Asm
	if taps == 4 {
		tr(&b[0], 8, &buf[off-4], along)
		k(&b[32], 8, lim, blim, thr)
		tr(&buf[off-4], along, &b[0], 8)

		return true
	}
	tr(&b[0], 8, &buf[off-8], along)
	tr(&b[64], 8, &buf[off], along)
	k(&b[64], 8, lim, blim, thr)
	tr(&buf[off-8], along, &b[0], 8)
	tr(&buf[off], along, &b[64], 8)

	return true
}
