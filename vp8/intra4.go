package vp8

import (
	"encoding/binary"
	"math"
)

const maxLevelTable = maxLevel + 1

type ctxCosts struct {
	small  [16]uint16
	eob    uint16
	notEob uint16
	zero   uint16
	lvl    [10]uint16
}

type levelCostTables struct {
	bands [numBlockTypes][numBands][numCtx]ctxCosts
	ptr   [numBlockTypes][17]*[numCtx]ctxCosts
}

var levelCat, levelTailCost = func() ([maxLevelTable]uint8, [maxLevelTable]uint16) {
	var cat [maxLevelTable]uint8
	var tail [maxLevelTable]uint16

	for v := 1; v < maxLevelTable; v++ {
		switch {
		case v <= 4:
			cat[v] = uint8(v - 1)
		case v < 7:
			cat[v] = 4
			tail[v] = uint16(probCost(159, v-5))
		case v < 11:
			cat[v] = 5
			tail[v] = uint16(probCost(165, (v-7)>>1) + probCost(145, (v-7)&1))
		default:
			c := 0
			for c < 3 && v >= 3+8<<(c+1) {
				c++
			}
			cat[v] = uint8(6 + c)
			probs := catProbs[c]
			rem := v - (3 + 8<<c)
			cost := 0
			for i, prob := range probs {
				cost += probCost(prob, (rem>>(len(probs)-1-i))&1)
			}
			tail[v] = uint16(cost)
		}
	}

	return cat, tail
}()

func (t *levelCostTables) build(p *proba) {
	for ty := range numBlockTypes {
		for b := range numBands {
			for c := range numCtx {
				pr := &p.bands[ty][b][c]
				dst := &t.bands[ty][b][c]

				dst.eob = uint16(probCost(pr[0], 0))
				dst.notEob = uint16(probCost(pr[0], 1))
				dst.zero = uint16(probCost(pr[1], 0))

				nzBase := probCost(pr[1], 1) + 256
				dst.lvl[0] = uint16(nzBase + probCost(pr[2], 0))

				large := nzBase + probCost(pr[2], 1)
				small := large + probCost(pr[3], 0)
				dst.lvl[1] = uint16(small + probCost(pr[4], 0))
				s34 := small + probCost(pr[4], 1)
				dst.lvl[2] = uint16(s34 + probCost(pr[5], 0))
				dst.lvl[3] = uint16(s34 + probCost(pr[5], 1))

				big := large + probCost(pr[3], 1)
				mid := big + probCost(pr[6], 0)
				dst.lvl[4] = uint16(mid + probCost(pr[7], 0))
				dst.lvl[5] = uint16(mid + probCost(pr[7], 1))

				catBase := big + probCost(pr[6], 1)
				for k := range 4 {
					bit1 := k >> 1
					dst.lvl[6+k] = uint16(catBase + probCost(pr[8], bit1) + probCost(pr[9+bit1], k&1))
				}

				// After a zero, the next symbol has no end-of-block bit.
				// Include it in the other contexts for the common levels.
				extra := uint16(0)
				if c != 0 {
					extra = dst.notEob
				}
				dst.small[0] = extra + dst.zero
				for v := 1; v < len(dst.small); v++ {
					dst.small[v] = extra + dst.lvl[levelCat[v]] + levelTailCost[v]
				}
			}
		}

		for n := range 17 {
			t.ptr[ty][n] = &t.bands[ty][coeffBands[n]]
		}
	}
}

func coeffCostFast(bands *[17]*[numCtx]ctxCosts, ctx, first int, levels []int16, nz int) int {
	c := &bands[first][ctx]
	if first >= nz {
		return int(c.eob)
	}

	// The first symbol always carries an end-of-block decision, even
	// when neither neighboring block has nonzero coefficients.
	cost := 0
	if ctx == 0 {
		cost = int(c.notEob)
	}
	for n := first; n < nz; n++ {
		// Level signs are unpredictable. Take the magnitude without a branch.
		level := levels[n]
		sign := level >> 15
		v := int(uint16((level ^ sign) - sign))
		if v < len(c.small) {
			cost += int(c.small[v])
		} else {
			if ctx != 0 {
				cost += int(c.notEob)
			}
			cost += int(c.lvl[levelCat[v]]) + int(levelTailCost[v])
		}
		ctx = min(v, 2)
		c = &bands[n+1][ctx]
	}
	if nz < 16 {
		cost += int(c.eob)
	}

	return cost
}

var bitCost = func() [257]uint16 {
	var t [257]uint16

	for p := 1; p <= 256; p++ {
		t[p] = uint16(-math.Log2(float64(p)/256) * 256)
	}

	t[0] = t[1]

	return t
}()

func probCost(p uint8, bit int) int {
	if bit == 0 {
		return int(bitCost[p])
	}

	return int(bitCost[256-int(p)])
}

type bModeStep struct{ idx, bit uint8 }

var bModePath = [numBModes][]bModeStep{
	bDCPred: {{0, 0}},
	bTMPred: {{0, 1}, {1, 0}},
	bVEPred: {{0, 1}, {1, 1}, {2, 0}},
	bHEPred: {{0, 1}, {1, 1}, {2, 1}, {3, 0}, {4, 0}},
	bRDPred: {{0, 1}, {1, 1}, {2, 1}, {3, 0}, {4, 1}, {5, 0}},
	bVRPred: {{0, 1}, {1, 1}, {2, 1}, {3, 0}, {4, 1}, {5, 1}},
	bLDPred: {{0, 1}, {1, 1}, {2, 1}, {3, 1}, {6, 0}},
	bVLPred: {{0, 1}, {1, 1}, {2, 1}, {3, 1}, {6, 1}, {7, 0}},
	bHDPred: {{0, 1}, {1, 1}, {2, 1}, {3, 1}, {6, 1}, {7, 1}, {8, 0}},
	bHUPred: {{0, 1}, {1, 1}, {2, 1}, {3, 1}, {6, 1}, {7, 1}, {8, 1}},
}

func putBMode(w *boolEnc, p *[numBModes - 1]uint8, mode uint8) {
	for _, s := range bModePath[mode] {
		w.putBit(int(s.bit), p[s.idx])
	}
}

var bModeCost = func() *[numBModes][numBModes][numBModes]uint16 {
	t := new([numBModes][numBModes][numBModes]uint16)

	for a := range numBModes {
		for b := range numBModes {
			p := &bModeProbs[a][b]

			for mode := range numBModes {
				cost := 0

				for _, s := range bModePath[mode] {
					cost += probCost(p[s.idx], int(s.bit))
				}

				t[a][b][mode] = uint16(cost)
			}
		}
	}

	return t
}()

func largeValueCost(p *[numProbas]uint8, v int32) int {
	if v < 5 {
		cost := probCost(p[3], 0)

		if v == 2 {
			return cost + probCost(p[4], 0)
		}

		return cost + probCost(p[4], 1) + probCost(p[5], int(v-3))
	}

	cost := probCost(p[3], 1)

	if v < 11 {
		cost += probCost(p[6], 0)

		if v < 7 {
			return cost + probCost(p[7], 0) + probCost(159, int(v-5))
		}

		return cost + probCost(p[7], 1) + probCost(165, int(v-7)>>1) + probCost(145, int(v-7)&1)
	}

	cost += probCost(p[6], 1)

	cat := 0
	for cat < 3 && v >= 3+8<<(cat+1) {
		cat++
	}

	bit1 := cat >> 1

	cost += probCost(p[8], bit1) + probCost(p[9+bit1], cat&1)

	probs := catProbs[cat]
	v -= 3 + 8<<cat

	for i, prob := range probs {
		cost += probCost(prob, int(v>>(len(probs)-1-i))&1)
	}

	return cost
}

func coeffCost(bands *[17]*bandProbs, ctx, first int, levels []int16, nz int) int {
	p := &bands[first][ctx]
	cost := 0

	for n := first; n < 16; {
		if n >= nz {
			return cost + probCost(p[0], 0)
		}

		cost += probCost(p[0], 1)

		for levels[n] == 0 {
			cost += probCost(p[1], 0)
			n++
			p = &bands[n][0]
		}

		cost += probCost(p[1], 1)

		v := int32(levels[n])
		if v < 0 {
			v = -v
		}

		next := bands[n+1]

		if v == 1 {
			cost += probCost(p[2], 0)
			p = &next[1]
		} else {
			cost += probCost(p[2], 1)
			cost += largeValueCost(p, v)
			p = &next[2]
		}

		cost += 256
		n++
	}

	return cost
}

func (e *mbEncoder) pickIntra4(mbX, mbY int, m *mbData, lv *mbLevels, limit int) (int, uint32, bool) {
	b := e.row.yuv[:]

	e.row.fillTopRight(mbX, mbY)

	top := e.frame.rec.intraT[4*mbX : 4*mbX+4 : 4*mbX+4]
	left := &e.leftB

	levels := &e.i4Levels
	coeffs := &e.i4Coeffs

	// fixedCostsI16 includes its type bit. Charge Intra4 its own bit once.
	score := e.lambdaMode * probCost(145, 0)
	header := 0
	bits := uint32(0)

	tnz, lnz := e.topNZ, e.leftNZ
	costs3 := &e.frame.costs.ptr[3]
	modes := e.frame.i4Modes
	refine := e.frame.trellis && !e.frame.trellisAll

	for n := range 16 {
		off := yOff + scan[n]
		x, y := n&3, n>>2

		probs := &bModeCost[top[x]][left[y]]

		bestScore, bestMode, bestNz := math.MaxInt, 0, 0
		modeScore := 0
		ctx := tnz[x] + lnz[y]
		var bestRec [4]uint32

		for mode := range modes {
			rate := int(probs[mode])
			if e.lambdaI4*rate >= bestScore {
				continue
			}

			predLuma4[mode](b, off)
			fTransformFast(e.sc[:], b, off, off, coeffs[:])

			var nz int
			if e.frame.trellisAll {
				nz = trellisQuantizeCosts(costs3, coeffs[:], levels[:], &e.y1, ctx, 0, e.lambdaTrellisI4)
			} else {
				nz = quantizeBlockFast(coeffs[:], levels[:], &e.y1, 0)
			}

			if nz > 0 {
				transformOneFast(coeffs[:], b, off)
			}

			distortion := 256 * sseFast(e.sc[:], b, off, 4)
			s := distortion + e.lambdaI4*rate

			if s >= bestScore {
				continue
			}

			residual := coeffCostFast(costs3, ctx, 0, levels[:], nz)
			s += e.lambdaI4Residual * residual

			if s < bestScore {
				bestScore, bestMode, bestNz = s, mode, nz
				// Compare against Intra16 with the same rate weight.
				modeScore = distortion + e.lambdaMode*(rate+residual)

				copy(m.coeffs[16*n:16*n+16], coeffs[:])
				copy(lv.levels[n][:], levels[:])
				if !refine {
					bestRec[0] = binary.LittleEndian.Uint32(b[off : off+4])
					bestRec[1] = binary.LittleEndian.Uint32(b[off+bps : off+bps+4])
					bestRec[2] = binary.LittleEndian.Uint32(b[off+2*bps : off+2*bps+4])
					bestRec[3] = binary.LittleEndian.Uint32(b[off+3*bps : off+3*bps+4])
				}
			}
		}

		if refine {
			predLuma4[bestMode](b, off)
			fTransformFast(e.sc[:], b, off, off, coeffs[:])

			bestNz = trellisQuantizeCosts(costs3, coeffs[:], levels[:], &e.y1, ctx, 0, e.lambdaTrellisI4)

			copy(m.coeffs[16*n:16*n+16], coeffs[:])
			copy(lv.levels[n][:], levels[:])

			if bestNz > 0 {
				transformOneFast(m.coeffs[16*n:16*n+16], b, off)
			}
		} else {
			binary.LittleEndian.PutUint32(b[off:off+4], bestRec[0])
			binary.LittleEndian.PutUint32(b[off+bps:off+bps+4], bestRec[1])
			binary.LittleEndian.PutUint32(b[off+2*bps:off+2*bps+4], bestRec[2])
			binary.LittleEndian.PutUint32(b[off+3*bps:off+3*bps+4], bestRec[3])
		}

		tnz[x] = b2i(bestNz > 0)
		lnz[y] = tnz[x]

		m.imodes[n] = uint8(bestMode)
		lv.nz[n] = bestNz
		bits = nzCodeBits(bits, bestNz, m.coeffs[16*n] != 0)

		top[x] = uint8(bestMode)
		left[y] = uint8(bestMode)

		header += int(probs[bestMode])
		score += modeScore

		if header > e.frame.i4HeaderBits || score >= limit {
			return 0, 0, false
		}
	}

	return score, bits, true
}
