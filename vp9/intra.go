package vp9

type pixel interface{ ~uint8 | ~uint16 }

const (
	needLeft       = 1 << 1
	needAbove      = 1 << 2
	needAboveRight = 1 << 3
)

var extendModes = [10]uint8{
	needAbove | needLeft,
	needAbove,
	needLeft,
	needAboveRight,
	needLeft | needAbove,
	needLeft | needAbove,
	needLeft | needAbove,
	needLeft,
	needAboveRight,
	needLeft | needAbove,
}

func avg2[T pixel](a, b T) T {
	return T((int(a) + int(b) + 1) >> 1)
}

func avg3[T pixel](a, b, c T) T {
	return T((int(a) + 2*int(b) + int(c) + 2) >> 2)
}

func fill[T pixel](s []T, v T) {
	for i := range s {
		s[i] = v
	}
}

type intraEdge[T pixel] struct {
	left  [32]T
	above [80]T
}

func predictIntra[T pixel](e *intraEdge[T], buf []T, off, stride int, mode uint8, tx int,
	haveTop, haveLeft, haveRight bool, x0, y0, frameW, frameH int, rightEdge, bottomEdge bool, bd int) {
	bs := 4 << tx
	base := 128 << (bd - 8)
	left := e.left[:bs]
	above := e.above[16 : 16+2*bs]
	ext := extendModes[mode]

	if ext&needLeft != 0 {
		if haveLeft {
			n := bs
			if bottomEdge && y0+bs > frameH {
				n = frameH - y0
			}
			for i := range n {
				left[i] = buf[off+i*stride-1]
			}
			for i := n; i < bs; i++ {
				left[i] = buf[off+(n-1)*stride-1]
			}
		} else {
			fill(left, T(base+1))
		}
	}

	if ext&needAbove != 0 {
		if haveTop {
			a := off - stride
			switch {
			case !rightEdge || x0+bs <= frameW:
				copy(above[:bs], buf[a:a+bs])
			case x0 <= frameW:
				r := frameW - x0
				copy(above[:r], buf[a:a+r])
				fill(above[r:bs], above[r-1])
			}
			e.above[15] = topLeft(buf, a, haveLeft, T(base+1))
		} else {
			fill(above[:bs], T(base-1))
			e.above[15] = T(base - 1)
		}
	}

	if ext&needAboveRight != 0 {
		if haveTop {
			a := off - stride
			if rightEdge {
				switch {
				case x0+2*bs <= frameW:
					if haveRight && bs == 4 {
						copy(above[:2*bs], buf[a:a+2*bs])
					} else {
						copy(above[:bs], buf[a:a+bs])
						fill(above[bs:2*bs], above[bs-1])
					}
				case x0+bs <= frameW:
					r := frameW - x0
					if haveRight && bs == 4 {
						copy(above[:r], buf[a:a+r])
						fill(above[r:2*bs], above[r-1])
					} else {
						copy(above[:bs], buf[a:a+bs])
						fill(above[bs:2*bs], above[bs-1])
					}
				case x0 <= frameW:
					r := frameW - x0
					copy(above[:r], buf[a:a+r])
					fill(above[r:2*bs], above[r-1])
				}
			} else {
				copy(above[:bs], buf[a:a+bs])
				if bs == 4 && haveRight {
					copy(above[bs:2*bs], buf[a+bs:a+2*bs])
				} else {
					fill(above[bs:2*bs], above[bs-1])
				}
			}
			e.above[15] = topLeft(buf, a, haveLeft, T(base+1))
		} else {
			fill(above[:2*bs], T(base-1))
			e.above[15] = T(base - 1)
		}
	}

	dst := buf[off:]
	ab := e.above[15:]
	switch mode {
	case dcPred:
		predDC(dst, stride, bs, ab[1:], left, haveLeft, haveTop, T(base))
	case vPred:
		for r := range bs {
			copy(dst[r*stride:r*stride+bs], above[:bs])
		}
	case hPred:
		for r := range bs {
			fill(dst[r*stride:r*stride+bs], left[r])
		}
	case tmPred:
		tl := int(ab[0])
		maxV := (1 << bd) - 1
		for r := range bs {
			row := dst[r*stride : r*stride+bs]
			for c := range row {
				row[c] = T(min(max(int(left[r])+int(above[c])-tl, 0), maxV))
			}
		}
	case d45Pred:
		if bs == 4 {
			predD45x4(dst, stride, above)
		} else {
			predD45(dst, stride, bs, above)
		}
	case d63Pred:
		if bs == 4 {
			predD63x4(dst, stride, above)
		} else {
			predD63(dst, stride, bs, above)
		}
	case d207Pred:
		if bs == 4 {
			predD207x4(dst, stride, left)
		} else {
			predD207(dst, stride, bs, left)
		}
	case d117Pred:
		if bs == 4 {
			predD117x4(dst, stride, ab, left)
		} else {
			predD117(dst, stride, bs, ab, left)
		}
	case d135Pred:
		if bs == 4 {
			predD135x4(dst, stride, ab, left)
		} else {
			predD135(dst, stride, bs, ab, left)
		}
	case d153Pred:
		if bs == 4 {
			predD153x4(dst, stride, ab, left)
		} else {
			predD153(dst, stride, bs, ab, left)
		}
	}
}

func topLeft[T pixel](buf []T, a int, haveLeft bool, none T) T {
	if haveLeft {
		return buf[a-1]
	}

	return none
}

func predDC[T pixel](dst []T, stride, bs int, above, left []T, haveLeft, haveTop bool, mid T) {
	v := mid
	switch {
	case haveLeft && haveTop:
		s := 0
		for i := range bs {
			s += int(above[i]) + int(left[i])
		}
		v = T((s + bs) / (2 * bs))
	case haveLeft:
		s := 0
		for i := range bs {
			s += int(left[i])
		}
		v = T((s + bs>>1) / bs)
	case haveTop:
		s := 0
		for i := range bs {
			s += int(above[i])
		}
		v = T((s + bs>>1) / bs)
	}
	for r := range bs {
		fill(dst[r*stride:r*stride+bs], v)
	}
}

func predD207[T pixel](dst []T, stride, bs int, left []T) {
	for r := 0; r < bs-1; r++ {
		dst[r*stride] = avg2(left[r], left[r+1])
	}
	dst[(bs-1)*stride] = left[bs-1]
	d := dst[1:]
	for r := 0; r < bs-2; r++ {
		d[r*stride] = avg3(left[r], left[r+1], left[r+2])
	}
	d[(bs-2)*stride] = avg3(left[bs-2], left[bs-1], left[bs-1])
	d[(bs-1)*stride] = left[bs-1]
	d = dst[2:]
	for c := 0; c < bs-2; c++ {
		d[(bs-1)*stride+c] = left[bs-1]
	}
	for r := bs - 2; r >= 0; r-- {
		for c := 0; c < bs-2; c++ {
			dst[2+r*stride+c] = dst[2+(r+1)*stride+c-2]
		}
	}
}

func predD63[T pixel](dst []T, stride, bs int, above []T) {
	for c := range bs {
		dst[c] = avg2(above[c], above[c+1])
		dst[stride+c] = avg3(above[c], above[c+1], above[c+2])
	}
	size := bs - 2
	for r := 2; r < bs; r += 2 {
		copy(dst[r*stride:r*stride+size], dst[r>>1:])
		fill(dst[r*stride+size:r*stride+bs], above[bs-1])
		copy(dst[(r+1)*stride:(r+1)*stride+size], dst[stride+(r>>1):])
		fill(dst[(r+1)*stride+size:(r+1)*stride+bs], above[bs-1])
		size--
	}
}

func predD45[T pixel](dst []T, stride, bs int, above []T) {
	ar := above[bs-1]
	for x := 0; x < bs-1; x++ {
		dst[x] = avg3(above[x], above[x+1], above[x+2])
	}
	dst[bs-1] = ar
	size := bs - 2
	for x := 1; x < bs; x++ {
		row := dst[x*stride:]
		copy(row[:size], dst[x:x+size])
		fill(row[size:bs], ar)
		size--
	}
}

func predD117[T pixel](dst []T, stride, bs int, ab, left []T) {
	above := ab[1:]
	for c := range bs {
		dst[c] = avg2(ab[c], above[c])
	}
	d := dst[stride:]
	d[0] = avg3(left[0], ab[0], above[0])
	for c := 1; c < bs; c++ {
		d[c] = avg3(ab[c-1], ab[c], above[c])
	}
	d = dst[2*stride:]
	d[0] = avg3(ab[0], left[0], left[1])
	for r := 3; r < bs; r++ {
		d[(r-2)*stride] = avg3(left[r-3], left[r-2], left[r-1])
	}
	for r := 2; r < bs; r++ {
		o := r * stride
		for c := 1; c < bs; c++ {
			dst[o+c] = dst[o-2*stride+c-1]
		}
	}
}

func predD135[T pixel](dst []T, stride, bs int, ab, left []T) {
	above := ab[1:]
	var border [64]T
	for i := 0; i < bs-2; i++ {
		border[i] = avg3(left[bs-3-i], left[bs-2-i], left[bs-1-i])
	}
	border[bs-2] = avg3(ab[0], left[0], left[1])
	border[bs-1] = avg3(left[0], ab[0], above[0])
	border[bs] = avg3(ab[0], above[0], above[1])
	for i := 0; i < bs-2; i++ {
		border[bs+1+i] = avg3(above[i], above[i+1], above[i+2])
	}
	for i := range bs {
		copy(dst[i*stride:i*stride+bs], border[bs-1-i:])
	}
}

func predD153[T pixel](dst []T, stride, bs int, ab, left []T) {
	above := ab[1:]
	dst[0] = avg2(ab[0], left[0])
	for r := 1; r < bs; r++ {
		dst[r*stride] = avg2(left[r-1], left[r])
	}
	d := dst[1:]
	d[0] = avg3(left[0], ab[0], above[0])
	d[stride] = avg3(ab[0], left[0], left[1])
	for r := 2; r < bs; r++ {
		d[r*stride] = avg3(left[r-2], left[r-1], left[r])
	}
	d = dst[2:]
	for c := 0; c < bs-2; c++ {
		d[c] = avg3(ab[c], ab[c+1], ab[c+2])
	}
	for r := 1; r < bs; r++ {
		o := 2 + r*stride
		for c := 0; c < bs-2; c++ {
			dst[o+c] = dst[o-stride+c-2]
		}
	}
}

func predD207x4[T pixel](dst []T, s int, left []T) {
	i, j, k, l := left[0], left[1], left[2], left[3]
	dst[0] = avg2(i, j)
	dst[2] = avg2(j, k)
	dst[s] = dst[2]
	dst[2+s] = avg2(k, l)
	dst[2*s] = dst[2+s]
	dst[1] = avg3(i, j, k)
	dst[3] = avg3(j, k, l)
	dst[1+s] = dst[3]
	dst[3+s] = avg3(k, l, l)
	dst[1+2*s] = dst[3+s]
	dst[3+2*s], dst[2+2*s], dst[3*s], dst[1+3*s], dst[2+3*s], dst[3+3*s] = l, l, l, l, l, l
}

func predD63x4[T pixel](dst []T, s int, above []T) {
	a, b, c, d, e, f, g := above[0], above[1], above[2], above[3], above[4], above[5], above[6]
	dst[0] = avg2(a, b)
	dst[1] = avg2(b, c)
	dst[2*s] = dst[1]
	dst[2] = avg2(c, d)
	dst[1+2*s] = dst[2]
	dst[3] = avg2(d, e)
	dst[2+2*s] = dst[3]
	dst[3+2*s] = avg2(e, f)
	dst[s] = avg3(a, b, c)
	dst[1+s] = avg3(b, c, d)
	dst[3*s] = dst[1+s]
	dst[2+s] = avg3(c, d, e)
	dst[1+3*s] = dst[2+s]
	dst[3+s] = avg3(d, e, f)
	dst[2+3*s] = dst[3+s]
	dst[3+3*s] = avg3(e, f, g)
}

func predD45x4[T pixel](dst []T, s int, above []T) {
	a, b, c, d, e, f, g, h := above[0], above[1], above[2], above[3], above[4], above[5], above[6], above[7]
	dst[0] = avg3(a, b, c)
	v := avg3(b, c, d)
	dst[1], dst[s] = v, v
	v = avg3(c, d, e)
	dst[2], dst[1+s], dst[2*s] = v, v, v
	v = avg3(d, e, f)
	dst[3], dst[2+s], dst[1+2*s], dst[3*s] = v, v, v, v
	v = avg3(e, f, g)
	dst[3+s], dst[2+2*s], dst[1+3*s] = v, v, v
	v = avg3(f, g, h)
	dst[3+2*s], dst[2+3*s] = v, v
	dst[3+3*s] = h
}

func predD117x4[T pixel](dst []T, s int, ab, left []T) {
	i, j, k := left[0], left[1], left[2]
	x, a, b, c, d := ab[0], ab[1], ab[2], ab[3], ab[4]
	dst[0] = avg2(x, a)
	dst[1+2*s] = dst[0]
	dst[1] = avg2(a, b)
	dst[2+2*s] = dst[1]
	dst[2] = avg2(b, c)
	dst[3+2*s] = dst[2]
	dst[3] = avg2(c, d)
	dst[3*s] = avg3(k, j, i)
	dst[2*s] = avg3(j, i, x)
	dst[s] = avg3(i, x, a)
	dst[1+3*s] = dst[s]
	dst[1+s] = avg3(x, a, b)
	dst[2+3*s] = dst[1+s]
	dst[2+s] = avg3(a, b, c)
	dst[3+3*s] = dst[2+s]
	dst[3+s] = avg3(b, c, d)
}

func predD135x4[T pixel](dst []T, s int, ab, left []T) {
	i, j, k, l := left[0], left[1], left[2], left[3]
	x, a, b, c, d := ab[0], ab[1], ab[2], ab[3], ab[4]
	dst[3*s] = avg3(j, k, l)
	v := avg3(i, j, k)
	dst[1+3*s], dst[2*s] = v, v
	v = avg3(x, i, j)
	dst[2+3*s], dst[1+2*s], dst[s] = v, v, v
	v = avg3(a, x, i)
	dst[3+3*s], dst[2+2*s], dst[1+s], dst[0] = v, v, v, v
	v = avg3(b, a, x)
	dst[3+2*s], dst[2+s], dst[1] = v, v, v
	v = avg3(c, b, a)
	dst[3+s], dst[2] = v, v
	dst[3] = avg3(d, c, b)
}

func predD153x4[T pixel](dst []T, s int, ab, left []T) {
	i, j, k, l := left[0], left[1], left[2], left[3]
	x, a, b, c := ab[0], ab[1], ab[2], ab[3]
	v := avg2(i, x)
	dst[0], dst[2+s] = v, v
	v = avg2(j, i)
	dst[s], dst[2+2*s] = v, v
	v = avg2(k, j)
	dst[2*s], dst[2+3*s] = v, v
	dst[3*s] = avg2(l, k)
	dst[3] = avg3(a, b, c)
	dst[2] = avg3(x, a, b)
	v = avg3(i, x, a)
	dst[1], dst[3+s] = v, v
	v = avg3(j, i, x)
	dst[1+s], dst[3+2*s] = v, v
	v = avg3(k, j, i)
	dst[1+2*s], dst[3+3*s] = v, v
	dst[1+3*s] = avg3(l, k, j)
}
