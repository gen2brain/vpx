package webp

import "math"

// Compare the entropy of alpha levels and their residuals. Flat interiors
// compress as copies in either representation, so only count transitions.
func (e *losslessEncoder) alphaPrediction(px []uint32, width int) (predict bool, filter int, sparse bool) {
	var plain, horizontal, vertical, grad [256]uint32
	transitions := 0
	for i := width + 1; i < len(px); i++ {
		v, l, t := px[i], px[i-1], px[i-width]
		if v == l && v == t || i%width == 0 {
			continue
		}
		transitions++
		plain[byte(v>>8)]++
		horizontal[byte((v-l)>>8)]++
		vertical[byte((v-t)>>8)]++
		g := gradient(int(byte(l>>8)), int(byte(t>>8)), int(byte(px[i-width-1]>>8)))
		grad[byte(v>>8)-byte(g)]++
	}
	h, v := entropy(horizontal[:]), entropy(vertical[:])
	// Avoid a filter search for strongly directional ramps with a
	// constant first difference. Otherwise probe dense, smooth gradients.
	directional := min(h, v) == 0 && max(h, v) >= 2*float64(transitions)
	switch {
	case min(h, v) >= entropy(plain[:]):
		return false, filterNone, transitions < len(px)/8
	case transitions > len(px)/3 && !directional && entropy(grad[:]) < 3*float64(transitions):
		return true, e.gradientFilter(px, width), false
	case h < 0.95*v:
		return true, filterHorizontal, false
	case v < 0.95*h:
		return true, filterVertical, false
	default:
		return true, filterNone, false
	}
}

// Smooth gradients have low-entropy residuals in several directions.
// Compare short LZ77 parses on a central strip to account for repeated
// runs and scanlines, without compressing the entire plane three times.
func (e *losslessEncoder) gradientFilter(px []uint32, width int) int {
	height := len(px) / width
	rows := min(height, max(4, 8192/width))
	start := (height - rows) / 2 * width
	sample := px[start : start+rows*width]
	e.packed = grow(e.packed, len(px))
	buf := e.packed[:len(sample)]
	best, bestCost := filterHorizontal, math.MaxInt
	for f := filterHorizontal; f <= filterGradient; f++ {
		filterAlpha(buf, sample, width, f)
		e.chain.fill(buf, width, 50, false)
		e.refs = backwardRefsLz77(buf, &e.chain, e.refs)
		if cost := e.refsCost(e.refs, width); cost < bestCost {
			best, bestCost = f, cost
		}
	}
	return best
}

// The first row always predicts from the left, the first column from above.
func filterAlpha(dst, src []uint32, width, filter int) {
	dst[0] = src[0]
	for i := 1; i < width; i++ {
		dst[i] = argbBlack | (src[i]-src[i-1])&0xff00
	}
	for y := width; y < len(src); y += width {
		dst[y] = argbBlack | (src[y]-src[y-width])&0xff00
		if filter == filterGradient {
			for i := y + 1; i < y+width; i++ {
				g := gradient(int(byte(src[i-1]>>8)), int(byte(src[i-width]>>8)), int(byte(src[i-width-1]>>8)))
				dst[i] = argbBlack | uint32(byte(src[i]>>8)-byte(g))<<8
			}
			continue
		}
		step := 1
		if filter == filterVertical {
			step = width
		}
		for i := y + 1; i < y+width; i++ {
			dst[i] = argbBlack | (src[i]-src[i-step])&0xff00
		}
	}
}

func (e *losslessEncoder) writeAlpha(w *lbitWriter, argb []uint32, width, height int, o EncodeOptions, predict bool, filter int) {
	w.write(uint32(alphaLossless|filter<<2), 8)
	if predict {
		e.packed = grow(e.packed, len(argb))
		if filter == filterNone {
			copy(e.packed, argb)
			// Local predictors decorrelate the tiles. Limit the search
			// for repeated residuals to nearby rows at default effort.
			if o.Method == 4 {
				o.Quality = 16
			}
			e.encodePredictor(w, e.packed, width, height, transformBits(o.Method), o, true)
		} else {
			filterAlpha(e.packed, argb, width, filter)
			// Directional residuals can repeat across distant rows.
			o.Quality = max(o.Quality, 75)
		}
		argb = e.packed
	}
	w.write(0, 1)
	e.encodeImage(w, argb, width, o.Quality, o.Method == 0, true, true)
}

func (e *losslessEncoder) encodeAlpha(argb []uint32, width, height int, o EncodeOptions) []byte {
	// Alpha is lossless. Its match search depends on effort, independently
	// of the requested quality of the VP8 color stream.
	o.Quality = 8 * o.Method
	if o.Method == 6 {
		o.Quality = 100
	}
	var used [256]bool
	levels := 0
	for _, p := range argb {
		if a := byte(p >> 8); !used[a] {
			used[a] = true
			levels++
		}
	}

	var w lbitWriter
	w.init(e.out)
	if levels <= 16 {
		// Only these palettes pack more than one sample into each byte.
		w.write(alphaLossless, 8)
		e.encodeStream(&w, argb, width, height, o)
	} else {
		predict, filter, sparse := false, filterNone, false
		if o.Method >= 4 {
			predict, filter, sparse = e.alphaPrediction(argb, width)
		}
		e.method = o.Method
		e.palettized = false
		// Sparse cutouts are mostly long runs. Keep the color cache but
		// skip the per-pixel cost search and local Huffman trees.
		e.optimal = o.Method != 0 && !(o.Method == 4 && sparse)
		if o.Method >= 5 || o.Method == 4 && levels <= 32 {
			// At high effort, or for a small alphabet, compare actual sizes.
			var alt lbitWriter
			alt.init(e.snap)
			e.writeAlpha(&w, argb, width, height, o, false, filterNone)
			e.writeAlpha(&alt, argb, width, height, o, true, filter)
			if alt.count(writerMark{}) < w.count(writerMark{}) {
				w, alt = alt, w
			}
			e.snap = alt.buf
		} else {
			e.writeAlpha(&w, argb, width, height, o, predict, filter)
		}
	}
	e.out = w.flush()
	if len(e.out) >= len(argb)+alphaHeaderLen {
		e.out = e.out[:len(argb)+alphaHeaderLen]
		e.out[0] = alphaNoCompression
		for i, p := range argb {
			e.out[i+1] = byte(p >> 8)
		}
	}
	return e.out
}
