package webp

import "math"

const (
	maxHuffImageSize = 1024
	minHistoBits     = 2
	maxHistoBits     = 9
	metaBins         = 64
)

func histoBits(method, xsize, ysize int, palette bool) uint {
	b := 7 - method
	if palette {
		b = 9 - method
	}

	b = min(max(b, minHistoBits), maxHistoBits)

	for b < maxHistoBits && subSampleSize(xsize, b)*subSampleSize(ysize, b) > maxHuffImageSize {
		b++
	}

	return uint(b)
}

func (h *histogram) addRef(r ref, xsize int) {
	switch r.mode {
	case refLiteral:
		h.literal[r.value>>8&0xff]++
		h.red[r.value>>16&0xff]++
		h.blue[r.value&0xff]++
		h.alpha[r.value>>24]++
		h.litCount++
	case refCache:
		h.literal[numLiteralCodes+numLengthCodes+int(r.value)]++
	default:
		code, _, _ := prefixEncode(int(r.len))
		h.literal[numLiteralCodes+code]++

		code, _, _ = prefixEncode(distanceToPlaneCode(xsize, int(r.value)))
		h.dist[code]++
	}
}

func (h *histogram) addRefGreen(r ref, xsize int) {
	switch r.mode {
	case refLiteral:
		h.literal[r.value>>8&0xff]++
		h.litCount++
	case refCache:
		h.literal[numLiteralCodes+numLengthCodes+int(r.value)]++
	default:
		code, _, _ := prefixEncode(int(r.len))
		h.literal[numLiteralCodes+code]++

		code, _, _ = prefixEncode(distanceToPlaneCode(xsize, int(r.value)))
		h.dist[code]++
	}
}

func (h *histogram) add(o *histogram) {
	h.litCount += o.litCount
	lit := h.literal
	olit := o.literal[:len(lit)]
	for i, v := range olit {
		lit[i] += v
	}

	for i, v := range o.red {
		h.red[i] += v
	}

	for i, v := range o.blue {
		h.blue[i] += v
	}

	for i, v := range o.alpha {
		h.alpha[i] += v
	}

	for i, v := range o.dist {
		h.dist[i] += v
	}
}

func (h *histogram) addGreen(o *histogram) {
	h.litCount += o.litCount
	lit := h.literal
	olit := o.literal[:len(lit)]
	for i, v := range olit {
		lit[i] += v
	}

	for i, v := range o.dist {
		h.dist[i] += v
	}
}

func (h *histogram) planes() [treesPerGroup][]uint32 {
	return [treesPerGroup][]uint32{
		h.literal, h.red[:], h.blue[:], h.alpha[:], h.dist[:],
	}
}

func planeCost(p []uint32) float64 {
	sum, used, total := uint32(0), 0, 0.0

	for _, v := range p {
		if v == 0 {
			continue
		}

		used++
		sum += v
		total += shannon(v)
	}

	return shannon(sum) - total + float64(5*used) + 40
}

func planeMergeCost(x, y []uint32) float64 {
	sum, used, total := uint32(0), 0, 0.0
	if len(x) == 0 {
		return 40
	}
	y = y[:len(x)]

	for i, xi := range x {
		v := xi + y[i]

		if v == 0 {
			continue
		}

		used++
		sum += v
		total += shannon(v)
	}

	return shannon(sum) - total + float64(5*used) + 40
}

func (h *histogram) cost(greenOnly bool) float64 {
	if greenOnly {
		c := planeCost(h.literal) + planeCost(h.dist[:])
		if h.litCount > 0 {
			return c + 3*45
		}
		return c + 3*40
	}

	return planeCost(h.literal) + planeCost(h.red[:]) +
		planeCost(h.blue[:]) + planeCost(h.alpha[:]) + planeCost(h.dist[:])
}

func (e *losslessEncoder) blockHistograms(refs []ref, xsize, ysize int, bits, cacheBits uint, greenOnly bool) (int, uint32) {
	mw, mh := subSampleSize(xsize, int(bits)), subSampleSize(ysize, int(bits))
	n := mw * mh

	if cap(e.blocks) < n {
		e.blocks = make([]histogram, n)
	}

	e.blocks = e.blocks[:n]

	if greenOnly {
		for i := range e.blocks {
			e.blocks[i].resetGreen(cacheBits)
		}
	} else {
		for i := range e.blocks {
			e.blocks[i].reset(cacheBits)
		}
	}

	x, y := 0, 0
	var sampleLit uint32
	hasLit := false

	if greenOnly {
		for _, r := range refs {
			if !hasLit && r.mode == refLiteral {
				sampleLit = r.value
				hasLit = true
			}
			e.blocks[(y>>bits)*mw+(x>>bits)].addRefGreen(r, xsize)

			x += int(r.len)
			for x >= xsize {
				x -= xsize
				y++
			}
		}
	} else {
		for _, r := range refs {
			e.blocks[(y>>bits)*mw+(x>>bits)].addRef(r, xsize)

			x += int(r.len)
			for x >= xsize {
				x -= xsize
				y++
			}
		}
	}

	return n, sampleLit
}

func (e *losslessEncoder) clusterBlocks(n int, cacheBits uint, greenOnly bool, sampleLit uint32) int {
	costs := e.blockCosts[:0]

	lo, hi := math.Inf(1), math.Inf(-1)

	for i := range n {
		c := e.blocks[i].cost(greenOnly)
		costs = append(costs, c)

		lo, hi = min(lo, c), max(hi, c)
	}

	e.blockCosts = costs

	bin := e.blockBins[:0]
	for range metaBins {
		bin = append(bin, -1)
	}

	e.blockBins = bin

	groups := 0

	if cap(e.groupHist) < metaBins {
		e.groupHist = make([]histogram, metaBins)
	}

	e.groupHist = e.groupHist[:0]

	if cap(e.blockGroup) < n {
		e.blockGroup = make([]int, n)
	}

	e.blockGroup = e.blockGroup[:n]

	span := hi - lo

	for i := range n {
		k := 0
		if span > 0 {
			k = min(int(float64(metaBins)*(costs[i]-lo)/span), metaBins-1)
		}

		if bin[k] < 0 {
			bin[k] = groups
			groups++

			e.groupHist = e.groupHist[:groups]
			if greenOnly {
				e.groupHist[groups-1].resetGreen(cacheBits)
			} else {
				e.groupHist[groups-1].reset(cacheBits)
			}
		}

		e.blockGroup[i] = bin[k]
		if greenOnly {
			e.groupHist[bin[k]].addGreen(&e.blocks[i])
		} else {
			e.groupHist[bin[k]].add(&e.blocks[i])
		}
	}

	return e.mergeGroups(n, groups, cacheBits, greenOnly, sampleLit)
}

func (ha *histogram) mergedCost(hb *histogram, greenOnly bool) float64 {
	if greenOnly {
		c := planeMergeCost(ha.literal, hb.literal) + planeMergeCost(ha.dist[:], hb.dist[:])
		if ha.litCount+hb.litCount > 0 {
			return c + 3*45
		}
		return c + 3*40
	}

	return planeMergeCost(ha.literal, hb.literal) +
		planeMergeCost(ha.red[:], hb.red[:]) +
		planeMergeCost(ha.blue[:], hb.blue[:]) +
		planeMergeCost(ha.alpha[:], hb.alpha[:]) +
		planeMergeCost(ha.dist[:], hb.dist[:])
}

func (e *losslessEncoder) mergeGroups(n, groups int, cacheBits uint, greenOnly bool, sampleLit uint32) int {
	cost := e.groupCost[:0]

	for g := range groups {
		cost = append(cost, e.groupHist[g].cost(greenOnly))
	}

	e.groupCost = cost

	if cap(e.pairCost) < metaBins*metaBins {
		e.pairCost = make([]float64, metaBins*metaBins)
	}

	pair := e.pairCost[:metaBins*metaBins]

	for a := range groups {
		for b := a + 1; b < groups; b++ {
			pair[a*metaBins+b] = e.groupHist[a].mergedCost(&e.groupHist[b], greenOnly)
		}
	}

	for groups > 1 {
		bestGain, bestA, bestB := 0.0, -1, -1

		for a := range groups {
			for b := a + 1; b < groups; b++ {
				if gain := cost[a] + cost[b] - pair[a*metaBins+b]; gain > bestGain {
					bestGain, bestA, bestB = gain, a, b
				}
			}
		}

		if bestA < 0 {
			break
		}

		if greenOnly {
			e.groupHist[bestA].addGreen(&e.groupHist[bestB])
		} else {
			e.groupHist[bestA].add(&e.groupHist[bestB])
		}
		cost[bestA] = pair[bestA*metaBins+bestB]

		e.groupHist[bestB], e.groupHist[groups-1] = e.groupHist[groups-1], e.groupHist[bestB]
		cost[bestB] = cost[groups-1]

		groups--

		for i := range n {
			switch e.blockGroup[i] {
			case bestB:
				e.blockGroup[i] = bestA
			case groups:
				e.blockGroup[i] = bestB
			}
		}

		e.groupHist = e.groupHist[:groups]

		for _, g := range [2]int{bestA, bestB} {
			if g >= groups {
				continue
			}

			for o := range groups {
				if o == g {
					continue
				}

				lo, hi := min(g, o), max(g, o)
				pair[lo*metaBins+hi] = e.groupHist[lo].mergedCost(&e.groupHist[hi], greenOnly)
			}
		}
	}

	if (greenOnly || e.method >= 4) && !e.palettized && groups > 1 {
		groups = e.remapBlocks(groups, cacheBits, greenOnly)
	}

	if greenOnly && groups > 1 {
		r0 := sampleLit >> 16 & 0xff
		b0 := sampleLit & 0xff
		a0 := sampleLit >> 24
		for g := range groups {
			h := &e.groupHist[g]
			clear(h.red[:])
			clear(h.blue[:])
			clear(h.alpha[:])
			if h.litCount > 0 {
				h.red[r0] = h.litCount
				h.blue[b0] = h.litCount
				h.alpha[a0] = h.litCount
			}
		}
	}

	return groups
}

// Initial clustering bins tiles by their coding cost. Equally expensive
// tiles can use different symbols, especially on gradients. Reassign each
// tile to the tree whose cost increases least, then rebuild the histograms.
func (e *losslessEncoder) remapBlocks(groups int, cacheBits uint, greenOnly bool) int {
	for i := range e.blocks {
		b := &e.blocks[i]
		best := math.Inf(1)
		for g := range groups {
			c := e.groupHist[g].mergedCost(b, greenOnly) - e.groupCost[g]
			if c < best {
				e.blockGroup[i], best = g, c
			}
		}
	}
	// The decoder infers the number of trees from the highest group
	// in the map. Remove unused groups before writing the tree list.
	var remap [metaBins]int
	n := 0
	for i, g := range e.blockGroup {
		if remap[g] == 0 {
			if greenOnly {
				e.groupHist[n].resetGreen(cacheBits)
			} else {
				e.groupHist[n].reset(cacheBits)
			}
			n++
			remap[g] = n
		}
		id := remap[g] - 1
		e.blockGroup[i] = id
		if greenOnly {
			e.groupHist[id].addGreen(&e.blocks[i])
		} else {
			e.groupHist[id].add(&e.blocks[i])
		}
	}
	e.groupHist = e.groupHist[:n]
	return n
}

func (e *losslessEncoder) metaImage(n int) []uint32 {
	if cap(e.meta) < n {
		e.meta = make([]uint32, n)
	}

	e.meta = e.meta[:n]

	for i := range n {
		e.meta[i] = argbBlack | uint32(e.blockGroup[i])<<8
	}

	return e.meta
}

func (e *losslessEncoder) metaGroups(refs []ref, xsize, ysize int, cacheBits uint, greenOnly bool) (uint, int, int) {
	bits := histoBits(e.method, xsize, ysize, e.palettized)
	n, sampleLit := e.blockHistograms(refs, xsize, ysize, bits, cacheBits, greenOnly)

	if n < 2 {
		return bits, 1, 1
	}

	return bits, subSampleSize(xsize, int(bits)), e.clusterBlocks(n, cacheBits, greenOnly, sampleLit)
}

func (e *losslessEncoder) storeGroupCodes(w *lbitWriter, groups int, cacheBits uint) {
	if cap(e.groupCodes) < groups {
		e.groupCodes = make([][treesPerGroup]huffCode, groups)
	}

	e.groupCodes = e.groupCodes[:groups]

	for g := range groups {
		e.buildCodesFrom(&e.groupHist[g], &e.groupCodes[g], cacheBits)
		e.storeCodesFrom(w, &e.groupCodes[g])
	}
}
