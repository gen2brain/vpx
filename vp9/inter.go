package vp9

var filterKernels = [4]*[16][8]int16{&subPelFilters8, &subPelFilters8Smooth, &subPelFilters8Sharp, &bilinearFilters}

type mcScratch[T pixel] struct {
	border [160 * 160]T
	temp   [64 * 135]T
	pred   [64 * 64]T
}

func convolve[T pixel](s *mcScratch[T], src []T, srcOff, srcStride int, dst []T, dstOff, dstStride int,
	kernel *[16][8]int16, x0q4, xstep, y0q4, ystep, w, h int, avg bool, maxV int) {
	out, outOff, outStride := dst, dstOff, dstStride
	if avg {
		out, outOff, outStride = s.pred[:], 0, 64
	}
	switch {
	case xstep == 16 && ystep == 16 && x0q4 == 0 && y0q4 == 0:
		for y := range h {
			copy(out[outOff+y*outStride:outOff+y*outStride+w], src[srcOff+y*srcStride:])
		}
	case ystep == 16 && y0q4 == 0:
		convolveHoriz(src, srcOff, srcStride, out, outOff, outStride, kernel, x0q4, xstep, w, h, maxV)
	case xstep == 16 && x0q4 == 0:
		convolveVert(src, srcOff, srcStride, out, outOff, outStride, kernel, y0q4, ystep, w, h, maxV)
	default:
		ih := (((h-1)*ystep + y0q4) >> 4) + 8
		convolveHoriz(src, srcOff-3*srcStride, srcStride, s.temp[:], 0, 64, kernel, x0q4, xstep, w, ih, maxV)
		convolveVert(s.temp[:], 3*64, 64, out, outOff, outStride, kernel, y0q4, ystep, w, h, maxV)
	}
	if avg {
		for y := range h {
			d := dst[dstOff+y*dstStride : dstOff+y*dstStride+w]
			p := s.pred[y*64 : y*64+w]
			for x := range d {
				d[x] = T((int(d[x]) + int(p[x]) + 1) >> 1)
			}
		}
	}
}

func convolveHoriz[T pixel](src []T, srcOff, srcStride int, dst []T, dstOff, dstStride int,
	kernel *[16][8]int16, x0q4, xstep, w, h, maxV int) {
	srcOff -= 3
	if xstep == 16 && conv8(src, srcOff+(x0q4>>4), srcStride, 1, dst, dstOff, dstStride, &kernel[x0q4&15], w, h, maxV) {
		return
	}
	if xstep == 16 {
		f := &kernel[x0q4&15]
		f0, f1, f2, f3, f4, f5, f6, f7 := int(f[0]), int(f[1]), int(f[2]), int(f[3]), int(f[4]), int(f[5]), int(f[6]), int(f[7])
		base := x0q4 >> 4
		for y := range h {
			s := src[srcOff+y*srcStride+base : srcOff+y*srcStride+base+w+7]
			d := dst[dstOff+y*dstStride : dstOff+y*dstStride+w]
			for x := range d {
				p := s[x : x+8 : x+8]
				sum := int(p[0])*f0 + int(p[1])*f1 + int(p[2])*f2 + int(p[3])*f3 +
					int(p[4])*f4 + int(p[5])*f5 + int(p[6])*f6 + int(p[7])*f7
				d[x] = T(min(max((sum+64)>>7, 0), maxV))
			}
		}

		return
	}
	for y := range h {
		xq4 := x0q4
		s := src[srcOff+y*srcStride:]
		d := dst[dstOff+y*dstStride : dstOff+y*dstStride+w]
		for x := range d {
			p := s[xq4>>4 : xq4>>4+8]
			f := &kernel[xq4&15]
			sum := int(p[0])*int(f[0]) + int(p[1])*int(f[1]) + int(p[2])*int(f[2]) + int(p[3])*int(f[3]) +
				int(p[4])*int(f[4]) + int(p[5])*int(f[5]) + int(p[6])*int(f[6]) + int(p[7])*int(f[7])
			d[x] = T(min(max((sum+64)>>7, 0), maxV))
			xq4 += xstep
		}
	}
}

func convolveVert[T pixel](src []T, srcOff, srcStride int, dst []T, dstOff, dstStride int,
	kernel *[16][8]int16, y0q4, ystep, w, h, maxV int) {
	srcOff -= 3 * srcStride
	if ystep == 16 && conv8(src, srcOff+(y0q4>>4)*srcStride, srcStride, srcStride, dst, dstOff, dstStride, &kernel[y0q4&15], w, h, maxV) {
		return
	}
	for y := range h {
		yq4 := y0q4 + y*ystep
		o := srcOff + (yq4>>4)*srcStride
		f := &kernel[yq4&15]
		f0, f1, f2, f3, f4, f5, f6, f7 := int(f[0]), int(f[1]), int(f[2]), int(f[3]), int(f[4]), int(f[5]), int(f[6]), int(f[7])
		r0 := src[o : o+w]
		r1 := src[o+srcStride : o+srcStride+w]
		r2 := src[o+2*srcStride : o+2*srcStride+w]
		r3 := src[o+3*srcStride : o+3*srcStride+w]
		r4 := src[o+4*srcStride : o+4*srcStride+w]
		r5 := src[o+5*srcStride : o+5*srcStride+w]
		r6 := src[o+6*srcStride : o+6*srcStride+w]
		r7 := src[o+7*srcStride : o+7*srcStride+w]
		d := dst[dstOff+y*dstStride : dstOff+y*dstStride+w]
		for x := range d {
			sum := int(r0[x])*f0 + int(r1[x])*f1 + int(r2[x])*f2 + int(r3[x])*f3 +
				int(r4[x])*f4 + int(r5[x])*f5 + int(r6[x])*f6 + int(r7[x])*f7
			d[x] = T(min(max((sum+64)>>7, 0), maxV))
		}
	}
}

func buildMCBorder[T pixel](src []T, srcStride int, dst []T, dstStride, x, y, bw, bh, w, h int) {
	row := 0
	switch {
	case y >= h:
		row = (h - 1) * srcStride
	case y > 0:
		row = y * srcStride
	}
	for i := range bh {
		left := 0
		if x < 0 {
			left = min(-x, bw)
		}
		right := 0
		if x+bw > w {
			right = min(x+bw-w, bw)
		}
		cp := bw - left - right
		d := dst[i*dstStride : i*dstStride+bw]
		if left > 0 {
			fill(d[:left], src[row])
		}
		if cp > 0 {
			copy(d[left:left+cp], src[row+x+left:])
		}
		if right > 0 {
			fill(d[left+cp:], src[row+w-1])
		}
		y++
		if y > 0 && y < h {
			row += srcStride
		}
	}
}

type interArgs struct {
	bw, bh         int
	x, y           int
	w, h           int
	miX, miY       int
	ssX, ssY       int
	toLeft, toTop  int
	toRight, toBot int
	m              mv
	ref            *refBuf
	avg            bool
}

func buildInterPredictor[T pixel](s *mcScratch[T], a *interArgs, ref []T, refStride int, frameW, frameH int,
	dst []T, dstOff, dstStride int, kernel *[16][8]int16, maxV int) {
	sf := a.ref
	scaled := sf.scaled()
	var x0, y0, x016, y016, smvRow, smvCol, xs, ys int
	if scaled {
		mq := clampMVToUMVBorder(a)
		xStart := (-a.toLeft) >> (3 + a.ssX)
		yStart := (-a.toTop) >> (3 + a.ssY)
		x016 = sf.scaledX((xStart + a.x) << 4)
		y016 = sf.scaledY((yStart + a.y) << 4)
		x0 = sf.scaledX(xStart + a.x)
		y0 = sf.scaledY(yStart + a.y)
		xoff := sf.scaledX((a.miX+a.x)<<4) & 15
		yoff := sf.scaledY((a.miY+a.y)<<4) & 15
		smvRow = sf.scaledY(int(mq.row)) + yoff
		smvCol = sf.scaledX(int(mq.col)) + xoff
		xs, ys = sf.xStep, sf.yStep
	} else {
		x0 = ((-a.toLeft) >> (3 + a.ssX)) + a.x
		y0 = ((-a.toTop) >> (3 + a.ssY)) + a.y
		x016 = x0 << 4
		y016 = y0 << 4
		smvRow = int(a.m.row) * (1 << (1 - a.ssY))
		smvCol = int(a.m.col) * (1 << (1 - a.ssX))
		xs, ys = 16, 16
	}
	subX := smvCol & 15
	subY := smvRow & 15
	x0 += smvCol >> 4
	y0 += smvRow >> 4
	x016 += smvCol
	y016 += smvRow

	if scaled || smvCol != 0 || smvRow != 0 || frameW&7 != 0 || frameH&7 != 0 {
		y1 := ((y016 + (a.h-1)*ys) >> 4) + 1
		x1 := ((x016 + (a.w-1)*xs) >> 4) + 1
		xPad, yPad := 0, 0
		if subX != 0 || xs != 16 {
			x0 -= 3
			x1 += 4
			xPad = 1
		}
		if subY != 0 || ys != 16 {
			y0 -= 3
			y1 += 4
			yPad = 1
		}
		if x0 < 0 || x0 > frameW-1 || x1 < 0 || x1 > frameW-1 || y0 < 0 || y0 > frameH-1 || y1 < 0 || y1 > frameH-1 {
			bw := x1 - x0 + 1
			bh := y1 - y0 + 1
			buildMCBorder(ref, refStride, s.border[:], bw, x0, y0, bw, bh, frameW, frameH)
			off := yPad*3*bw + xPad*3
			convolve(s, s.border[:], off, bw, dst, dstOff, dstStride, kernel, subX, xs, subY, ys, a.w, a.h, a.avg, maxV)

			return
		}
		if xPad != 0 {
			x0 += 3
		}
		if yPad != 0 {
			y0 += 3
		}
	}
	convolve(s, ref, y0*refStride+x0, refStride, dst, dstOff, dstStride, kernel, subX, xs, subY, ys, a.w, a.h, a.avg, maxV)
}

func clampMVToUMVBorder(a *interArgs) mv {
	spelLeft := (4 + a.bw) << 4
	spelRight := spelLeft - 16
	spelTop := (4 + a.bh) << 4
	spelBottom := spelTop - 16
	m := mv{row: int16(int(a.m.row) * (1 << (1 - a.ssY))), col: int16(int(a.m.col) * (1 << (1 - a.ssX)))}
	clampMV(&m, a.toLeft*(1<<(1-a.ssX))-spelLeft, a.toRight*(1<<(1-a.ssX))+spelRight,
		a.toTop*(1<<(1-a.ssY))-spelTop, a.toBot*(1<<(1-a.ssY))+spelBottom)

	return m
}

func roundQ4(v int) int {
	if v < 0 {
		return (v - 2) / 4
	}

	return (v + 2) / 4
}

func roundQ2(v int) int {
	if v < 0 {
		return (v - 1) / 2
	}

	return (v + 1) / 2
}

func averageSplitMVs(mi *modeInfo, ssX, ssY, ref, block int) mv {
	b := &mi.bmv
	switch ssX<<1 | ssY {
	case 1:
		return mv{row: int16(roundQ2(int(b[block][ref].row) + int(b[block+2][ref].row))),
			col: int16(roundQ2(int(b[block][ref].col) + int(b[block+2][ref].col)))}
	case 2:
		return mv{row: int16(roundQ2(int(b[block][ref].row) + int(b[block+1][ref].row))),
			col: int16(roundQ2(int(b[block][ref].col) + int(b[block+1][ref].col)))}
	case 3:
		return mv{row: int16(roundQ4(int(b[0][ref].row) + int(b[1][ref].row) + int(b[2][ref].row) + int(b[3][ref].row))),
			col: int16(roundQ4(int(b[0][ref].col) + int(b[1][ref].col) + int(b[2][ref].col) + int(b[3][ref].col)))}
	}

	return b[block][ref]
}

func conv8[T pixel](src []T, sOff, sStride, step int, dst []T, dOff, dStride int, f *[8]int16, w, h, maxV int) bool {
	if !conv8Fits(dst, dOff, dStride, src, sOff, sStride, step, w, h) {
		return false
	}
	switch s := any(src).(type) {
	case []uint8:
		if conv8Asm == nil {
			return false
		}
		conv8Asm(any(dst).([]uint8), dOff, dStride, s, sOff, sStride, step, w, h, f)
	case []uint16:
		if conv8wAsm == nil {
			return false
		}
		conv8wAsm(any(dst).([]uint16), dOff, dStride, s, sOff, sStride, step, w, h, f, maxV)
	}

	return true
}
