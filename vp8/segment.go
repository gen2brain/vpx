package vp8

// Measure contrast within each 8x8 quadrant. Saturate before averaging
// so one sharp edge cannot hide a smooth region in the same macroblock.
// Partial quadrants contribute in proportion to their visible area.
func blockActivity(p *Picture, x0, y0 int) int {
	const halfContrast = 14 // Standard deviation giving half the maximum score.
	w, h := min(16, p.Width-x0), min(16, p.Height-y0)
	total := 0
	yPlane := p.Y
	stride := p.YStride

	if w == 16 && h == 16 {
		for y := 0; y < 16; y += 8 {
			for x := 0; x < 16; x += 8 {
				sum, squares := 0, 0
				off := (y0+y)*stride + x0 + x
				for range 8 {
					row := yPlane[off : off+8 : off+8]
					v0, v1, v2, v3 := int(row[0]), int(row[1]), int(row[2]), int(row[3])
					v4, v5, v6, v7 := int(row[4]), int(row[5]), int(row[6]), int(row[7])
					sum += v0 + v1 + v2 + v3 + v4 + v5 + v6 + v7
					squares += v0*v0 + v1*v1 + v2*v2 + v3*v3 + v4*v4 + v5*v5 + v6*v6 + v7*v7
					off += stride
				}
				variance := (squares*64 - sum*sum) >> 12
				total += 64 * variance * 255 / (variance + halfContrast*halfContrast)
			}
		}
		return total >> 8
	}

	for y := 0; y < h; y += 8 {
		for x := 0; x < w; x += 8 {
			dx, dy := min(8, w-x), min(8, h-y)
			sum, squares := 0, 0

			for j := range dy {
				start := (y0+y+j)*stride + x0 + x
				for _, v := range yPlane[start : start+dx] {
					iv := int(v)
					sum += iv
					squares += iv * iv
				}
			}

			n := dx * dy
			variance := (squares*n - sum*sum) / (n * n)
			total += n * variance * 255 / (variance + halfContrast*halfContrast)
		}
	}

	return total / (w * h)
}

// Fit four clusters to the frame histogram with one-dimensional k-means.
// Sorted centers let us assign all bins in a single sweep per iteration.
func clusterActivity(hist *[256]int, low, high int) ([numSegments]int, [256]uint8) {
	var centers [numSegments]int
	var lookup [256]uint8

	for i := range centers {
		centers[i] = low + (2*i+1)*(high-low)/(2*numSegments)
	}

	for range 8 {
		var count, sum [numSegments]int
		id := 0

		for a := low; a <= high; a++ {
			if hist[a] == 0 {
				continue
			}

			for id+1 < numSegments && 2*a > centers[id]+centers[id+1] {
				id++
			}

			lookup[a] = uint8(id)
			count[id] += hist[a]
			sum[id] += a * hist[a]
		}

		prev := centers
		for i, n := range count {
			if n != 0 {
				centers[i] = (sum[i] + n/2) / n
			}
		}
		if centers == prev {
			break
		}
	}

	return centers, lookup
}

func (e *Encoder) useBaseQuant() {
	e.rec.seg = segmentHeader{}
	e.segmentQuant = &e.quants[0]
	e.segmentQuant.init(e.baseQ, e.uvDCBoost, e.uvACBoost)
}

func (e *Encoder) setupSegments() {
	e.rec.seg = segmentHeader{}
	ids := e.rec.segmap

	// Avoid map overhead on tiny frames and preserve the quality endpoints.
	step := min(5, (e.baseQ+3)/6, (127-e.baseQ)/2)
	if !e.keyFrame || len(ids) < 32 || step < 2 {
		return
	}

	// Reuse the frame's map as scratch until the segment IDs are known.
	var hist [256]int
	low, high, sum := 255, 0, 0
	for i := range ids {
		a := blockActivity(e.src, 16*(i%e.mbW), 16*(i/e.mbW))
		ids[i] = uint8(a)
		hist[a]++
		sum += a
		low, high = min(low, a), max(high, a)
	}
	if high-low < 8 {
		return
	}

	centers, lookup := clusterActivity(&hist, low, high)

	// When flat blocks dominate, the textured regions account for
	// most of the residual bits. Widen the spread in proportion to the
	// flat area, limiting the adjustment at fine quantizers.
	step += min(step/2, hist[0]*step/len(ids))
	quant := segmentQuantizers(e.baseQ, step, (sum+len(ids)/2)/len(ids), centers)
	var remap [numSegments]uint8
	for i, q := range quant {
		remap[i] = uint8(i)
		if i > 0 && q == quant[i-1] {
			remap[i] = remap[i-1]
		}
	}

	var counts [numSegments]int
	for i, a := range ids {
		id := remap[lookup[a]]
		ids[i] = id
		counts[id]++
	}

	// A nearly uniform frame has little to gain from signalling a map.
	if len(ids)-max(counts[0], counts[1], counts[2], counts[3]) < max(2, len(ids)/32) {
		return
	}

	e.rec.seg = segmentHeader{enabled: true, updateMap: true, absoluteDelta: true}
	for i, q := range quant {
		e.quants[i].init(q, e.uvDCBoost, e.uvACBoost)
		e.rec.seg.quantizer[i] = int8(q)
		e.rec.seg.filterStrength[i] = int8(filterForQuant(q))
	}

	e.proba.segments = [3]uint8{
		segmentProb(counts[0]+counts[1], counts[2]+counts[3]),
		segmentProb(counts[0], counts[1]),
		segmentProb(counts[2], counts[3]),
	}
}

func segmentQuantizers(baseQ, step, mean int, centers [numSegments]int) [numSegments]int {
	// Center the spread just below the frame mean so smooth frames
	// do not overpay for small variations and textured frames retain
	// detail. Protect more mid-contrast blocks at coarse quantizers.
	mid := max(0, mean-8) + max(0, (baseQ-40)/2)
	span := max(160, centers[numSegments-1]-centers[0])
	var quant [numSegments]int

	for i, c := range centers {
		// Bound the spread for low-contrast images and round symmetrically.
		d := max(-span, min(span, 2*(c-mid))) * 7 * step
		if d < 0 {
			d -= 2 * span
		} else {
			d += 2 * span
		}
		quant[i] = clampQ(baseQ+d/(4*span), 127)
	}

	return quant
}

func segmentProb(left, right int) uint8 {
	n := left + right
	if n == 0 {
		return 255
	}
	return uint8((255*left + n/2) / n)
}

func (e *Encoder) putSegments() {
	w, s := &e.hdr, &e.rec.seg
	w.putFlag(s.enabled)
	if !s.enabled {
		return
	}
	w.putFlag(s.updateMap)
	w.putFlag(true) // Update segment features.
	w.putFlag(s.absoluteDelta)
	for _, q := range s.quantizer {
		w.putFlag(true)
		w.putBits(uint32(q), 7)
		w.putFlag(false) // Nonnegative.
	}
	for _, level := range s.filterStrength {
		w.putFlag(level != 0)
		if level != 0 {
			w.putBits(uint32(level), 6)
			w.putFlag(false)
		}
	}
	for _, p := range e.proba.segments {
		w.putFlag(p != 255)
		if p != 255 {
			w.putBits(uint32(p), 8)
		}
	}
}
