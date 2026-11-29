package vp9

import (
	"sync"
	"sync/atomic"
)

type lfThresholds struct {
	limit  [64]uint8
	blimit [64]uint8
	sharp  int
	valid  bool
}

func (d *Decoder) loopFilterInit() {
	lf := &d.lf
	if !d.lfInfo.valid || d.lfInfo.sharp != lf.sharpness {
		s := lf.sharpness
		for lvl := range 64 {
			l := lvl >> (b2i(s > 0) + b2i(s > 4))
			if s > 0 && l > 9-s {
				l = 9 - s
			}
			l = max(l, 1)
			d.lfInfo.limit[lvl] = uint8(l)
			d.lfInfo.blimit[lvl] = uint8(2*(lvl+2) + l)
		}
		d.lfInfo.sharp = s
		d.lfInfo.valid = true
	}
	scale := 1 << (lf.level >> 5)
	for seg := range maxSegments {
		lvl := lf.level
		if d.seg.active(seg, segLvlAltLF) {
			v := int(d.seg.featureData[seg][segLvlAltLF])
			if !d.seg.absDelta {
				v += lf.level
			}
			lvl = min(max(v, 0), 63)
		}
		if !lf.deltaEnabled {
			for r := range 4 {
				d.lfLevels[seg][r] = [2]uint8{uint8(lvl), uint8(lvl)}
			}

			continue
		}
		d.lfLevels[seg][refIntra][0] = uint8(min(max(lvl+int(lf.refDeltas[refIntra])*scale, 0), 63))
		for r := refLast; r <= refAlt; r++ {
			for m := range 2 {
				d.lfLevels[seg][r][m] = uint8(min(max(lvl+int(lf.refDeltas[r])*scale+int(lf.modeDeltas[m])*scale, 0), 63))
			}
		}
	}
}

var modeLFLut = [14]uint8{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 1, 0, 1}

func uvTxSize(mi *modeInfo, ssX, ssY int) int {
	if mi.sbType < block8x8 {
		return tx4x4
	}

	return int(uvTxSizeLookup[mi.sbType][mi.txSize][ssX][ssY])
}

func loopFilterFrame[T pixel](d *Decoder, planes [3][]T, bd, workers int) {
	rows := (d.miRows + 7) >> 3
	cols := (d.miCols + 7) >> 3
	sb := func(r, c int) {
		fb := d.cur
		for plane := range 3 {
			ssX, ssY := 0, 0
			if plane > 0 {
				ssX, ssY = fb.ssX, fb.ssY
			}
			loopFilterSB(d, planes[plane], fb.stride[plane], plane, r*8, c*8, ssX, ssY, bd)
		}
	}
	workers = min(workers, rows)
	if workers <= 1 {
		for r := range rows {
			for c := range cols {
				sb(r, c)
			}
		}

		return
	}
	done := make([]atomic.Int32, rows)
	var next atomic.Int32
	var mu sync.Mutex
	cond := sync.NewCond(&mu)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				r := int(next.Add(1)) - 1
				if r >= rows {
					return
				}
				for c := range cols {
					if r > 0 {
						need := int32(min(c+2, cols))
						if done[r-1].Load() < need {
							mu.Lock()
							for done[r-1].Load() < need {
								cond.Wait()
							}
							mu.Unlock()
						}
					}
					sb(r, c)
					done[r].Store(int32(c + 1))
					mu.Lock()
					cond.Broadcast()
					mu.Unlock()
				}
			}
		}()
	}
	wg.Wait()
}

type lfCell struct {
	lvl  uint8
	tx   uint8
	filt bool
	bmx  int
	bmy  int
}

func loopFilterSB[T pixel](d *Decoder, buf []T, stride, plane, row, col, ssX, ssY, bd int) {
	miRows, miCols := d.miRows, d.miCols
	cols, rows := 8>>ssX, 8>>ssY
	var cells [64]lfCell
	for cr := range rows {
		for cc := range cols {
			c := &cells[cr*cols+cc]
			r, k := row+cr<<ssY, col+cc<<ssX
			if r >= miRows || k >= miCols {
				continue
			}
			mi := d.grid[r*miCols+k]
			c.lvl = d.lfLevels[mi.segID][max(mi.ref[0], 0)][modeLFLut[mi.mode]]
			c.tx = mi.txSize
			if plane > 0 {
				c.tx = uint8(uvTxSize(mi, ssX, ssY))
			}
			bs := int(mi.sbType)
			bx, by := bs, bs
			if ssX == 1 {
				bx = max(block16x16, bs)
			}
			if ssY == 1 {
				by = max(block16x16, bs)
			}
			c.bmx = 8*int(num8x8Wide[bx]) - 1
			c.bmy = 8*int(num8x8High[by]) - 1
			c.filt = mi.ref[0] <= refIntra || !mi.skip
		}
	}
	shift := bd - 8
	for pass := range 2 {
		edges, runs := 16>>ssX, rows
		if pass == 1 {
			edges, runs = 16>>ssY, cols
		}
		for edge := range edges {
			for j := range runs {
				var x, y int
				var c *lfCell
				if pass == 0 {
					x = col*8 + edge*(4<<ssX)
					y = row*8 + (j << (3 + ssY))
					c = &cells[j*cols+edge>>1]
				} else {
					x = col*8 + (j << (3 + ssX))
					y = row*8 + edge*(4<<ssY)
					c = &cells[(edge>>1)*cols+j]
				}
				if c.lvl == 0 || x >= 8*miCols || y >= 8*miRows || pass == 0 && x == 0 || pass == 1 && y == 0 {
					continue
				}
				txSz := int(c.tx)
				blockEdge := false
				if pass == 0 {
					blockEdge = x&c.bmx == 0
				} else {
					blockEdge = y&c.bmy == 0
				}
				txEdge := edge&(1<<txSz-1) == 0
				if pass == 1 && ssX == 1 && miCols&1 != 0 && edge&1 != 0 && x+8 >= miCols*8 {
					txEdge = false
				}
				if !blockEdge && !(txEdge && c.filt) {
					continue
				}
				size := min(tx16x16, txSz)
				if txSz == tx4x4 && edge&7 == 0 {
					size = tx8x8
				}
				if size == tx16x16 && (pass == 0 && ssX == 1 && x>>3 == miCols-1 || pass == 1 && ssY == 1 && y>>3 == miRows-1) {
					size = tx8x8
				}
				var n, step, along int
				if pass == 0 {
					n = min(8, (8*miRows-y+(1<<ssY)-1)>>ssY)
					step, along = 1, stride
				} else {
					n = min(8, (8*miCols-x+(1<<ssX)-1)>>ssX)
					step, along = stride, 1
				}
				lvl := int(c.lvl)
				lim := int(d.lfInfo.limit[lvl]) << shift
				blim := int(d.lfInfo.blimit[lvl]) << shift
				thr := (lvl >> 4) << shift
				filterRun(buf, (y>>ssY)*stride+x>>ssX, along, n, step, size, lim, blim, thr, bd)
			}
		}
	}
}

func filterRun[T pixel](buf []T, off, along, n, s, size, lim, blim, thr, bd int) {
	if n == 8 {
		switch b := any(buf).(type) {
		case []uint8:
			if filterRun8(b, off, along, s, size, lim, blim, thr) {
				return
			}
		case []uint16:
			if filterRun16(b, off, along, s, size, lim, blim, thr, bd) {
				return
			}
		}
	}
	for k := range n {
		filterSample(buf, off+k*along, s, size, lim, blim, thr, bd)
	}
}

func filterSample[T pixel](buf []T, o, s, size, lim, blim, thr, bd int) {
	p3, p2, p1, p0 := int(buf[o-4*s]), int(buf[o-3*s]), int(buf[o-2*s]), int(buf[o-s])
	q0, q1, q2, q3 := int(buf[o]), int(buf[o+s]), int(buf[o+2*s]), int(buf[o+3*s])
	if abs(p3-p2) > lim || abs(p2-p1) > lim || abs(p1-p0) > lim || abs(q1-q0) > lim ||
		abs(q2-q1) > lim || abs(q3-q2) > lim || abs(p0-q0)*2+abs(p1-q1)/2 > blim {
		return
	}
	one := 1 << (bd - 8)
	if size >= tx8x8 && abs(p1-p0) <= one && abs(q1-q0) <= one && abs(p2-p0) <= one &&
		abs(q2-q0) <= one && abs(p3-p0) <= one && abs(q3-q0) <= one {
		if size >= tx16x16 {
			p7, p6, p5, p4 := int(buf[o-8*s]), int(buf[o-7*s]), int(buf[o-6*s]), int(buf[o-5*s])
			q4, q5, q6, q7 := int(buf[o+4*s]), int(buf[o+5*s]), int(buf[o+6*s]), int(buf[o+7*s])
			if abs(p7-p0) <= one && abs(q7-q0) <= one && abs(p6-p0) <= one && abs(q6-q0) <= one &&
				abs(p5-p0) <= one && abs(q5-q0) <= one && abs(p4-p0) <= one && abs(q4-q0) <= one {
				buf[o-7*s] = T((p7*7 + p6*2 + p5 + p4 + p3 + p2 + p1 + p0 + q0 + 8) >> 4)
				buf[o-6*s] = T((p7*6 + p6 + p5*2 + p4 + p3 + p2 + p1 + p0 + q0 + q1 + 8) >> 4)
				buf[o-5*s] = T((p7*5 + p6 + p5 + p4*2 + p3 + p2 + p1 + p0 + q0 + q1 + q2 + 8) >> 4)
				buf[o-4*s] = T((p7*4 + p6 + p5 + p4 + p3*2 + p2 + p1 + p0 + q0 + q1 + q2 + q3 + 8) >> 4)
				buf[o-3*s] = T((p7*3 + p6 + p5 + p4 + p3 + p2*2 + p1 + p0 + q0 + q1 + q2 + q3 + q4 + 8) >> 4)
				buf[o-2*s] = T((p7*2 + p6 + p5 + p4 + p3 + p2 + p1*2 + p0 + q0 + q1 + q2 + q3 + q4 + q5 + 8) >> 4)
				buf[o-s] = T((p7 + p6 + p5 + p4 + p3 + p2 + p1 + p0*2 + q0 + q1 + q2 + q3 + q4 + q5 + q6 + 8) >> 4)
				buf[o] = T((p6 + p5 + p4 + p3 + p2 + p1 + p0 + q0*2 + q1 + q2 + q3 + q4 + q5 + q6 + q7 + 8) >> 4)
				buf[o+s] = T((p5 + p4 + p3 + p2 + p1 + p0 + q0 + q1*2 + q2 + q3 + q4 + q5 + q6 + q7*2 + 8) >> 4)
				buf[o+2*s] = T((p4 + p3 + p2 + p1 + p0 + q0 + q1 + q2*2 + q3 + q4 + q5 + q6 + q7*3 + 8) >> 4)
				buf[o+3*s] = T((p3 + p2 + p1 + p0 + q0 + q1 + q2 + q3*2 + q4 + q5 + q6 + q7*4 + 8) >> 4)
				buf[o+4*s] = T((p2 + p1 + p0 + q0 + q1 + q2 + q3 + q4*2 + q5 + q6 + q7*5 + 8) >> 4)
				buf[o+5*s] = T((p1 + p0 + q0 + q1 + q2 + q3 + q4 + q5*2 + q6 + q7*6 + 8) >> 4)
				buf[o+6*s] = T((p0 + q0 + q1 + q2 + q3 + q4 + q5 + q6*2 + q7*7 + 8) >> 4)

				return
			}
		}
		buf[o-3*s] = T((p3 + p3 + p3 + 2*p2 + p1 + p0 + q0 + 4) >> 3)
		buf[o-2*s] = T((p3 + p3 + p2 + 2*p1 + p0 + q0 + q1 + 4) >> 3)
		buf[o-s] = T((p3 + p2 + p1 + 2*p0 + q0 + q1 + q2 + 4) >> 3)
		buf[o] = T((p2 + p1 + p0 + 2*q0 + q1 + q2 + q3 + 4) >> 3)
		buf[o+s] = T((p1 + p0 + q0 + 2*q1 + q2 + q3 + q3 + 4) >> 3)
		buf[o+2*s] = T((p0 + q0 + q1 + 2*q2 + q3 + q3 + q3 + 4) >> 3)

		return
	}
	half := 0x80 << (bd - 8)
	lo, hi := -(1 << (bd - 1)), (1<<(bd-1))-1
	ps1, ps0, qs0, qs1 := p1-half, p0-half, q0-half, q1-half
	hev := abs(p1-p0) > thr || abs(q1-q0) > thr
	f := 0
	if hev {
		f = min(max(ps1-qs1, lo), hi)
	}
	f = min(max(f+3*(qs0-ps0), lo), hi)
	f1 := min(max(f+4, lo), hi) >> 3
	f2 := min(max(f+3, lo), hi) >> 3
	buf[o] = T(min(max(qs0-f1, lo), hi) + half)
	buf[o-s] = T(min(max(ps0+f2, lo), hi) + half)
	if !hev {
		f = (f1 + 1) >> 1
		buf[o+s] = T(min(max(qs1-f, lo), hi) + half)
		buf[o-2*s] = T(min(max(ps1+f, lo), hi) + half)
	}
}
