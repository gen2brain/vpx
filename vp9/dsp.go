package vp9

var tr8x8Asm func(dst *byte, dStride int, src *byte, sStride int)

type itxKernel func(in, out *int32, n int, tmp *int32)

var (
	itxAsm   [3][2]itxKernel
	itxLanes int
)

type itxwKernel func(in, out *int64, n int, tmp *int64)

var (
	itxwAsm   [3][2]itxwKernel
	itxwLanes int
)

type txScratch struct {
	a, b  [32 * 32]int32
	tmp   [512 * 8]int32
	a64   [32 * 32]int64
	b64   [32 * 32]int64
	tmp64 [512 * 4]int64
}

const txValidRange = 1 << 25

func validTx(v []int64) bool {
	for _, x := range v {
		if x >= txValidRange || x <= -txValidRange {
			return false
		}
	}

	return true
}

func inverseTransform16(coef []int32, s *txScratch, dst []uint16, off, stride, tx int, txType uint8, rows, bd int) bool {
	if tx == tx4x4 || itxwAsm[0][0] == nil {
		return false
	}
	n := 4 << tx
	for _, v := range coef[:rows*n] {
		if v >= txValidRange || v <= -txValidRange {
			return false
		}
	}
	rowK, colK := itxwAsm[tx-1][txType>>1&1], itxwAsm[tx-1][txType&1]
	l := itxwLanes
	groups := (rows + l - 1) / l
	a, b := &s.a64, &s.b64
	for j := range n {
		row := a[j*n : j*n+groups*l]
		for r := range row {
			if r < rows {
				row[r] = int64(coef[r*n+j])
			} else {
				row[r] = 0
			}
		}
	}
	for g := range groups {
		rowK(&a[g*l], &b[g*l], n, &s.tmp64[0])
	}
	for r := range n {
		row := a[r*n : r*n+n]
		if r >= groups*l {
			clear(row)

			continue
		}
		for j := range row {
			row[j] = b[j*n+r]
		}
	}
	if !validTx(a[:n*n]) {
		return false
	}
	for g := range n / l {
		colK(&a[g*l], &b[g*l], n, &s.tmp64[0])
	}
	shift := uint(4 + tx)
	if tx == tx32x32 {
		shift = 6
	}
	rnd := int64(1) << (shift - 1)
	maxV := int64(1)<<bd - 1
	for j := range n {
		d := dst[off+j*stride : off+j*stride+n]
		f := b[j*n : j*n+n]
		for i := range d {
			d[i] = uint16(min(max(int64(d[i])+(int64(int32(f[i]))+rnd)>>shift, 0), maxV))
		}
	}

	return true
}

func inverseTransform8(coef []int32, s *txScratch, dst []uint8, off, stride, tx int, txType uint8, rows int) bool {
	if tx == tx4x4 || itxAsm[0][0] == nil {
		return false
	}
	n := 4 << tx
	rowK, colK := itxAsm[tx-1][txType>>1&1], itxAsm[tx-1][txType&1]
	l := itxLanes
	groups := (rows + l - 1) / l
	a, b := &s.a, &s.b
	for j := range n {
		row := a[j*n : j*n+groups*l]
		for r := range row {
			if r < rows {
				row[r] = coef[r*n+j]
			} else {
				row[r] = 0
			}
		}
	}
	for g := range groups {
		rowK(&a[g*l], &b[g*l], n, &s.tmp[0])
	}
	for r := range n {
		row := a[r*n : r*n+n]
		if r >= groups*l {
			clear(row)

			continue
		}
		for j := range row {
			row[j] = b[j*n+r]
		}
	}
	for g := range n / l {
		colK(&a[g*l], &b[g*l], n, &s.tmp[0])
	}
	shift := uint(4 + tx)
	if tx == tx32x32 {
		shift = 6
	}
	rnd := int32(1) << (shift - 1)
	for j := range n {
		d := dst[off+j*stride : off+j*stride+n]
		f := b[j*n : j*n+n]
		for i := range d {
			d[i] = uint8(min(max(int32(d[i])+(f[i]+rnd)>>shift, 0), 255))
		}
	}

	return true
}

var (
	tr8x8wAsm func(dst *uint16, dStride int, src *uint16, sStride int)
	lfwAsm    [3]func(p *uint16, s, lim, blim, thr, half, lo, hi, one int)
)

func filterRun16(buf []uint16, off, along, s, size, lim, blim, thr, bd int) bool {
	k := lfwAsm[min(size, 2)]
	if k == nil {
		return false
	}
	half, lo, hi, one := 0x80<<(bd-8), -(1 << (bd - 1)), 1<<(bd-1)-1, 1<<(bd-8)
	taps := 4
	if size == tx16x16 {
		taps = 8
	}
	if along == 1 {
		if off-taps*s < 0 || off+(taps-1)*s+8 > len(buf) {
			return false
		}
		k(&buf[off], s, lim, blim, thr, half, lo, hi, one)

		return true
	}
	if off-taps < 0 || off+7*along+taps > len(buf) {
		return false
	}
	var b [128]uint16
	tr := tr8x8wAsm
	if taps == 4 {
		tr(&b[0], 8, &buf[off-4], along)
		k(&b[32], 8, lim, blim, thr, half, lo, hi, one)
		tr(&buf[off-4], along, &b[0], 8)

		return true
	}
	tr(&b[0], 8, &buf[off-8], along)
	tr(&b[64], 8, &buf[off], along)
	k(&b[64], 8, lim, blim, thr, half, lo, hi, one)
	tr(&buf[off-8], along, &b[0], 8)
	tr(&buf[off], along, &b[64], 8)

	return true
}

var lfAsm [3]func(p *byte, s, lim, blim, thr int)

var conv8wAsm func(dst []uint16, dOff, dStride int, src []uint16, sOff, sStride, step, w, h int, f *[8]int16, maxV int)

var conv8Asm func(dst []byte, dOff, dStride int, src []byte, sOff, sStride, step, w, h int, f *[8]int16)

func init() {
	dspInit()
}

func conv8Fits[T pixel](dst []T, dOff, dStride int, src []T, sOff, sStride, step, w, h int) bool {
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
