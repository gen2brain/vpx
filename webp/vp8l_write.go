package webp

import "math/bits"

type histogram struct {
	literal  []uint32
	red      [numLiteralCodes]uint32
	blue     [numLiteralCodes]uint32
	alpha    [numLiteralCodes]uint32
	dist     [numDistanceCodes]uint32
	litCount uint32
}

func (h *histogram) reset(cacheBits uint) {
	n := numLiteralCodes + numLengthCodes

	if cacheBits > 0 {
		n += 1 << cacheBits
	}

	if cap(h.literal) < n {
		h.literal = make([]uint32, n)
	}

	h.literal = h.literal[:n]
	h.litCount = 0

	clear(h.literal)
	clear(h.red[:])
	clear(h.blue[:])
	clear(h.alpha[:])
	clear(h.dist[:])
}

func (h *histogram) resetGreen(cacheBits uint) {
	n := numLiteralCodes + numLengthCodes

	if cacheBits > 0 {
		n += 1 << cacheBits
	}

	if cap(h.literal) < n {
		h.literal = make([]uint32, n)
	}

	h.literal = h.literal[:n]
	h.litCount = 0

	clear(h.literal)
	clear(h.dist[:])
}

func prefixEncode(v int) (code int, nbits uint, extra uint32) {
	d := v - 1

	if d < 4 {
		return d, 0, 0
	}

	high := bits.Len32(uint32(d)) - 1
	second := d >> (high - 1) & 1

	nbits = uint(high - 1)

	return 2*high + second, nbits, uint32(d) & (1<<nbits - 1)
}

func distanceToPlaneCode(xsize, dist int) int {
	if dist > 7*xsize+8 {
		return dist + codeToPlaneCodes
	}

	y := dist / xsize
	x := dist - y*xsize

	if x <= 8 && y < 8 {
		return int(planeToCode[y*16+8-x]) + 1
	}

	if x > xsize-8 && y < 7 {
		return int(planeToCode[(y+1)*16+8+xsize-x]) + 1
	}

	return dist + codeToPlaneCodes
}

func (h *histogram) storeRefs(refs []ref, xsize int) {
	for _, r := range refs {
		switch r.mode {
		case refLiteral:
			h.literal[r.value>>8&0xff]++
			h.red[r.value>>16&0xff]++
			h.blue[r.value&0xff]++
			h.alpha[r.value>>24]++
		case refCache:
			h.literal[numLiteralCodes+numLengthCodes+int(r.value)]++
		default:
			code, _, _ := prefixEncode(int(r.len))
			h.literal[numLiteralCodes+code]++

			code, _, _ = prefixEncode(distanceToPlaneCode(xsize, int(r.value)))
			h.dist[code]++
		}
	}
}

type losslessEncoder struct {
	chain   hashChain
	builder huffBuilder
	hist    histogram
	refs    []ref
	alt     []ref
	codes   [treesPerGroup]huffCode
	cache   colorCache
	pmap    paletteMap
	palette []uint32
	deltas  []uint32
	packed  []uint32
	modes   []uint32
	rows    []uint32
	out     []byte

	blocks     []histogram
	blockCosts []float64
	blockBins  []int
	blockGroup []int
	groupHist  []histogram
	groupCodes [][treesPerGroup]huffCode
	groupCost  []float64
	pairCost   []float64
	meta       []uint32
	cross      []uint32
	snap       []byte
	metaSnap   []byte
	model      costModel
	cost       []float64
	dpLen      []uint16
	optimal    bool
	topRefs    []ref

	method     int
	palettized bool
}

func (e *losslessEncoder) release() {
	e.refs = e.refs[:0]
	e.alt = e.alt[:0]
	e.out = e.out[:0]
}

func (e *losslessEncoder) alphabets(cacheBits uint) [treesPerGroup]int {
	sizes := alphabetSize

	if cacheBits > 0 {
		sizes[greenTree] += 1 << cacheBits
	}

	return sizes
}

func (e *losslessEncoder) buildCodes(cacheBits uint) {
	e.buildCodesFrom(&e.hist, &e.codes, cacheBits)
}

func (e *losslessEncoder) buildCodesFrom(h *histogram, codes *[treesPerGroup]huffCode, cacheBits uint) {
	sizes := e.alphabets(cacheBits)
	hists := h.planes()

	for i, n := range sizes {
		c := &codes[i]

		if cap(c.lengths) < n {
			c.lengths = make([]uint8, n)
			c.codes = make([]uint16, n)
		}

		c.lengths, c.codes = c.lengths[:n], c.codes[:n]

		e.builder.build(hists[i][:n], maxCodeLength, c)
	}
}

func (e *losslessEncoder) storeCodes(w *lbitWriter) {
	e.storeCodesFrom(w, &e.codes)
}

func (e *losslessEncoder) storeCodesFrom(w *lbitWriter, codes *[treesPerGroup]huffCode) {
	for i := range codes {
		e.builder.storeCode(w, &codes[i])
		clearIfSingle(&codes[i])
	}
}

func writeSymbol(w *lbitWriter, c *huffCode, s int) {
	w.write(uint32(c.codes[s]), uint(c.lengths[s]))
}

func writeRef(w *lbitWriter, codes *[treesPerGroup]huffCode, r ref, xsize int) {
	switch r.mode {
	case refLiteral:
		writeSymbol(w, &codes[greenTree], int(r.value>>8&0xff))
		writeSymbol(w, &codes[redTree], int(r.value>>16&0xff))
		writeSymbol(w, &codes[blueTree], int(r.value&0xff))
		writeSymbol(w, &codes[alphaTree], int(r.value>>24))
	case refCache:
		writeSymbol(w, &codes[greenTree], numLiteralCodes+numLengthCodes+int(r.value))
	default:
		code, n, extra := prefixEncode(int(r.len))

		writeSymbol(w, &codes[greenTree], numLiteralCodes+code)
		w.write(extra, n)

		code, n, extra = prefixEncode(distanceToPlaneCode(xsize, int(r.value)))

		writeSymbol(w, &codes[distTree], code)
		w.write(extra, n)
	}
}

func (e *losslessEncoder) storeImage(w *lbitWriter, refs []ref, xsize int) {
	for _, r := range refs {
		writeRef(w, &e.codes, r, xsize)
	}
}

func (e *losslessEncoder) storeMetaImage(w *lbitWriter, refs []ref, xsize, mw int, bits uint) {
	x, y := 0, 0

	for _, r := range refs {
		writeRef(w, &e.groupCodes[e.blockGroup[(y>>bits)*mw+(x>>bits)]], r, xsize)

		x += int(r.len)
		for x >= xsize {
			x -= xsize
			y++
		}
	}
}

func refsExtraBits(refs []ref, xsize int) int {
	n := 0

	for _, r := range refs {
		if r.mode != refCopy {
			continue
		}

		_, ln, _ := prefixEncode(int(r.len))
		_, dn, _ := prefixEncode(distanceToPlaneCode(xsize, int(r.value)))

		n += int(ln + dn)
	}

	return n
}

func (e *losslessEncoder) codeCost() int {
	hists := e.hist.planes()

	cost := 0

	for i, c := range e.codes {
		for s, l := range c.lengths {
			cost += int(l) * int(hists[i][s])
		}
	}

	return cost
}

func (e *losslessEncoder) refsCost(refs []ref, xsize int) int {
	e.hist.reset(0)
	e.hist.storeRefs(refs, xsize)
	e.buildCodes(0)

	return e.codeCost() + refsExtraBits(refs, xsize)
}

func (e *losslessEncoder) bestRefs(argb []uint32, xsize, quality int, lowEffort, greenOnly bool) ([]ref, uint, bool) {
	e.chain.fill(argb, xsize, quality, lowEffort)

	e.refs = backwardRefsLz77(argb, &e.chain, e.refs)

	if lowEffort {
		return e.refs, 0, false
	}

	e.alt = backwardRefsRle(argb, xsize, e.alt)
	if len(e.refs) == len(argb) && len(e.alt) == len(argb) {
		// Both parsers produced the same literal-only stream.
		return e.refs, 0, false
	}

	if e.refsCost(e.alt, xsize) < e.refsCost(e.refs, xsize) {
		e.refs, e.alt = e.alt, e.refs
	}

	if !e.optimal {
		return e.refs, 0, false
	}

	cacheBits := e.bestCacheBits(argb, e.refs, greenOnly)

	e.hist.reset(cacheBits)
	e.hist.storeRefs(e.refs, xsize)
	e.model.build(&e.hist, cacheBits)

	e.cost = grow(e.cost, len(argb))
	e.dpLen = grow(e.dpLen, len(argb))

	e.alt = backwardRefsCost(argb, xsize, &e.chain, cacheBits,
		&e.model, &e.cache, e.cost, e.dpLen, e.alt, greenOnly)

	if e.refsCost(e.alt, xsize) < e.refsCost(e.refs, xsize) {
		e.refs, e.alt = e.alt, e.refs

		return e.refs, 0, false
	}

	return e.refs, cacheBits, true
}

func (e *losslessEncoder) cacheCost(argb []uint32, refs []ref, cacheBits uint) float64 {
	e.hist.reset(cacheBits)

	if cacheBits > 0 {
		e.cache.init(cacheBits)
	}

	i := 0

	for _, r := range refs {
		if r.mode == refCopy {
			code, _, _ := prefixEncode(int(r.len))
			e.hist.literal[numLiteralCodes+code]++

			if cacheBits > 0 {
				for _, v := range argb[i : i+int(r.len)] {
					e.cache.insert(v)
				}
			}

			i += int(r.len)

			continue
		}

		v := r.value
		i++

		if cacheBits > 0 {
			key := e.cache.index(v)

			if e.cache.data[key] == v {
				e.hist.literal[numLiteralCodes+numLengthCodes+int(key)]++

				continue
			}

			e.cache.data[key] = v
		}

		e.hist.literal[v>>8&0xff]++
		e.hist.red[v>>16&0xff]++
		e.hist.blue[v&0xff]++
		e.hist.alpha[v>>24]++
	}

	return entropy(e.hist.literal) + entropy(e.hist.red[:]) +
		entropy(e.hist.blue[:]) + entropy(e.hist.alpha[:])
}

func (e *losslessEncoder) bestCacheBits(argb []uint32, refs []ref, greenOnly bool) uint {
	if greenOnly && len(argb) >= 4096 {
		return greenCacheBits(argb, refs)
	}
	best := uint(0)
	bestCost := e.cacheCost(argb, refs, 0)

	// Even single-channel palette indices can share cache symbols across
	// runs of different colors. Evaluate those hits just as for ARGB.
	for bits := uint(1); bits <= maxCacheBits; bits++ {
		if cost := e.cacheCost(argb, refs, bits); cost < bestCost {
			bestCost = cost
			best = bits
		}
	}

	return best
}

func (e *losslessEncoder) encodeImage(w *lbitWriter, argb []uint32, xsize, quality int, lowEffort, top, greenOnly bool) {
	refs, knownCache, hasCache := e.bestRefs(argb, xsize, quality, lowEffort, greenOnly)

	cacheBits := uint(0)

	if top && !lowEffort {
		if hasCache {
			cacheBits = knownCache
		} else {
			cacheBits = e.bestCacheBits(argb, refs, greenOnly)
		}

		if cacheBits > 0 {
			e.cache.init(cacheBits)
			applyCache(refs, argb, &e.cache)
		}
	}

	if cacheBits > 0 {
		w.write(1, 1)
		w.write(uint32(cacheBits), 4)
	} else {
		w.write(0, 1)
	}

	if top && e.optimal {
		ysize := (len(argb) + xsize - 1) / xsize

		if bits, mw, groups := e.metaGroups(refs, xsize, ysize, cacheBits, greenOnly); groups > 1 {
			e.topRefs = append(e.topRefs[:0], refs...)

			mh := subSampleSize(ysize, int(bits))

			mark := w.mark()
			e.writeGroups(w, xsize, mw, mh, bits, groups, cacheBits, quality)
			meta := w.count(mark)
			metaSnap := w.snapshot(mark, e.metaSnap)
			e.metaSnap = metaSnap.buf

			w.restore(mark)
			e.writeSingle(w, e.topRefs, xsize, cacheBits, true)
			single := w.count(mark)

			if meta < single {
				w.restore(mark)
				w.splice(mark, metaSnap)
			}

			return
		}
	}

	e.writeSingle(w, refs, xsize, cacheBits, top)
}

func (e *losslessEncoder) writeSingle(w *lbitWriter, refs []ref, xsize int, cacheBits uint, top bool) {
	if top {
		w.write(0, 1)
	}

	e.hist.reset(cacheBits)
	e.hist.storeRefs(refs, xsize)
	e.buildCodes(cacheBits)
	e.storeCodes(w)
	e.storeImage(w, refs, xsize)
}

func (e *losslessEncoder) writeGroups(w *lbitWriter, xsize, mw, mh int, bits uint, groups int, cacheBits uint, quality int) {
	w.write(1, 1)
	w.write(uint32(bits-2), 3)

	e.encodeImage(w, e.metaImage(mw*mh), mw, quality, false, false, true)

	e.storeGroupCodes(w, groups, cacheBits)
	e.storeMetaImage(w, e.topRefs, xsize, mw, bits)
}

func putTransform(w *lbitWriter, kind int) {
	w.write(1, 1)
	w.write(uint32(kind), 2)
}

func transformBits(method int) int {
	switch {
	case method < 4:
		return maxTransformBit
	case method > 4:
		return 4
	}

	return 5
}

func (e *losslessEncoder) encode(argb []uint32, width, height int, o EncodeOptions) []byte {
	var w lbitWriter

	w.init(e.out)

	w.write(vp8lSignature, 8)
	w.write(uint32(width-1), 14)
	w.write(uint32(height-1), 14)
	w.write(b2u(hasAlpha(argb)), 1)
	w.write(vp8lVersion, 3)

	e.encodeStream(&w, argb, width, height, o)

	e.out = w.flush()

	return e.out
}

func (e *losslessEncoder) encodePalette(w *lbitWriter, argb []uint32, width, height int, o EncodeOptions) {
	lowEffort := o.Method == 0
	palette := e.palette
	e.palettized = true

	bits := paletteBits(len(palette))

	putTransform(w, colorIndexingTransform)
	w.write(uint32(len(palette)-1), 8)

	e.deltas = grow(e.deltas, len(palette))
	e.encodeImage(w, paletteDeltas(palette, e.deltas), len(palette), o.Quality, lowEffort, false, false)

	xsize := subSampleSize(width, bits)
	e.packed = grow(e.packed, xsize*height)

	e.pmap.mapToPalette(argb, e.packed, width, height, bits)

	w.write(0, 1)
	e.encodeImage(w, e.packed, xsize, o.Quality, lowEffort, true, true)
}

func (e *losslessEncoder) encodeStream(w *lbitWriter, argb []uint32, width, height int, o EncodeOptions) {
	lowEffort := o.Method == 0

	e.method = o.Method
	e.palettized = false
	e.optimal = !lowEffort

	palette, usePalette := e.pmap.build(argb, e.palette)
	e.palette = palette
	predict, flat := true, false
	if o.Method >= 4 && (!usePalette || len(palette) > 16) {
		predict, flat = e.pmap.analyzePrediction(argb, width, usePalette)
		usePalette = usePalette && !predict
	}

	if usePalette {
		e.encodePalette(w, argb, width, height, o)
		return
	}

	putTransform(w, subtractGreenTransform)

	subtractGreenForward(argb)

	greenOnly := o.Method >= 4 && redBlueAlwaysZero(argb) && !hasAlpha(argb)
	bits := transformBits(o.Method)
	if predict {
		// Use finer tiles for mixed flat and detailed regions.
		if flat {
			bits = min(bits, 4)
		}
		e.encodePredictor(w, argb, width, height, bits, o, greenOnly)
	}

	if o.Method >= 6 && !greenOnly {
		e.crossColorPass(w, argb, width, height, bits, o)
		return
	}
	if o.Method >= 4 && !greenOnly {
		e.sampledCrossColor(w, argb, width, height, o.Quality)
	}
	w.write(0, 1)
	e.encodeImage(w, argb, width, o.Quality, lowEffort, true, greenOnly)
}

func (e *losslessEncoder) sampledCrossColor(w *lbitWriter, argb []uint32, width, height, quality int) {
	code := sampledColorCode(argb)
	if code == argbBlack {
		return
	}
	const bits = maxTransformBit
	tw, th := subSampleSize(width, bits), subSampleSize(height, bits)
	e.cross = grow(e.cross, tw*th)
	for i := range e.cross {
		e.cross[i] = code
	}
	for i, v := range argb {
		argb[i] = transformColorForward(code, v)
	}
	putTransform(w, crossColorTransform)
	w.write(bits-2, 3)
	e.encodeImage(w, e.cross, tw, quality, false, false, false)
}

func (e *losslessEncoder) encodePredictor(w *lbitWriter, argb []uint32, width, height, bits int, o EncodeOptions, greenOnly bool) {
	lowEffort := o.Method == 0
	if greenOnly && o.Method >= 4 {
		// Refine local gradients with 8x8 tiles. Bound mode search
		// overhead on large planes by switching back to 16x16.
		bits = 3
		if width*height > 4096*8*8 {
			bits = 4
		}
	}
	tw, th := subSampleSize(width, bits), subSampleSize(height, bits)

	putTransform(w, predictorTransform)
	w.write(uint32(bits-2), 3)

	e.modes = grow(e.modes, tw*th)
	e.rows = grow(e.rows, 2*(width+1))

	residualImageMode(argb, width, height, bits, lowEffort, o.Exact, greenOnly, e.modes, e.rows)
	e.encodeImage(w, e.modes, tw, o.Quality, lowEffort, false, true)
}

func (e *losslessEncoder) crossColorPass(w *lbitWriter, argb []uint32, width, height, bits int, o EncodeOptions) {
	tw, th := subSampleSize(width, bits), subSampleSize(height, bits)
	mark := w.mark()

	w.write(0, 1)
	e.encodeImage(w, argb, width, o.Quality, false, true, false)

	plain := w.snapshot(mark, e.snap)
	e.snap = plain.buf

	w.restore(mark)

	e.cross = grow(e.cross, tw*th)

	putTransform(w, crossColorTransform)
	w.write(uint32(bits-2), 3)

	crossColorImage(argb, width, height, bits, e.cross)
	e.encodeImage(w, e.cross, tw, o.Quality, false, false, false)

	w.write(0, 1)
	e.encodeImage(w, argb, width, o.Quality, false, true, false)

	if w.count(mark) > plain.count(mark) {
		w.restore(mark)
		w.splice(mark, plain)
	}
}

func hasAlpha(argb []uint32) bool {
	for _, v := range argb {
		if v>>24 != 0xff {
			return true
		}
	}

	return false
}

// greenCacheBits evaluates every cache size in a single pass. The cache
// index is a prefix of the hash. A hit at b bits is also a hit at every
// larger width, so only update the shorter prefixes and count the first hit.
func greenCacheBits(argb []uint32, refs []ref) uint {
	var keys [2 << maxCacheBits]uint32
	var hits [maxCacheBits + 1][256]uint32
	var counts [numLiteralCodes + numLengthCodes + 1<<maxCacheBits]uint32
	const base = numLiteralCodes + numLengthCodes

	i := 0
	for _, r := range refs {
		end := i + int(r.len)
		if r.mode == refCopy {
			code, _, _ := prefixEncode(int(r.len))
			counts[numLiteralCodes+code]++
			// Replaying the previous distance pixels leaves every slot
			// unchanged. Only the trailing partial period matters.
			if int(r.value) <= int(r.len) {
				i = end - int(r.len)%int(r.value)
			}
		} else {
			counts[byte(r.value>>8)]++
		}
		for _, v := range argb[i:end] {
			hash := v * colorCacheMul
			for b := uint(1); b <= maxCacheBits; b++ {
				k := 1<<b + int(hash>>(32-b))
				if keys[k] == v {
					if r.mode == refLiteral {
						hits[b][byte(v>>8)]++
					}
					break
				}
				keys[k] = v
			}
		}
		i = end
	}

	// In green-only streams each level identifies a unique pixel value.
	best, cost := uint(0), entropy(counts[:base])
	mask := argb[0] &^ 0xff00
	var cached [256]uint32
	for b := uint(1); b <= maxCacheBits; b++ {
		clear(counts[base : base+1<<b])
		for g, n := range hits[b][:] {
			counts[g] -= n
			cached[g] += n
			key := (mask | uint32(g)<<8) * colorCacheMul >> (32 - b)
			counts[base+key] += cached[g]
		}
		if c := entropy(counts[:base+1<<b]); c < cost {
			best, cost = b, c
		}
	}
	return best
}
