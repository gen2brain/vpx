package vp9

const (
	cospi1  = 16364
	cospi2  = 16305
	cospi3  = 16207
	cospi4  = 16069
	cospi5  = 15893
	cospi6  = 15679
	cospi7  = 15426
	cospi8  = 15137
	cospi9  = 14811
	cospi10 = 14449
	cospi11 = 14053
	cospi12 = 13623
	cospi13 = 13160
	cospi14 = 12665
	cospi15 = 12140
	cospi16 = 11585
	cospi17 = 11003
	cospi18 = 10394
	cospi19 = 9760
	cospi20 = 9102
	cospi21 = 8423
	cospi22 = 7723
	cospi23 = 7005
	cospi24 = 6270
	cospi25 = 5520
	cospi26 = 4756
	cospi27 = 3981
	cospi28 = 3196
	cospi29 = 2404
	cospi30 = 1606
	cospi31 = 804

	sinpi1 = 5283
	sinpi2 = 9929
	sinpi3 = 13377
	sinpi4 = 15212
)

func wrap(x int64) int64 {
	return int64(int32(x))
}

func roundShift(x int64) int64 {
	return (x + 1<<13) >> 14
}

func invalidInput(in []int64) bool {
	for _, v := range in {
		if v >= 1<<25 || v <= -(1<<25) {
			return true
		}
	}

	return false
}

type tx1d func(input, output []int64)

var (
	tx4  = [2]tx1d{idct4, iadst4}
	tx8  = [2]tx1d{idct8, iadst8}
	tx16 = [2]tx1d{idct16, iadst16}
)

func clipAdd[T pixel](d T, v int64, maxV int) T {
	return T(min(max(int(d)+int(int32(v)), 0), maxV))
}

func inverseTransform[T pixel](coef []int32, out *[32 * 32]int64, scratch *txScratch, dst []T, off, stride int, tx int, txType uint8, eob int, lossless bool, bd int) {
	maxV := (1 << bd) - 1
	if lossless {
		iwht4x4(coef, dst, off, stride, eob, maxV)

		return
	}
	n := 4 << tx
	var rowFn, colFn tx1d
	shift := 4
	switch tx {
	case tx4x4:
		rowFn, colFn = tx4[txType&2>>1], tx4[txType&1]
	case tx8x8:
		rowFn, colFn = tx8[txType&2>>1], tx8[txType&1]
		shift = 5
	case tx16x16:
		rowFn, colFn = tx16[txType&2>>1], tx16[txType&1]
		shift = 6
	default:
		rowFn, colFn = idct32, idct32
		shift = 6
	}
	if txType == dctDct && eob == 1 {
		v := wrap(roundShift(int64(coef[0]) * cospi16))
		v = wrap(roundShift(v * cospi16))
		v = (v + (1 << (shift - 1))) >> shift
		for j := range n {
			row := dst[off+j*stride : off+j*stride+n]
			for i := range row {
				row[i] = clipAdd(row[i], v, maxV)
			}
		}

		return
	}
	rows := n
	if txType == dctDct {
		switch {
		case n == 8 && eob <= 12, n == 16 && eob <= 10:
			rows = 4
		case n == 16 && eob <= 38, n == 32 && eob <= 34:
			rows = 8
		case n == 32 && eob <= 135:
			rows = 16
		}
	}
	switch d := any(dst).(type) {
	case []uint8:
		if bd == 8 && inverseTransform8(coef, scratch, d, off, stride, tx, txType, rows) {
			return
		}
	case []uint16:
		if inverseTransform16(coef, scratch, d, off, stride, tx, txType, rows, bd) {
			return
		}
	}
	var in, res [32]int64
	for i := range rows {
		r := coef[i*n : i*n+n]
		nz := false
		for j, v := range r {
			in[j] = int64(v)
			nz = nz || v != 0
		}
		o := out[i*n : i*n+n]
		if !nz || bd > 8 && invalidInput(in[:n]) {
			clear(o)

			continue
		}
		rowFn(in[:n], o)
	}
	if rows < n {
		clear(out[rows*n : n*n])
	}
	for i := range n {
		for j := range n {
			in[j] = out[j*n+i]
		}
		if bd > 8 && invalidInput(in[:n]) {
			clear(res[:n])
		} else {
			colFn(in[:n], res[:n])
		}
		for j := range n {
			p := off + j*stride + i
			dst[p] = clipAdd(dst[p], (res[j]+(1<<(shift-1)))>>shift, maxV)
		}
	}
}

func iwht4x4[T pixel](coef []int32, dst []T, off, stride int, eob int, maxV int) {
	var out [16]int64
	if eob <= 1 {
		a1 := int64(coef[0]) >> 2
		e1 := a1 >> 1
		a1 -= e1
		tmp := [4]int64{wrap(a1), wrap(e1), wrap(e1), wrap(e1)}
		for i := range 4 {
			e := tmp[i] >> 1
			a := tmp[i] - e
			dst[off+i] = clipAdd(dst[off+i], a, maxV)
			dst[off+stride+i] = clipAdd(dst[off+stride+i], e, maxV)
			dst[off+2*stride+i] = clipAdd(dst[off+2*stride+i], e, maxV)
			dst[off+3*stride+i] = clipAdd(dst[off+3*stride+i], e, maxV)
		}

		return
	}
	for i := range 4 {
		a1 := int64(coef[i*4]) >> 2
		c1 := int64(coef[i*4+1]) >> 2
		d1 := int64(coef[i*4+2]) >> 2
		b1 := int64(coef[i*4+3]) >> 2
		a1 += c1
		d1 -= b1
		e1 := (a1 - d1) >> 1
		b1 = e1 - b1
		c1 = e1 - c1
		a1 -= b1
		d1 += c1
		out[i*4] = wrap(a1)
		out[i*4+1] = wrap(b1)
		out[i*4+2] = wrap(c1)
		out[i*4+3] = wrap(d1)
	}
	for i := range 4 {
		a1 := out[i]
		c1 := out[4+i]
		d1 := out[8+i]
		b1 := out[12+i]
		a1 += c1
		d1 -= b1
		e1 := (a1 - d1) >> 1
		b1 = e1 - b1
		c1 = e1 - c1
		a1 -= b1
		d1 += c1
		dst[off+i] = clipAdd(dst[off+i], a1, maxV)
		dst[off+stride+i] = clipAdd(dst[off+stride+i], b1, maxV)
		dst[off+2*stride+i] = clipAdd(dst[off+2*stride+i], c1, maxV)
		dst[off+3*stride+i] = clipAdd(dst[off+3*stride+i], d1, maxV)
	}
}
