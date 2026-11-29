package vp9

type scanOrder struct {
	scan      []int16
	neighbors []int16
}

func scanOf(s []int16, n [][2]int16) scanOrder {
	flat := make([]int16, 0, 2*len(n))
	for _, p := range n {
		flat = append(flat, p[0], p[1])
	}

	return scanOrder{scan: s, neighbors: flat}
}

var (
	scanDefault4  = scanOf(defaultScan4x4[:], defaultScan4x4Neighbors[:])
	scanRow4      = scanOf(rowScan4x4[:], rowScan4x4Neighbors[:])
	scanCol4      = scanOf(colScan4x4[:], colScan4x4Neighbors[:])
	scanDefault8  = scanOf(defaultScan8x8[:], defaultScan8x8Neighbors[:])
	scanRow8      = scanOf(rowScan8x8[:], rowScan8x8Neighbors[:])
	scanCol8      = scanOf(colScan8x8[:], colScan8x8Neighbors[:])
	scanDefault16 = scanOf(defaultScan16x16[:], defaultScan16x16Neighbors[:])
	scanRow16     = scanOf(rowScan16x16[:], rowScan16x16Neighbors[:])
	scanCol16     = scanOf(colScan16x16[:], colScan16x16Neighbors[:])
	scanDefault32 = scanOf(defaultScan32x32[:], defaultScan32x32Neighbors[:])
)

var scanOrders = [4][4]*scanOrder{
	{&scanDefault4, &scanRow4, &scanCol4, &scanDefault4},
	{&scanDefault8, &scanRow8, &scanCol8, &scanDefault8},
	{&scanDefault16, &scanRow16, &scanCol16, &scanDefault16},
	{&scanDefault32, &scanDefault32, &scanDefault32, &scanDefault32},
}

func (t *tile) decodeCoefs(plane, tx int, dq *[2]int32, ctx int, sc *scanOrder, ref int) int {
	d := t.d
	r := &t.r
	maxEOB := 16 << (tx << 1)
	ptype := 0
	if plane > 0 {
		ptype = 1
	}
	probs := &d.fc.coef[tx][ptype][ref]
	var counts *[6][6][4]uint32
	var eobCounts *[6][6]uint32
	if t.counts != nil {
		counts = &t.counts.coef[tx][ptype][ref]
		eobCounts = &t.counts.eobBranch[tx][ptype][ref]
	}
	bands := coefBand8x8Plus[:]
	if tx == tx4x4 {
		bands = coefBand4x4[:]
	}
	dqShift := 0
	if tx == tx32x32 {
		dqShift = 1
	}
	cat6 := cat6ProbHigh12[4:]
	switch d.cc.bitDepth {
	case 10:
		cat6 = cat6ProbHigh12[2:]
	case 12:
		cat6 = cat6ProbHigh12[:]
	}
	scan := sc.scan
	nb := sc.neighbors
	cache := &t.tokenCache
	coef := t.coef[:]
	dqv := dq[0]
	c := 0
	for c < maxEOB {
		band := bands[c]
		p := &probs[band][ctx]
		if counts != nil {
			eobCounts[band][ctx]++
		}
		if r.Bit(p[0]) == 0 {
			if counts != nil {
				counts[band][ctx][3]++
			}

			break
		}
		for r.Bit(p[1]) == 0 {
			if counts != nil {
				counts[band][ctx][0]++
			}
			dqv = dq[1]
			cache[scan[c]] = 0
			c++
			if c >= maxEOB {
				return c
			}
			ctx = (1 + int(cache[nb[2*c]]) + int(cache[nb[2*c+1]])) >> 1
			band = bands[c]
			p = &probs[band][ctx]
		}
		var v int64
		if r.Bit(p[2]) == 0 {
			if counts != nil {
				counts[band][ctx][1]++
			}
			cache[scan[c]] = 1
			v = int64(dqv) >> dqShift
		} else {
			if counts != nil {
				counts[band][ctx][2]++
			}
			pp := &pareto8Full[p[2]-1]
			if r.Bit(pp[0]) != 0 {
				var val int
				if r.Bit(pp[3]) != 0 {
					cache[scan[c]] = 5
					if r.Bit(pp[5]) != 0 {
						if r.Bit(pp[7]) != 0 {
							val = 67 + t.readCoeff(cat6)
						} else {
							val = 35 + t.readCoeff(cat5Prob)
						}
					} else if r.Bit(pp[6]) != 0 {
						val = 19 + t.readCoeff(cat4Prob)
					} else {
						val = 11 + t.readCoeff(cat3Prob)
					}
				} else {
					cache[scan[c]] = 4
					if r.Bit(pp[4]) != 0 {
						val = 7 + t.readCoeff(cat2Prob)
					} else {
						val = 5 + t.readCoeff(cat1Prob)
					}
				}
				v = int64(val) * int64(dqv) >> dqShift
			} else if r.Bit(pp[1]) != 0 {
				cache[scan[c]] = 3
				v = int64(3+r.Bit(pp[2])) * int64(dqv) >> dqShift
			} else {
				cache[scan[c]] = 2
				v = 2 * int64(dqv) >> dqShift
			}
		}
		coef[scan[c]] = int32(r.Signed(int32(v)))
		c++
		if c < maxEOB {
			ctx = (1 + int(cache[nb[2*c]]) + int(cache[nb[2*c+1]])) >> 1
		}
		dqv = dq[1]
	}

	return c
}

func (t *tile) readCoeff(probs []uint8) int {
	v := 0
	for _, p := range probs {
		v = v<<1 | t.r.Bit(p)
	}

	return v
}

func (t *tile) decodeBlockTokens(plane, row, col, tx int, sc *scanOrder) int {
	pd := &t.planes[plane]
	a := t.d.aboveNonzero[plane][pd.aboveOff+col:]
	l := t.leftNonzero[plane][pd.leftOff+row:]
	n := 1 << tx
	ctx := 0
	for i := range n {
		if a[i] != 0 {
			ctx++

			break
		}
	}
	for i := range n {
		if l[i] != 0 {
			ctx++

			break
		}
	}
	ref := 0
	if t.mi.isInter() {
		ref = 1
	}
	dq := &t.d.segDequant[t.mi.segID][min(plane, 1)]
	eob := t.decodeCoefs(plane, tx, dq, ctx, sc, ref)
	v := uint8(0)
	if eob > 0 {
		v = 1
	}
	wa := n
	if t.maxBlocksWide > 0 && col+n > t.maxBlocksWide {
		wa = max(t.maxBlocksWide-col, 0)
	}
	hl := n
	if t.maxBlocksHigh > 0 && row+n > t.maxBlocksHigh {
		hl = max(t.maxBlocksHigh-row, 0)
	}
	for i := range n {
		a[i] = 0
		l[i] = 0
	}
	for i := range wa {
		a[i] = v
	}
	for i := range hl {
		l[i] = v
	}

	return eob
}
