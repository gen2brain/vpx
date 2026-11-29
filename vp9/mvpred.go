package vp9

const mvBorder = 16 << 3

func (t *tile) isInside(row, col int) bool {
	r := t.miRow + row
	c := t.miCol + col

	return r >= 0 && c >= t.miColStart && r < t.d.miRows && c < t.miColEnd
}

func (t *tile) candidate(row, col int) *modeInfo {
	return t.d.grid[(t.miRow+row)*t.d.miCols+t.miCol+col]
}

func clampMV(m *mv, minCol, maxCol, minRow, maxRow int) {
	m.col = int16(min(max(int(m.col), minCol), maxCol))
	m.row = int16(min(max(int(m.row), minRow), maxRow))
}

func (t *tile) clampMVRef(m *mv) {
	clampMV(m, t.toLeft-mvBorder, t.toRight+mvBorder, t.toTop-mvBorder, t.toBottom+mvBorder)
}

func useMVHP(m mv) bool {
	return abs(int(m.row)) < 64 && abs(int(m.col)) < 64
}

func abs(v int) int {
	if v < 0 {
		return -v
	}

	return v
}

func lowerMVPrecision(m *mv, allowHP bool) {
	if allowHP && useMVHP(*m) {
		return
	}
	if m.row&1 != 0 {
		if m.row > 0 {
			m.row--
		} else {
			m.row++
		}
	}
	if m.col&1 != 0 {
		if m.col > 0 {
			m.col--
		} else {
			m.col++
		}
	}
}

func (t *tile) scaleMV(c *modeInfo, i int, ref int) mv {
	m := c.mv[i]
	b := &t.d.hdr.signBias
	if b[c.ref[i]] != b[ref] {
		m.row, m.col = -m.row, -m.col
	}

	return m
}

func subBlockMV(c *modeInfo, which, searchCol, block int) mv {
	if block >= 0 && c.sbType < block8x8 {
		i := 0
		if searchCol == 0 {
			i = 1
		}

		return c.bmv[idxNColumnToSubblock[block][i]][which]
	}

	return c.mv[which]
}

type mvList struct {
	mvs   [2]mv
	count int
	early bool
}

func (l *mvList) add(m mv) bool {
	if l.count > 0 {
		if m != l.mvs[0] {
			l.mvs[l.count] = m
			l.count++

			return true
		}

		return false
	}
	l.mvs[0] = m
	l.count = 1

	return l.early
}

func (t *tile) findMVRefs(mode uint8, ref int, block int) ([2]mv, int) {
	d := t.d
	search := &mvRefBlocks[t.mi.sbType]
	l := mvList{early: mode != nearMV}
	b := &d.hdr.signBias
	differentRef := false
	var prev *mvRef
	if d.usePrevMVs {
		prev = &d.prevFrame.mvs[t.miRow*d.miCols+t.miCol]
	}

	i := 0
	if block >= 0 {
		for ; i < 2; i++ {
			p := search[i]
			if !t.isInside(int(p[0]), int(p[1])) {
				continue
			}
			c := t.candidate(int(p[0]), int(p[1]))
			differentRef = true
			if int(c.ref[0]) == ref {
				if l.add(subBlockMV(c, 0, int(p[1]), block)) {
					return t.doneMVRefs(&l)
				}
			} else if int(c.ref[1]) == ref {
				if l.add(subBlockMV(c, 1, int(p[1]), block)) {
					return t.doneMVRefs(&l)
				}
			}
		}
	}
	for ; i < len(search); i++ {
		p := search[i]
		if !t.isInside(int(p[0]), int(p[1])) {
			continue
		}
		c := t.candidate(int(p[0]), int(p[1]))
		differentRef = true
		if int(c.ref[0]) == ref {
			if l.add(c.mv[0]) {
				return t.doneMVRefs(&l)
			}
		} else if int(c.ref[1]) == ref {
			if l.add(c.mv[1]) {
				return t.doneMVRefs(&l)
			}
		}
	}
	if prev != nil {
		if int(prev.ref[0]) == ref {
			if l.add(prev.mv[0]) {
				return t.doneMVRefs(&l)
			}
		} else if int(prev.ref[1]) == ref {
			if l.add(prev.mv[1]) {
				return t.doneMVRefs(&l)
			}
		}
	}
	if differentRef {
		for i := range search {
			p := search[i]
			if !t.isInside(int(p[0]), int(p[1])) {
				continue
			}
			c := t.candidate(int(p[0]), int(p[1]))
			if !c.isInter() {
				continue
			}
			if int(c.ref[0]) != ref {
				if l.add(t.scaleMV(c, 0, ref)) {
					return t.doneMVRefs(&l)
				}
			}
			if c.compound() && int(c.ref[1]) != ref && c.mv[1] != c.mv[0] {
				if l.add(t.scaleMV(c, 1, ref)) {
					return t.doneMVRefs(&l)
				}
			}
		}
	}
	if prev != nil {
		if int(prev.ref[0]) != ref && prev.ref[0] > refIntra {
			m := prev.mv[0]
			if b[prev.ref[0]] != b[ref] {
				m.row, m.col = -m.row, -m.col
			}
			if l.add(m) {
				return t.doneMVRefs(&l)
			}
		}
		if prev.ref[1] > refIntra && int(prev.ref[1]) != ref && prev.mv[1] != prev.mv[0] {
			m := prev.mv[1]
			if b[prev.ref[1]] != b[ref] {
				m.row, m.col = -m.row, -m.col
			}
			if l.add(m) {
				return t.doneMVRefs(&l)
			}
		}
	}
	if mode == nearMV {
		l.count = 2
	} else {
		l.count = 1
	}

	return t.doneMVRefs(&l)
}

func (t *tile) doneMVRefs(l *mvList) ([2]mv, int) {
	for i := range l.count {
		t.clampMVRef(&l.mvs[i])
	}

	return l.mvs, l.count
}

func (t *tile) modeContext() int {
	search := &mvRefBlocks[t.mi.sbType]
	n := 0
	for i := range 2 {
		p := search[i]
		if t.isInside(int(p[0]), int(p[1])) {
			n += int(mode2Counter[t.candidate(int(p[0]), int(p[1])).mode])
		}
	}

	return int(counterToContext[n])
}

func (t *tile) appendSub8x8MVs(mode uint8, block, ref int) mv {
	mi := t.mi
	r := int(mi.ref[ref])
	var best mv
	switch block {
	case 0:
		l, n := t.findMVRefs(mode, r, block)
		best = l[n-1]
	case 1, 2:
		if mode == nearestMV {
			return mi.bmv[0][ref]
		}
		l, _ := t.findMVRefs(mode, r, block)
		for n := range 2 {
			if mi.bmv[0][ref] != l[n] {
				return l[n]
			}
		}
	case 3:
		if mode == nearestMV {
			return mi.bmv[2][ref]
		}
		if mi.bmv[2][ref] != mi.bmv[1][ref] {
			return mi.bmv[1][ref]
		}
		if mi.bmv[2][ref] != mi.bmv[0][ref] {
			return mi.bmv[0][ref]
		}
		l, _ := t.findMVRefs(mode, r, block)
		for n := range 2 {
			if mi.bmv[2][ref] != l[n] {
				return l[n]
			}
		}
	}

	return best
}
