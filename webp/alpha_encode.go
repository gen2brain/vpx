package webp

// Compare the entropy of alpha levels and their residuals. Flat interiors
// compress as copies in either representation, so only count transitions.
func alphaPrediction(px []uint32, width int) (predict bool, filter int, sparse bool) {
	var plain, horizontal, vertical [256]uint32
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
	}
	h, v := entropy(horizontal[:]), entropy(vertical[:])
	switch {
	case min(h, v) >= entropy(plain[:]):
		return false, filterNone, transitions < len(px)/8
	case h < 0.95*v:
		return true, filterHorizontal, false
	case v < 0.95*h:
		return true, filterVertical, false
	default:
		return true, filterNone, false
	}
}

// The first row always predicts from the left, the first column from above.
func filterAlpha(dst, src []uint32, width, filter int) {
	dst[0] = src[0]
	for i := 1; i < width; i++ {
		dst[i] = argbBlack | (src[i]-src[i-1])&0xff00
	}
	for y := width; y < len(src); y += width {
		dst[y] = argbBlack | (src[y]-src[y-width])&0xff00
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
			e.encodePredictor(w, e.packed, width, height, o, true)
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
			predict, filter, sparse = alphaPrediction(argb, width)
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
