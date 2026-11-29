package vp9

var conv8Asm func(dst []byte, dOff, dStride int, src []byte, sOff, sStride, step, w, h int, f *[8]int16)

func init() {
	dspInit()
}

func conv8Fits(dst []byte, dOff, dStride int, src []byte, sOff, sStride, step, w, h int) bool {
	need := (w + 7) &^ 7

	return sOff >= 0 && dOff >= 0 && len(src)-sOff >= (h-1)*sStride+7*step+need && len(dst)-dOff >= (h-1)*dStride+w
}
