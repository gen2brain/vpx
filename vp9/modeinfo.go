package vp9

type mv struct {
	row, col int16
}

type modeInfo struct {
	sbType  uint8
	mode    uint8
	uvMode  uint8
	txSize  uint8
	skip    bool
	segID   uint8
	segPred bool
	interp  uint8
	ref     [2]int8
	mv      [2]mv
	bmode   [4]uint8
	bmv     [4][2]mv
}

func (m *modeInfo) isInter() bool {
	return m.ref[0] > refIntra
}

func (m *modeInfo) compound() bool {
	return m.ref[1] > refIntra
}

func (m *modeInfo) yMode(b int) uint8 {
	if m.sbType < block8x8 {
		return m.bmode[b]
	}

	return m.mode
}

func (t *tile) leftBlockMode(b int) uint8 {
	if b == 0 || b == 2 {
		if t.left == nil || t.left.isInter() {
			return dcPred
		}

		return t.left.yMode(b + 1)
	}

	return t.mi.bmode[b-1]
}

func (t *tile) aboveBlockMode(b int) uint8 {
	if b == 0 || b == 1 {
		if t.above == nil || t.above.isInter() {
			return dcPred
		}

		return t.above.yMode(b + 2)
	}

	return t.mi.bmode[b-2]
}

func (t *tile) readIntraModeKF(b int) uint8 {
	return uint8(t.r.Tree(intraModeTree, kfYModeProbs[t.aboveBlockMode(b)][t.leftBlockMode(b)][:]))
}

func (t *tile) readIntraModeY(group int) uint8 {
	m := uint8(t.r.Tree(intraModeTree, t.d.fc.yMode[group][:]))
	if t.counts != nil {
		t.counts.yMode[group][m]++
	}

	return m
}

func (t *tile) readIntraModeUV(y uint8) uint8 {
	m := uint8(t.r.Tree(intraModeTree, t.d.fc.uvMode[y][:]))
	if t.counts != nil {
		t.counts.uvMode[y][m]++
	}

	return m
}

func (t *tile) readInterMode(ctx int) uint8 {
	m := t.r.Tree(interModeTree, t.d.fc.interMode[ctx][:])
	if t.counts != nil {
		t.counts.interMode[ctx][m]++
	}

	return uint8(nearestMV + m)
}

func (t *tile) txSizeContext() int {
	maxTx := int(maxTxSize[t.mi.sbType])
	a, l := maxTx, maxTx
	if t.above != nil && !t.above.skip {
		a = int(t.above.txSize)
	}
	if t.left != nil && !t.left.skip {
		l = int(t.left.txSize)
	}
	if t.left == nil {
		l = a
	}
	if t.above == nil {
		a = l
	}
	if a+l > maxTx {
		return 1
	}

	return 0
}

func (t *tile) readTxSize(allowSelect bool) uint8 {
	d := t.d
	maxTx := maxTxSize[t.mi.sbType]
	if allowSelect && d.txMode == txModeSelect && t.mi.sbType >= block8x8 {
		ctx := t.txSizeContext()
		var probs []uint8
		switch maxTx {
		case tx8x8:
			probs = d.fc.tx8[ctx][:]
		case tx16x16:
			probs = d.fc.tx16[ctx][:]
		default:
			probs = d.fc.tx32[ctx][:]
		}
		tx := t.r.Bit(probs[0])
		if tx != tx4x4 && maxTx >= tx16x16 {
			tx += t.r.Bit(probs[1])
			if tx != tx8x8 && maxTx >= tx32x32 {
				tx += t.r.Bit(probs[2])
			}
		}
		if t.counts != nil {
			switch maxTx {
			case tx8x8:
				t.counts.tx8[ctx][tx]++
			case tx16x16:
				t.counts.tx16[ctx][tx]++
			default:
				t.counts.tx32[ctx][tx]++
			}
		}

		return uint8(tx)
	}

	return min(maxTx, txModeToBiggest[d.txMode])
}

func (t *tile) segIDFrom(m []uint8, xmis, ymis int) uint8 {
	cols := t.d.miCols
	off := t.miRow*cols + t.miCol
	s := uint8(maxSegments - 1)
	for y := range ymis {
		for x := range xmis {
			s = min(s, m[off+y*cols+x])
		}
	}

	return s
}

func (t *tile) setSegID(m []uint8, xmis, ymis int, id uint8) {
	cols := t.d.miCols
	off := t.miRow*cols + t.miCol
	for y := range ymis {
		row := m[off+y*cols : off+y*cols+xmis]
		for x := range row {
			row[x] = id
		}
	}
}

func (t *tile) copySegID(xmis, ymis int) {
	d := t.d
	cols := d.miCols
	off := t.miRow*cols + t.miCol
	last, cur := d.segMaps[d.segCur^1], d.segMaps[d.segCur]
	for y := range ymis {
		i := off + y*cols
		copy(cur[i:i+xmis], last[i:i+xmis])
	}
}

func (t *tile) readIntraSegID(xmis, ymis int) uint8 {
	d := t.d
	if !d.seg.enabled {
		return 0
	}
	if !d.seg.updateMap {
		t.copySegID(xmis, ymis)

		return 0
	}
	id := uint8(t.r.Tree(segmentTree, d.seg.treeProbs[:]))
	t.setSegID(d.segMaps[d.segCur], xmis, ymis, id)

	return id
}

func (t *tile) readInterSegID(xmis, ymis int) uint8 {
	d := t.d
	if !d.seg.enabled {
		return 0
	}
	pred := t.segIDFrom(d.segMaps[d.segCur^1], xmis, ymis)
	if !d.seg.updateMap {
		t.copySegID(xmis, ymis)

		return pred
	}
	var id uint8
	if d.seg.temporalUpdate {
		ctx := 0
		if t.above != nil && t.above.segPred {
			ctx++
		}
		if t.left != nil && t.left.segPred {
			ctx++
		}
		t.mi.segPred = t.r.Bit(d.seg.predProbs[ctx]) != 0
		if t.mi.segPred {
			id = pred
		} else {
			id = uint8(t.r.Tree(segmentTree, d.seg.treeProbs[:]))
		}
	} else {
		id = uint8(t.r.Tree(segmentTree, d.seg.treeProbs[:]))
	}
	t.setSegID(d.segMaps[d.segCur], xmis, ymis, id)

	return id
}

func (t *tile) readSkip() bool {
	d := t.d
	if d.seg.active(int(t.mi.segID), segLvlSkip) {
		return true
	}
	ctx := 0
	if t.above != nil && t.above.skip {
		ctx++
	}
	if t.left != nil && t.left.skip {
		ctx++
	}
	s := t.r.Bit(d.fc.skip[ctx])
	if t.counts != nil {
		t.counts.skip[ctx][s]++
	}

	return s != 0
}

func (t *tile) readIntraFrameModeInfo(xmis, ymis int) {
	mi := t.mi
	mi.segID = t.readIntraSegID(xmis, ymis)
	mi.skip = t.readSkip()
	mi.txSize = t.readTxSize(true)
	mi.ref = [2]int8{refIntra, refNone}
	switch mi.sbType {
	case block4x4:
		for i := range 4 {
			mi.bmode[i] = t.readIntraModeKF(i)
		}
		mi.mode = mi.bmode[3]
	case block4x8:
		mi.bmode[0] = t.readIntraModeKF(0)
		mi.bmode[2] = mi.bmode[0]
		mi.bmode[1] = t.readIntraModeKF(1)
		mi.bmode[3] = mi.bmode[1]
		mi.mode = mi.bmode[1]
	case block8x4:
		mi.bmode[0] = t.readIntraModeKF(0)
		mi.bmode[1] = mi.bmode[0]
		mi.bmode[2] = t.readIntraModeKF(2)
		mi.bmode[3] = mi.bmode[2]
		mi.mode = mi.bmode[2]
	default:
		mi.mode = t.readIntraModeKF(0)
	}
	mi.uvMode = uint8(t.r.Tree(intraModeTree, kfUVModeProbs[mi.mode][:]))
}

func (t *tile) readIntraBlockModeInfo() {
	mi := t.mi
	switch mi.sbType {
	case block4x4:
		for i := range 4 {
			mi.bmode[i] = t.readIntraModeY(0)
		}
		mi.mode = mi.bmode[3]
	case block4x8:
		mi.bmode[0] = t.readIntraModeY(0)
		mi.bmode[2] = mi.bmode[0]
		mi.bmode[1] = t.readIntraModeY(0)
		mi.bmode[3] = mi.bmode[1]
		mi.mode = mi.bmode[1]
	case block8x4:
		mi.bmode[0] = t.readIntraModeY(0)
		mi.bmode[1] = mi.bmode[0]
		mi.bmode[2] = t.readIntraModeY(0)
		mi.bmode[3] = mi.bmode[2]
		mi.mode = mi.bmode[2]
	default:
		mi.mode = t.readIntraModeY(int(sizeGroup[mi.sbType]))
	}
	mi.uvMode = t.readIntraModeUV(mi.mode)
	mi.interp = 3
	mi.ref = [2]int8{refIntra, refNone}
}

func (t *tile) readIsInter() bool {
	d := t.d
	seg := int(t.mi.segID)
	if d.seg.active(seg, segLvlRefFrame) {
		return d.seg.featureData[seg][segLvlRefFrame] != refIntra
	}
	ctx := t.intraInterContext()
	b := t.r.Bit(d.fc.intraInter[ctx])
	if t.counts != nil {
		t.counts.intraInter[ctx][b]++
	}

	return b != 0
}

func (t *tile) intraInterContext() int {
	a, l := t.above, t.left
	switch {
	case a != nil && l != nil:
		ai, li := !a.isInter(), !l.isInter()
		if ai && li {
			return 3
		}
		if ai || li {
			return 1
		}

		return 0
	case a != nil:
		if !a.isInter() {
			return 2
		}
	case l != nil:
		if !l.isInter() {
			return 2
		}
	}

	return 0
}

func (t *tile) readInterFrameModeInfo(xmis, ymis int) {
	mi := t.mi
	mi.segPred = false
	mi.segID = t.readInterSegID(xmis, ymis)
	mi.skip = t.readSkip()
	inter := t.readIsInter()
	mi.txSize = t.readTxSize(!mi.skip || !inter)
	if inter {
		t.readInterBlockModeInfo()
	} else {
		t.readIntraBlockModeInfo()
	}
}

func (t *tile) readModeInfo(xmis, ymis int) {
	d := t.d
	if d.hdr.intra() {
		t.readIntraFrameModeInfo(xmis, ymis)

		return
	}
	t.readInterFrameModeInfo(xmis, ymis)
	mi := t.mi
	mvs := d.cur.mvs
	cols := d.miCols
	r := mvRef{mv: mi.mv, ref: mi.ref}
	for y := range ymis {
		row := mvs[(t.miRow+y)*cols+t.miCol:][:xmis]
		for x := range row {
			row[x] = r
		}
	}
}

func (t *tile) compRefModeContext() int {
	d := t.d
	a, l := t.above, t.left
	fixed := int8(d.compFixedRef)
	switch {
	case a != nil && l != nil:
		switch {
		case !a.compound() && !l.compound():
			return b2i(a.ref[0] == fixed) ^ b2i(l.ref[0] == fixed)
		case !a.compound():
			return 2 + b2i(a.ref[0] == fixed || !a.isInter())
		case !l.compound():
			return 2 + b2i(l.ref[0] == fixed || !l.isInter())
		}

		return 4
	case a != nil || l != nil:
		e := a
		if e == nil {
			e = l
		}
		if !e.compound() {
			return b2i(e.ref[0] == fixed)
		}

		return 3
	}

	return 1
}

func b2i(b bool) int {
	if b {
		return 1
	}

	return 0
}

func (t *tile) compRefContext() int {
	d := t.d
	a, l := t.above, t.left
	fixIdx := b2i(d.hdr.signBias[d.compFixedRef])
	varIdx := fixIdx ^ 1
	var0, var1 := int8(d.compVarRef[0]), int8(d.compVarRef[1])
	fixed := int8(d.compFixedRef)
	switch {
	case a != nil && l != nil:
		ai, li := !a.isInter(), !l.isInter()
		switch {
		case ai && li:
			return 2
		case ai || li:
			e := a
			if ai {
				e = l
			}
			if !e.compound() {
				return 1 + 2*b2i(e.ref[0] != var1)
			}

			return 1 + 2*b2i(e.ref[varIdx] != var1)
		}
		lsg, asg := !l.compound(), !a.compound()
		vrfa := a.ref[varIdx]
		if asg {
			vrfa = a.ref[0]
		}
		vrfl := l.ref[varIdx]
		if lsg {
			vrfl = l.ref[0]
		}
		switch {
		case vrfa == vrfl && var1 == vrfa:
			return 0
		case lsg && asg:
			if (vrfa == fixed && vrfl == var0) || (vrfl == fixed && vrfa == var0) {
				return 4
			}
			if vrfa == vrfl {
				return 3
			}

			return 1
		case lsg || asg:
			vrfc, rfs := vrfl, vrfa
			if lsg {
				vrfc = vrfa
			}
			if !asg {
				rfs = vrfl
			}
			if vrfc == var1 && rfs != var1 {
				return 1
			}
			if rfs == var1 && vrfc != var1 {
				return 2
			}

			return 4
		case vrfa == vrfl:
			return 4
		}

		return 2
	case a != nil || l != nil:
		e := a
		if e == nil {
			e = l
		}
		if !e.isInter() {
			return 2
		}
		if e.compound() {
			return 4 * b2i(e.ref[varIdx] != var1)
		}

		return 3 * b2i(e.ref[0] != var1)
	}

	return 2
}

func (t *tile) singleRefP1Context() int {
	a, l := t.above, t.left
	switch {
	case a != nil && l != nil:
		ai, li := !a.isInter(), !l.isInter()
		switch {
		case ai && li:
			return 2
		case ai || li:
			e := a
			if ai {
				e = l
			}
			if !e.compound() {
				return 4 * b2i(e.ref[0] == refLast)
			}

			return 1 + b2i(e.ref[0] == refLast || e.ref[1] == refLast)
		}
		a2, l2 := a.compound(), l.compound()
		a0, a1, l0, l1 := a.ref[0], a.ref[1], l.ref[0], l.ref[1]
		switch {
		case a2 && l2:
			return 1 + b2i(a0 == refLast || a1 == refLast || l0 == refLast || l1 == refLast)
		case a2 || l2:
			rfs, crf1, crf2 := l0, a0, a1
			if !a2 {
				rfs, crf1, crf2 = a0, l0, l1
			}
			if rfs == refLast {
				return 3 + b2i(crf1 == refLast || crf2 == refLast)
			}

			return b2i(crf1 == refLast || crf2 == refLast)
		}

		return 2*b2i(a0 == refLast) + 2*b2i(l0 == refLast)
	case a != nil || l != nil:
		e := a
		if e == nil {
			e = l
		}
		if !e.isInter() {
			return 2
		}
		if !e.compound() {
			return 4 * b2i(e.ref[0] == refLast)
		}

		return 1 + b2i(e.ref[0] == refLast || e.ref[1] == refLast)
	}

	return 2
}

func (t *tile) singleRefP2Context() int {
	a, l := t.above, t.left
	switch {
	case a != nil && l != nil:
		ai, li := !a.isInter(), !l.isInter()
		switch {
		case ai && li:
			return 2
		case ai || li:
			e := a
			if ai {
				e = l
			}
			if !e.compound() {
				if e.ref[0] == refLast {
					return 3
				}

				return 4 * b2i(e.ref[0] == refGold)
			}

			return 1 + 2*b2i(e.ref[0] == refGold || e.ref[1] == refGold)
		}
		a2, l2 := a.compound(), l.compound()
		a0, a1, l0, l1 := a.ref[0], a.ref[1], l.ref[0], l.ref[1]
		switch {
		case a2 && l2:
			if a0 == l0 && a1 == l1 {
				return 3 * b2i(a0 == refGold || a1 == refGold || l0 == refGold || l1 == refGold)
			}

			return 2
		case a2 || l2:
			rfs, crf1, crf2 := l0, a0, a1
			if !a2 {
				rfs, crf1, crf2 = a0, l0, l1
			}
			switch rfs {
			case refGold:
				return 3 + b2i(crf1 == refGold || crf2 == refGold)
			case refAlt:
				return b2i(crf1 == refGold || crf2 == refGold)
			}

			return 1 + 2*b2i(crf1 == refGold || crf2 == refGold)
		}
		switch {
		case a0 == refLast && l0 == refLast:
			return 3
		case a0 == refLast || l0 == refLast:
			e0 := a0
			if a0 == refLast {
				e0 = l0
			}

			return 4 * b2i(e0 == refGold)
		}

		return 2*b2i(a0 == refGold) + 2*b2i(l0 == refGold)
	case a != nil || l != nil:
		e := a
		if e == nil {
			e = l
		}
		if !e.isInter() || (e.ref[0] == refLast && !e.compound()) {
			return 2
		}
		if !e.compound() {
			return 4 * b2i(e.ref[0] == refGold)
		}

		return 3 * b2i(e.ref[0] == refGold || e.ref[1] == refGold)
	}

	return 2
}

func (t *tile) readRefFrames() {
	d := t.d
	mi := t.mi
	seg := int(mi.segID)
	if d.seg.active(seg, segLvlRefFrame) {
		mi.ref = [2]int8{int8(d.seg.featureData[seg][segLvlRefFrame]), refNone}

		return
	}
	mode := d.refMode
	if mode == refSelect {
		ctx := t.compRefModeContext()
		mode = t.r.Bit(d.fc.compInter[ctx])
		if t.counts != nil {
			t.counts.compInter[ctx][mode]++
		}
	}
	if mode == refCompound {
		idx := b2i(d.hdr.signBias[d.compFixedRef])
		ctx := t.compRefContext()
		bit := t.r.Bit(d.fc.compRef[ctx])
		if t.counts != nil {
			t.counts.compRef[ctx][bit]++
		}
		mi.ref[idx] = int8(d.compFixedRef)
		mi.ref[idx^1] = int8(d.compVarRef[bit])

		return
	}
	ctx0 := t.singleRefP1Context()
	b0 := t.r.Bit(d.fc.singleRef[ctx0][0])
	if t.counts != nil {
		t.counts.singleRef[ctx0][0][b0]++
	}
	mi.ref = [2]int8{refLast, refNone}
	if b0 != 0 {
		ctx1 := t.singleRefP2Context()
		b1 := t.r.Bit(d.fc.singleRef[ctx1][1])
		if t.counts != nil {
			t.counts.singleRef[ctx1][1][b1]++
		}
		mi.ref[0] = refGold
		if b1 != 0 {
			mi.ref[0] = refAlt
		}
	}
}

func (t *tile) switchableInterpContext() int {
	lt, at := 3, 3
	if t.left != nil {
		lt = int(t.left.interp)
	}
	if t.above != nil {
		at = int(t.above.interp)
	}
	switch {
	case lt == at:
		return lt
	case lt == 3:
		return at
	case at == 3:
		return lt
	}

	return 3
}

func (t *tile) readMVComponent(c *mvComponentProbs, usehp bool) int {
	sign := t.r.Bit(c.sign)
	class := t.r.Tree(mvClassTree, c.classes[:])
	var mag, d, fr, hp int
	if class == 0 {
		d = t.r.Bit(c.class0[0])
		fr = t.r.Tree(mvFPTree, c.class0FP[d][:])
		hp = 1
		if usehp {
			hp = t.r.Bit(c.class0HP)
		}
	} else {
		n := class
		for i := range n {
			d |= t.r.Bit(c.bits[i]) << i
		}
		mag = 2 << (class + 2)
		fr = t.r.Tree(mvFPTree, c.fp[:])
		hp = 1
		if usehp {
			hp = t.r.Bit(c.hp)
		}
	}
	mag += (d<<3 | fr<<1 | hp) + 1
	if sign != 0 {
		return -mag
	}

	return mag
}

func (t *tile) countMVComponent(v int, c *mvComponentCounts) {
	s := 0
	if v < 0 {
		s = 1
		v = -v
	}
	c.sign[s]++
	z := v - 1
	class := 10
	if z < 2*4096 {
		class = int(mvClassLog2[z>>3])
	}
	o := z
	if class > 0 {
		o -= 2 << (class + 2)
	}
	c.classes[class]++
	d := o >> 3
	f := o >> 1 & 3
	e := o & 1
	if class == 0 {
		c.class0[d]++
		c.class0FP[d][f]++
		c.class0HP[e]++
	} else {
		for i := range class {
			c.bits[i][d>>i&1]++
		}
		c.fp[f]++
		c.hp[e]++
	}
}

func (t *tile) readMV(ref mv) (mv, bool) {
	d := t.d
	fc := &d.fc.mv
	j := t.r.Tree(mvJointTree, fc.joints[:])
	usehp := d.hdr.allowHP && useMVHP(ref)
	var diff [2]int
	if j == mvJointHZVNZ || j == mvJointHNZVNZ {
		diff[0] = t.readMVComponent(&fc.comps[0], usehp)
	}
	if j == mvJointHNZVZ || j == mvJointHNZVNZ {
		diff[1] = t.readMVComponent(&fc.comps[1], usehp)
	}
	if t.counts != nil {
		t.counts.mvJoints[j]++
		if diff[0] != 0 {
			t.countMVComponent(diff[0], &t.counts.mvComps[0])
		}
		if diff[1] != 0 {
			t.countMVComponent(diff[1], &t.counts.mvComps[1])
		}
	}
	r := int(ref.row) + diff[0]
	c := int(ref.col) + diff[1]
	const lo, hi = -(1 << 14), (1 << 14) - 1

	return mv{row: int16(r), col: int16(c)}, r > lo && r < hi && c > lo && c < hi
}

func (t *tile) assignMV(mode uint8, out *[2]mv, refMV, nearMVs [2]mv, compound bool) bool {
	n := 1
	if compound {
		n = 2
	}
	switch mode {
	case newMV:
		ok := true
		for i := range n {
			m, v := t.readMV(refMV[i])
			out[i] = m
			ok = ok && v
		}

		return ok
	case nearMV, nearestMV:
		*out = nearMVs
	case zeroMV:
		*out = [2]mv{}
	}

	return true
}

func (t *tile) readInterBlockModeInfo() {
	d := t.d
	mi := t.mi
	allowHP := d.hdr.allowHP
	var best [2]mv
	t.readRefFrames()
	compound := mi.compound()
	n := 1
	if compound {
		n = 2
	}
	ctx := t.modeContext()
	if d.seg.active(int(mi.segID), segLvlSkip) {
		mi.mode = zeroMV
		if mi.sbType < block8x8 {
			t.err = ErrUnsupported

			return
		}
	} else if mi.sbType >= block8x8 {
		mi.mode = t.readInterMode(ctx)
	}
	if d.hdr.interpFilter == filterSwitchable {
		c := t.switchableInterpContext()
		f := t.r.Tree(switchableInterpTree, d.fc.switchInterp[c][:])
		if t.counts != nil {
			t.counts.switchInterp[c][f]++
		}
		mi.interp = uint8(f)
	} else {
		mi.interp = uint8(d.hdr.interpFilter)
	}

	if mi.sbType < block8x8 {
		w4 := 1 << t.bwl
		h4 := 1 << t.bhl
		gotNew := false
		var bestSub [2]mv
		var bmode uint8
		for idy := 0; idy < 2; idy += h4 {
			for idx := 0; idx < 2; idx += w4 {
				j := idy*2 + idx
				bmode = t.readInterMode(ctx)
				if bmode == nearestMV || bmode == nearMV {
					for r := range n {
						bestSub[r] = t.appendSub8x8MVs(bmode, j, r)
					}
				} else if bmode == newMV && !gotNew {
					for r := range n {
						l, _ := t.findMVRefs(newMV, int(mi.ref[r]), -1)
						lowerMVPrecision(&l[0], allowHP)
						best[r] = l[0]
					}
					gotNew = true
				}
				if !t.assignMV(bmode, &mi.bmv[j], best, bestSub, compound) {
					t.err = ErrInvalid

					return
				}
				if h4 == 2 {
					mi.bmv[j+2] = mi.bmv[j]
				}
				if w4 == 2 {
					mi.bmv[j+1] = mi.bmv[j]
				}
			}
		}
		mi.mode = bmode
		mi.mv = mi.bmv[3]

		return
	}
	if mi.mode != zeroMV {
		for r := range n {
			l, cnt := t.findMVRefs(mi.mode, int(mi.ref[r]), -1)
			lowerMVPrecision(&l[cnt-1], allowHP)
			best[r] = l[cnt-1]
		}
	}
	if !t.assignMV(mi.mode, &mi.mv, best, best, compound) {
		t.err = ErrInvalid
	}
}
