package vp9

import (
	"encoding/binary"
	"sync"

	"github.com/gen2brain/vpx/internal/boolcoder"
)

type tilePlane struct {
	ssX, ssY int
	n4w, n4h int
	n4wl     int
	aboveOff int
	leftOff  int
}

type tile struct {
	d          *Decoder
	r          boolcoder.Decoder
	counts     *frameCounts
	own        frameCounts
	miRowStart int
	miRowEnd   int
	miColStart int
	miColEnd   int
	err        error

	leftNonzero   [3][16]uint8
	leftPartition [8]uint8
	planes        [3]tilePlane

	mi            *modeInfo
	above, left   *modeInfo
	miRow, miCol  int
	toLeft        int
	toRight       int
	toTop         int
	toBottom      int
	bwl, bhl      int
	maxBlocksWide int
	maxBlocksHigh int

	coef       [32 * 32]int32
	txOut      [32 * 32]int64
	itx        txScratch
	tokenCache [1024]uint8
	edge8      intraEdge[uint8]
	edge16     intraEdge[uint16]
	mc8        *mcScratch[uint8]
	mc16       *mcScratch[uint16]
}

func tileOffset(i, mis, log2 int) int {
	sbs := (mis + 7) >> 3

	return min(((i*sbs)>>log2)<<3, mis)
}

func (d *Decoder) decodeTiles(data []byte) error {
	h := &d.hdr
	cols := 1 << h.tileColsLog2
	rows := 1 << h.tileRowsLog2
	for i := range d.aboveNonzero {
		clear(d.aboveNonzero[i])
	}
	clear(d.abovePartition)

	if cap(d.tiles) < cols {
		d.tiles = make([]tile, cols)
	}
	d.tiles = d.tiles[:cols]

	bufs := make([][]byte, rows*cols)
	for r := range rows {
		for c := range cols {
			last := r == rows-1 && c == cols-1
			var size int
			if last {
				size = len(data)
			} else {
				if len(data) < 4 {
					return ErrInvalid
				}
				n := binary.BigEndian.Uint32(data)
				data = data[4:]
				if uint64(n) > uint64(len(data)) {
					return ErrInvalid
				}
				size = int(n)
			}
			bufs[r*cols+c] = data[:size]
			data = data[size:]
		}
	}

	workers := d.threads()
	for r := range rows {
		rowStart := tileOffset(r, d.miRows, h.tileRowsLog2)
		rowEnd := tileOffset(r+1, d.miRows, h.tileRowsLog2)
		for c := range cols {
			t := &d.tiles[c]
			t.d = d
			t.err = nil
			t.counts = nil
			if !h.parallelMode {
				if r == 0 {
					t.own = frameCounts{}
				}
				t.counts = &t.own
			}
			t.miRowStart, t.miRowEnd = rowStart, rowEnd
			t.miColStart = tileOffset(c, d.miCols, h.tileColsLog2)
			t.miColEnd = tileOffset(c+1, d.miCols, h.tileColsLog2)
			if t.mc8 == nil && d.cc.bitDepth == 8 {
				t.mc8 = new(mcScratch[uint8])
			}
			if t.mc16 == nil && d.cc.bitDepth > 8 {
				t.mc16 = new(mcScratch[uint16])
			}
			b := bufs[r*cols+c]
			if len(b) == 0 {
				return ErrInvalid
			}
			t.r.Init(b)
			if t.r.Bit(128) != 0 {
				return ErrInvalid
			}
		}
		if workers <= 1 || cols == 1 {
			for c := range cols {
				if err := d.tiles[c].decode(); err != nil {
					return err
				}
			}

			continue
		}
		var wg sync.WaitGroup
		sem := make(chan struct{}, workers)
		for c := range cols {
			t := &d.tiles[c]
			wg.Add(1)
			sem <- struct{}{}
			go func() {
				defer wg.Done()
				t.err = t.decode()
				<-sem
			}()
		}
		wg.Wait()
		for c := range cols {
			if err := d.tiles[c].err; err != nil {
				return err
			}
		}
	}
	if !h.parallelMode {
		for c := range cols {
			d.counts.add(&d.tiles[c].own)
		}
	}

	if d.lf.level != 0 {
		d.loopFilterInit()
		if d.cc.bitDepth == 8 {
			loopFilterFrame(d, d.cur.p8, 8, workers)
		} else {
			loopFilterFrame(d, d.cur.p16, d.cc.bitDepth, workers)
		}
	}

	return nil
}

func (t *tile) decode() error {
	t.err = nil
	for row := t.miRowStart; row < t.miRowEnd; row += 8 {
		t.leftNonzero = [3][16]uint8{}
		t.leftPartition = [8]uint8{}
		for col := t.miColStart; col < t.miColEnd; col += 8 {
			t.decodePartition(row, col, block64x64, 4)
			if t.err != nil {
				return t.err
			}
		}
	}

	return nil
}

func (t *tile) readPartition(row, col int, hasRows, hasCols bool, bsl int) int {
	d := t.d
	above := (int(d.abovePartition[col]) >> bsl) & 1
	left := (int(t.leftPartition[row&7]) >> bsl) & 1
	ctx := left*2 + above + bsl*4
	var probs []uint8
	if d.hdr.intra() {
		probs = kfPartitionProbs[ctx][:]
	} else {
		probs = d.fc.partition[ctx][:]
	}
	var p int
	switch {
	case hasRows && hasCols:
		p = t.r.Tree(partitionTree, probs)
	case hasCols:
		p = partitionHorz
		if t.r.Bit(probs[1]) != 0 {
			p = partitionSplit
		}
	case hasRows:
		p = partitionVert
		if t.r.Bit(probs[2]) != 0 {
			p = partitionSplit
		}
	default:
		p = partitionSplit
	}
	if t.counts != nil {
		t.counts.partition[ctx][p]++
	}

	return p
}

func (t *tile) decodePartition(row, col, bsize, n4l2 int) {
	d := t.d
	if row >= d.miRows || col >= d.miCols || t.err != nil {
		return
	}
	n8l2 := n4l2 - 1
	n8 := 1 << n8l2
	hbs := n8 >> 1
	hasRows := row+hbs < d.miRows
	hasCols := col+hbs < d.miCols
	p := t.readPartition(row, col, hasRows, hasCols, n8l2)
	sub := int(subsizeLookup[p][bsize])
	if hbs == 0 {
		t.bwl = 1
		if p&partitionVert != 0 {
			t.bwl = 0
		}
		t.bhl = 1
		if p&partitionHorz != 0 {
			t.bhl = 0
		}
		t.decodeBlock(row, col, sub, 1, 1)
	} else {
		switch p {
		case partitionNone:
			t.decodeBlock(row, col, sub, n4l2, n4l2)
		case partitionHorz:
			t.decodeBlock(row, col, sub, n4l2, n8l2)
			if hasRows {
				t.decodeBlock(row+hbs, col, sub, n4l2, n8l2)
			}
		case partitionVert:
			t.decodeBlock(row, col, sub, n8l2, n4l2)
			if hasCols {
				t.decodeBlock(row, col+hbs, sub, n8l2, n4l2)
			}
		default:
			t.decodePartition(row, col, sub, n8l2)
			t.decodePartition(row, col+hbs, sub, n8l2)
			t.decodePartition(row+hbs, col, sub, n8l2)
			t.decodePartition(row+hbs, col+hbs, sub, n8l2)
		}
	}
	if bsize >= block8x8 && (bsize == block8x8 || p != partitionSplit) {
		for i := range n8 {
			if col+i < len(d.abovePartition) {
				d.abovePartition[col+i] = partitionContextAbove[sub]
			}
			t.leftPartition[(row+i)&7] = partitionContextLeft[sub]
		}
	}
}

func (t *tile) decodeBlock(row, col, bsize, bwl, bhl int) {
	d := t.d
	if t.err != nil {
		return
	}
	bw := 1 << (bwl - 1)
	bh := 1 << (bhl - 1)
	xmis := min(bw, d.miCols-col)
	ymis := min(bh, d.miRows-row)
	cols := d.miCols
	off := row*cols + col
	mi := &d.mis[off]
	mi.sbType = uint8(bsize)
	for y := range ymis {
		g := d.grid[off+y*cols : off+y*cols+xmis]
		for x := range g {
			g[x] = mi
		}
	}
	t.mi = mi
	t.miRow, t.miCol = row, col
	for i := range t.planes {
		p := &t.planes[i]
		ssX, ssY := 0, 0
		if i > 0 {
			ssX, ssY = d.cc.ssX, d.cc.ssY
		}
		p.ssX, p.ssY = ssX, ssY
		p.n4w = (bw << 1) >> ssX
		p.n4h = (bh << 1) >> ssY
		p.n4wl = bwl - ssX
		p.aboveOff = (col * 2) >> ssX
		p.leftOff = ((row * 2) & 15) >> ssY
	}
	t.toTop = -(row * 8 * 8)
	t.toBottom = (d.miRows - bh - row) * 8 * 8
	t.toLeft = -(col * 8 * 8)
	t.toRight = (d.miCols - bw - col) * 8 * 8
	t.above = nil
	if row > 0 {
		t.above = d.grid[off-cols]
	}
	t.left = nil
	if col > t.miColStart {
		t.left = d.grid[off-1]
	}

	if bsize >= block8x8 && (d.cc.ssX != 0 || d.cc.ssY != 0) {
		if ssSizeLookup[bsize][d.cc.ssX][d.cc.ssY] == blockInvalid {
			t.err = ErrInvalid

			return
		}
	}

	t.readModeInfo(xmis, ymis)
	if t.err != nil {
		return
	}

	if mi.skip {
		for i := range t.planes {
			p := &t.planes[i]
			clear(d.aboveNonzero[i][p.aboveOff : p.aboveOff+p.n4w])
			clear(t.leftNonzero[i][p.leftOff : p.leftOff+p.n4h])
		}
	}

	if d.cc.bitDepth == 8 {
		reconBlock(t, d.cur.p8, t.mc8, &t.edge8)
	} else {
		reconBlock(t, d.cur.p16, t.mc16, &t.edge16)
	}
	if t.r.Overrun() {
		t.err = ErrInvalid
	}
}

func (t *tile) planeLimits(p *tilePlane) (int, int) {
	w := p.n4w
	if t.toRight < 0 {
		w += t.toRight >> (5 + p.ssX)
	}
	h := p.n4h
	if t.toBottom < 0 {
		h += t.toBottom >> (5 + p.ssY)
	}
	t.maxBlocksWide, t.maxBlocksHigh = 0, 0
	if t.toRight < 0 {
		t.maxBlocksWide = w
	}
	if t.toBottom < 0 {
		t.maxBlocksHigh = h
	}

	return w, h
}

func reconBlock[T pixel](t *tile, planes [3][]T, mc *mcScratch[T], e *intraEdge[T]) {
	d := t.d
	mi := t.mi
	fb := d.cur
	bd := d.cc.bitDepth
	lossless := d.hdr.lossless
	if !mi.isInter() {
		for plane := range 3 {
			p := &t.planes[plane]
			tx := int(mi.txSize)
			if plane > 0 {
				tx = uvTxSize(mi, p.ssX, p.ssY)
			}
			step := 1 << tx
			maxW, maxH := t.planeLimits(p)
			stride := fb.stride[plane]
			frameW := ((d.width + 7) &^ 7) >> p.ssX
			frameH := ((d.height + 7) &^ 7) >> p.ssY
			bx := (t.miCol * 8) >> p.ssX
			by := (t.miRow * 8) >> p.ssY
			bw := 1 << p.n4wl
			for row := 0; row < maxH; row += step {
				for col := 0; col < maxW; col += step {
					mode := mi.uvMode
					if plane == 0 {
						mode = mi.mode
						if mi.sbType < block8x8 {
							mode = mi.bmode[(row<<1)+col]
						}
					}
					x0 := bx + col*4
					y0 := by + row*4
					off := y0*stride + x0
					haveTop := row > 0 || t.above != nil
					haveLeft := col > 0 || t.left != nil
					haveRight := col+step < bw
					predictIntra(e, planes[plane], off, stride, mode, tx, haveTop, haveLeft, haveRight,
						x0, y0, frameW, frameH, t.toRight < 0, t.toBottom < 0, bd)
					if mi.skip {
						continue
					}
					txType := uint8(dctDct)
					if plane == 0 && !lossless {
						txType = intraModeToTxType[mode]
					}
					sc := scanOrders[tx][dctDct]
					if plane == 0 && !lossless {
						sc = scanOrders[tx][txType]
					}
					eob := t.decodeBlockTokens(plane, row, col, tx, sc)
					if eob > 0 {
						inverseTransform(t.coef[:], &t.txOut, &t.itx, planes[plane], off, stride, tx, txType, eob, lossless, bd)
						t.clearCoef(sc, eob)
					}
				}
			}
		}

		return
	}

	predictInterBlock(t, planes, mc)
	if mi.skip {
		return
	}
	eobTotal := 0
	for plane := range 3 {
		p := &t.planes[plane]
		tx := int(mi.txSize)
		if plane > 0 {
			tx = uvTxSize(mi, p.ssX, p.ssY)
		}
		step := 1 << tx
		maxW, maxH := t.planeLimits(p)
		stride := fb.stride[plane]
		bx := (t.miCol * 8) >> p.ssX
		by := (t.miRow * 8) >> p.ssY
		sc := scanOrders[tx][dctDct]
		for row := 0; row < maxH; row += step {
			for col := 0; col < maxW; col += step {
				eob := t.decodeBlockTokens(plane, row, col, tx, sc)
				if eob > 0 {
					off := (by+row*4)*stride + bx + col*4
					inverseTransform(t.coef[:], &t.txOut, &t.itx, planes[plane], off, stride, tx, dctDct, eob, lossless, bd)
					t.clearCoef(sc, eob)
				}
				eobTotal += eob
			}
		}
	}
	if mi.sbType >= block8x8 && eobTotal == 0 {
		mi.skip = true
	}
}

func (t *tile) clearCoef(sc *scanOrder, eob int) {
	for _, p := range sc.scan[:eob] {
		t.coef[p] = 0
	}
}

func predictInterBlock[T pixel](t *tile, planes [3][]T, mc *mcScratch[T]) {
	d := t.d
	mi := t.mi
	fb := d.cur
	maxV := (1 << d.cc.bitDepth) - 1
	kernel := filterKernels[mi.interp]
	n := 1
	if mi.compound() {
		n = 2
	}
	for r := range n {
		rb := &d.active[mi.ref[r]-refLast]
		if !rb.valid() {
			t.err = ErrInvalid

			return
		}
		ref := rb.fb
		for plane := range 3 {
			p := &t.planes[plane]
			refPlane := framePlanes[T](ref)[plane]
			fw, fh := ref.w, ref.h
			if plane > 0 {
				fw = (fw + ref.ssX) >> ref.ssX
				fh = (fh + ref.ssY) >> ref.ssY
			}
			a := interArgs{
				plane: plane, bw: 4 * p.n4w, bh: 4 * p.n4h,
				miX: t.miCol * 8, miY: t.miRow * 8,
				ssX: p.ssX, ssY: p.ssY,
				toLeft: t.toLeft, toTop: t.toTop, toRight: t.toRight, toBot: t.toBottom,
				ref: rb, avg: r == 1,
			}
			stride := fb.stride[plane]
			bx := (t.miCol * 8) >> p.ssX
			by := (t.miRow * 8) >> p.ssY
			if mi.sbType < block8x8 {
				i := 0
				for y := 0; y < p.n4h; y++ {
					for x := 0; x < p.n4w; x++ {
						a.m = averageSplitMVs(mi, p.ssX, p.ssY, r, i)
						i++
						a.x, a.y, a.w, a.h = 4*x, 4*y, 4, 4
						buildInterPredictor(mc, &a, refPlane, ref.stride[plane], fw, fh,
							planes[plane], (by+4*y)*stride+bx+4*x, stride, kernel, maxV)
					}
				}

				continue
			}
			a.m = mi.mv[r]
			a.x, a.y, a.w, a.h = 0, 0, 4*p.n4w, 4*p.n4h
			buildInterPredictor(mc, &a, refPlane, ref.stride[plane], fw, fh,
				planes[plane], by*stride+bx, stride, kernel, maxV)
		}
	}
}

func framePlanes[T pixel](fb *frameBuf) [3][]T {
	var z T
	if _, ok := any(z).(uint8); ok {
		return any(fb.p8).([3][]T)
	}

	return any(fb.p16).([3][]T)
}
