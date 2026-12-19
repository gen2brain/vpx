package vp8

const (
	numSlots   = numBlockTypes * numBands * numCtx * numProbas
	tokSlotBit = 1 << 11
)

// Keep tokens in reusable 8 KiB pages. Growing one slice for a whole
// frame repeatedly copies the tokens and keeps old backing arrays live
// until the next GC. A row owns its pages regardless of the worker.
const tokenPageSize = 4096

type tokenRow [][]uint16

type tokenBuf struct {
	row   *tokenRow
	buf   []uint16
	count [numSlots][2]uint32
}

func (t *tokenBuf) reset() {
	clear(t.count[:])
}

func (t *tokenBuf) beginRow(row *tokenRow) {
	*row = (*row)[:0]
	t.row = row
	t.buf = nil
}

func (t *tokenBuf) sealPage() {
	if n := len(*t.row); n > 0 {
		(*t.row)[n-1] = t.buf
	}
}

func (t *tokenBuf) nextPage() {
	t.sealPage()
	pages := *t.row
	i := len(pages)
	if i < cap(pages) {
		pages = pages[:i+1]
	} else {
		pages = append(pages, nil)
	}
	if pages[i] == nil {
		pages[i] = make([]uint16, 0, tokenPageSize)
	}
	t.buf = pages[i][:0]
	*t.row = pages
}

func (t *tokenBuf) endRow() {
	t.sealPage()
	t.row, t.buf = nil, nil
}

func (t *tokenBuf) slot(idx, bit int) {
	v := uint16(idx) | uint16(bit)<<11

	t.count[idx][bit]++
	n := len(t.buf)
	t.buf = t.buf[:n+1]
	t.buf[n] = v
}

func (t *tokenBuf) lit(prob uint8, bit int) {
	v := uint16(numSlots+int(prob)) | uint16(bit)<<11

	n := len(t.buf)
	t.buf = t.buf[:n+1]
	t.buf[n] = v
}

var bandFirst = func() [numBands]int {
	var t [numBands]int

	for n := 16; n >= 0; n-- {
		t[coeffBands[n]] = n
	}

	return t
}()

func slotIndex(ty, n, ctx int) int {
	return ((ty*numBands+int(coeffBands[n]))*numCtx + ctx) * numProbas
}

func (e *mbEncoder) recordLargeValue(base int, v int32) {
	t := &e.tokens

	if v < 5 {
		t.slot(base+3, 0)

		if v == 2 {
			t.slot(base+4, 0)

			return
		}

		t.slot(base+4, 1)
		t.slot(base+5, int(v-3))

		return
	}

	t.slot(base+3, 1)

	if v < 11 {
		t.slot(base+6, 0)

		if v < 7 {
			t.slot(base+7, 0)
			t.lit(159, int(v-5))

			return
		}

		t.slot(base+7, 1)
		t.lit(165, int(v-7)>>1)
		t.lit(145, int(v-7)&1)

		return
	}

	t.slot(base+6, 1)

	cat := 0
	for cat < 3 && v >= 3+8<<(cat+1) {
		cat++
	}

	bit1 := cat >> 1

	t.slot(base+8, bit1)
	t.slot(base+9+bit1, cat&1)

	probs := catProbs[cat]
	v -= 3 + 8<<cat

	for i, prob := range probs {
		t.lit(prob, int(v>>(len(probs)-1-i))&1)
	}
}

func (e *mbEncoder) recordCoeffs(ty, ctx, first int, levels []int16, nz int) {
	t := &e.tokens

	// At most eight tree decisions, eleven category bits and a sign
	// per coefficient. Reserve once per block, including a possible EOB.
	if cap(t.buf)-len(t.buf) < 16*20+1 {
		t.nextPage()
	}

	for n := first; n < 16; {
		base := slotIndex(ty, n, ctx)

		if n >= nz {
			t.slot(base, 0)

			return
		}

		t.slot(base, 1)

		for levels[n] == 0 {
			t.slot(base+1, 0)
			n++
			ctx = 0
			base = slotIndex(ty, n, 0)
		}

		t.slot(base+1, 1)

		level := int32(levels[n])
		sign := level >> 31
		v := (level ^ sign) - sign

		if v == 1 {
			t.slot(base+2, 0)
			ctx = 1
		} else {
			t.slot(base+2, 1)
			e.recordLargeValue(base, v)
			ctx = 2
		}

		t.lit(0x80, int(-sign))
		n++
	}
}

func (e *Encoder) updateProbas() {
	for i := range numSlots {
		n0, n1 := e.tokens.count[i][0], e.tokens.count[i][1]

		ty := i / (numBands * numCtx * numProbas)
		rest := i % (numBands * numCtx * numProbas)
		b := rest / (numCtx * numProbas)
		c := rest % (numCtx * numProbas) / numProbas
		p := i % numProbas

		old := e.proba.bands[ty][b][c][p]
		up := coeffUpdateProbs[ty][b][c][p]

		e.probaNew[i] = 0

		if n0+n1 == 0 {
			continue
		}

		fresh := uint8(max(1, min(254, int(uint64(n0)*256/uint64(n0+n1)))))

		keep := int(n0)*probCost(old, 0) + int(n1)*probCost(old, 1) + probCost(up, 0)
		swap := int(n0)*probCost(fresh, 0) + int(n1)*probCost(fresh, 1) + probCost(up, 1) + 8*256

		if swap < keep {
			e.proba.bands[ty][b][c][p] = fresh
			e.probaNew[i] = fresh
		}
	}

	for i := range numSlots {
		ty := i / (numBands * numCtx * numProbas)
		rest := i % (numBands * numCtx * numProbas)
		b := rest / (numCtx * numProbas)
		c := rest % (numCtx * numProbas) / numProbas
		p := i % numProbas

		e.probaFlat[i] = e.proba.bands[ty][b][c][p]
	}

	for p := range 256 {
		e.probaFlat[numSlots+p] = uint8(p)
	}
}

func (e *Encoder) replayTokens() {
	for _, row := range e.rowToks {
		for _, page := range row {
			replayTokensFast(&e.tok, page, &e.probaFlat)
		}
	}
}

func replayTokensGo(w *boolEnc, buf []uint16, probaFlat *[2048]uint8) {
	value := w.value
	rng := w.rng
	nbBits := w.nbBits

	for _, tk := range buf {
		prob := uint32(probaFlat[tk&(tokSlotBit-1)])
		bit := uint32(tk >> 11)

		split := rng * prob >> 8
		mask := -bit
		value += uint64((split + 1) & mask)
		r := split ^ (mask & (split ^ (rng - split - 1)))

		shift := int(encShift[r])
		nbBits += shift
		value <<= uint(shift)
		rng = uint32(encNorm[r])

		if nbBits > 32 {
			w.value = value
			w.nbBits = nbBits
			w.flush()
			value = w.value
			nbBits = w.nbBits
		}
	}

	w.value = value
	w.rng = rng
	w.nbBits = nbBits
}
