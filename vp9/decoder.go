package vp9

import (
	"math"
	"runtime"

	"github.com/gen2brain/vpx/internal/boolcoder"
)

// Decoder decodes a VP9 stream sample by sample. The zero value is ready to use.
type Decoder struct {
	// Threads bounds the goroutines decoding a frame; zero means GOMAXPROCS, one serial.
	Threads int

	// FrameSizeLimit bounds a frame's pixel area; zero is the default, negative none.
	FrameSizeLimit int

	// Accel decodes the frames when it is set. Set it before the first sample.
	Accel Accelerator

	hdr    frameHeader
	cc     colorConfig
	lf     loopFilter
	seg    segmentation
	fc     frameContext
	fcs    [4]frameContext
	counts frameCounts

	txMode       int
	refMode      int
	compFixedRef int
	compVarRef   [2]int

	refs      [8]*frameBuf
	cur       *frameBuf
	prevFrame *frameBuf
	active    [3]refBuf

	width, height  int
	lastWidth      int
	lastHeight     int
	lastShowFrame  bool
	lastFrameType  int
	intraOnly      bool
	lastIntraOnly  bool
	usePrevMVs     bool
	needResync     bool
	started        bool
	miCols, miRows int
	sb64Cols       int
	segMaps        [2][]uint8
	segCur         int
	mis            []modeInfo
	grid           []*modeInfo
	aboveNonzero   [3][]uint8
	abovePartition []uint8
	segDequant     [maxSegments][2][2]int32
	lfLevels       [maxSegments][4][2]uint8
	lfInfo         lfThresholds
	tiles          []tile
	pool           framePool
	sent           int
	out            []*Picture
}

type refBuf struct {
	fb     *frameBuf
	xScale int
	yScale int
	xStep  int
	yStep  int
}

const refScaleShift = 14

func (r *refBuf) setup(otherW, otherH, thisW, thisH int) {
	if !validRefSize(otherW, otherH, thisW, thisH) {
		r.xScale, r.yScale = -1, -1

		return
	}
	r.xScale = (otherW << refScaleShift) / thisW
	r.yScale = (otherH << refScaleShift) / thisH
	r.xStep = r.scaledX(16)
	r.yStep = r.scaledY(16)
}

func (r *refBuf) valid() bool {
	return r.xScale != -1 && r.yScale != -1
}

func (r *refBuf) scaled() bool {
	return r.valid() && (r.xScale != 1<<refScaleShift || r.yScale != 1<<refScaleShift)
}

func (r *refBuf) scaledX(v int) int {
	return int(int64(v) * int64(r.xScale) >> refScaleShift)
}

func (r *refBuf) scaledY(v int) int {
	return int(int64(v) * int64(r.yScale) >> refScaleShift)
}

func validRefSize(refW, refH, w, h int) bool {
	return 2*w >= refW && 2*h >= refH && w <= 16*refW && h <= 16*refH
}

func (d *Decoder) threads() int {
	if d.Threads > 0 {
		return d.Threads
	}

	return runtime.GOMAXPROCS(0)
}

func (d *Decoder) sizeLimit() int {
	switch {
	case d.FrameSizeLimit < 0:
		return -1
	case d.FrameSizeLimit == 0:
		return DefaultFrameSizeLimit
	}

	return d.FrameSizeLimit
}

// Send decodes one container sample, which may be a superframe.
func (d *Decoder) Send(data []byte) error {
	defer func() { d.sent++ }()

	var shown *Picture
	frames, err := splitSuperframe(data)
	if err != nil {
		return err
	}
	for _, f := range frames {
		p, err := d.decodeFrame(f)
		if err != nil {
			d.needResync = true
			if shown != nil {
				shown.Release()
			}

			return err
		}
		if p != nil {
			if shown != nil {
				shown.Release()
			}
			shown = p
		}
	}
	if shown != nil {
		shown.Seq = d.sent
		d.out = append(d.out, shown)
	}

	return nil
}

// Receive returns the next shown picture, or nil when none is waiting; the error is always nil.
func (d *Decoder) Receive() (*Picture, error) {
	if len(d.out) == 0 {
		return nil, nil
	}
	p := d.out[0]
	d.out = d.out[1:]

	return p, nil
}

// Flush drops the waiting pictures and forgets the references, so decoding resumes at a key frame.
func (d *Decoder) Flush() {
	for _, p := range d.out {
		p.Release()
	}
	d.out = d.out[:0]
	d.releaseCur()
	d.dropRefs()
	if d.prevFrame != nil {
		d.prevFrame.unref()
		d.prevFrame = nil
	}
	d.started = false
}

func (d *Decoder) decodeFrame(data []byte) (*Picture, error) {
	if len(data) == 0 {
		return nil, ErrInvalid
	}
	d.lastFrameType = d.hdr.frameType
	d.lastIntraOnly = d.intraOnly

	r := bitReader{buf: data}
	h := &d.hdr
	if err := d.readUncompressedHeader(&r); err != nil {
		d.releaseCur()

		return nil, err
	}
	if h.showExisting {
		fb := d.refs[h.showExistingIdx]
		if fb == nil {
			return nil, ErrInvalid
		}
		d.lastWidth, d.lastHeight = d.width, d.height

		return fb.picture(), nil
	}
	start := r.bytes()
	if r.overrun() || h.compressedSize > len(data)-start {
		d.releaseCur()

		return nil, ErrInvalid
	}

	d.usePrevMVs = !h.errorResilient && d.width == d.lastWidth && d.height == d.lastHeight &&
		!d.lastIntraOnly && d.lastShowFrame && d.lastFrameType != keyFrame && d.prevFrame != nil

	if d.Accel != nil {
		if _, err := d.accelFrame(data, start); err != nil {
			d.releaseCur()

			return nil, err
		}
	} else if err := d.decodeSoftware(data, start); err != nil {
		d.releaseCur()

		return nil, err
	}

	cur := d.cur
	d.cur = nil
	for i := range d.refs {
		if h.refreshFlags&(1<<i) != 0 {
			if d.refs[i] != nil {
				d.refs[i].unref()
			}
			cur.ref()
			d.refs[i] = cur
		}
	}
	if d.prevFrame != nil {
		d.prevFrame.unref()
	}
	d.prevFrame = cur
	d.lastShowFrame = h.showFrame
	if d.seg.enabled {
		d.segCur ^= 1
	}
	d.lastWidth, d.lastHeight = d.width, d.height

	if !h.showFrame {
		return nil, nil
	}

	return cur.picture(), nil
}

func (d *Decoder) decodeSoftware(data []byte, start int) error {
	h := &d.hdr

	d.fc = d.fcs[h.contextIdx]
	d.counts = frameCounts{}
	if err := d.readCompressedHeader(data[start : start+h.compressedSize]); err != nil {
		return err
	}

	if err := d.decodeTiles(data[start+h.compressedSize:]); err != nil {
		return err
	}

	if !h.errorResilient && !h.parallelMode {
		pre := &d.fcs[h.contextIdx]
		adaptCoefProbs(&d.fc, pre, &d.counts, h.intra(), d.lastFrameType == keyFrame)
		if !h.intra() {
			adaptModeProbs(&d.fc, pre, &d.counts, h.interpFilter, d.txMode)
			adaptMVProbs(&d.fc, pre, &d.counts, h.allowHP)
		}
	}
	if h.refreshContext {
		d.fcs[h.contextIdx] = d.fc
	}

	return nil
}

func (d *Decoder) releaseCur() {
	if d.cur != nil {
		d.cur.unref()
		d.cur = nil
	}
}

func (d *Decoder) readUncompressedHeader(r *bitReader) error {
	h := &d.hdr
	if r.f(2) != 2 {
		return ErrInvalid
	}
	h.profile = r.bit() | r.bit()<<1
	if h.profile == 3 && r.flag() {
		return ErrUnsupported
	}
	h.showExisting = r.flag()
	if h.showExisting {
		h.showExistingIdx = r.f(3)
		h.refreshFlags = 0
		d.lf.level = 0
		h.showFrame = true

		return nil
	}
	h.frameType = r.bit()
	h.showFrame = r.flag()
	h.errorResilient = r.flag()
	h.resetContext = 0

	if h.frameType == keyFrame {
		if !readSyncCode(r) {
			return ErrInvalid
		}
		if err := readColorConfig(r, h.profile, &d.cc); err != nil {
			return err
		}
		h.refreshFlags = 0xff
		if err := d.setupFrameSize(r); err != nil {
			return err
		}
	} else {
		d.intraOnly = false
		if !h.showFrame {
			d.intraOnly = r.flag()
		}
		h.intraOnly = d.intraOnly
		if !h.errorResilient {
			h.resetContext = r.f(2)
		}
		if d.intraOnly {
			if !readSyncCode(r) {
				return ErrInvalid
			}
			if h.profile > 0 {
				if err := readColorConfig(r, h.profile, &d.cc); err != nil {
					return err
				}
			} else {
				d.cc = colorConfig{bitDepth: 8, colorSpace: ColorSpaceBT601, ssX: 1, ssY: 1}
			}
			h.refreshFlags = r.f(8)
			if err := d.setupFrameSize(r); err != nil {
				return err
			}
		} else {
			if d.needResync || !d.started {
				return ErrInvalid
			}
			h.refreshFlags = r.f(8)
			for i := range 3 {
				h.refIdx[i] = r.f(3)
				h.signBias[refLast+i] = r.flag()
			}
			if err := d.setupFrameSizeWithRefs(r); err != nil {
				return err
			}
			h.allowHP = r.flag()
			h.interpFilter = filterSwitchable
			if !r.flag() {
				h.interpFilter = int(literalToFilter[r.f(2)])
			}
			for i := range 3 {
				fb := d.refs[h.refIdx[i]]
				d.active[i].fb = fb
				d.active[i].setup(fb.w, fb.h, d.width, d.height)
			}
		}
	}
	if h.frameType == keyFrame {
		h.intraOnly = false
	}

	if !h.errorResilient {
		h.refreshContext = r.flag()
		h.parallelMode = r.flag()
	} else {
		h.refreshContext = false
		h.parallelMode = true
	}
	h.contextIdx = r.f(2)

	if h.intra() || h.errorResilient {
		d.setupPastIndependence()
	}

	readLoopFilter(r, &d.lf)

	h.baseQ = r.f(8)
	h.deltaQYDC = readDeltaQ(r)
	h.deltaQUVDC = readDeltaQ(r)
	h.deltaQUVAC = readDeltaQ(r)
	h.lossless = h.baseQ == 0 && h.deltaQYDC == 0 && h.deltaQUVDC == 0 && h.deltaQUVAC == 0

	readSegmentation(r, &d.seg)
	d.setupSegDequant()

	lo, hi := tileColsLog2Range(d.miCols)
	h.tileColsLog2 = lo
	for h.tileColsLog2 < hi && r.flag() {
		h.tileColsLog2++
	}
	if h.tileColsLog2 > 6 {
		return ErrInvalid
	}
	h.tileRowsLog2 = r.bit()
	if h.tileRowsLog2 != 0 {
		h.tileRowsLog2 += r.bit()
	}
	h.compressedSize = r.f(16)
	if h.compressedSize == 0 {
		return ErrInvalid
	}
	d.started = true

	return nil
}

func (d *Decoder) dropRefs() {
	for i := range d.refs {
		if d.refs[i] != nil {
			d.refs[i].unref()
			d.refs[i] = nil
		}
	}
}

func (d *Decoder) setupFrameSize(r *bitReader) error {
	w, h := readFrameSize(r)
	if err := d.resize(w, h); err != nil {
		return err
	}
	d.readRenderSize(r)
	d.newFrame()
	if d.needResync {
		d.dropRefs()
		d.needResync = false
	}

	return nil
}

func (d *Decoder) setupFrameSizeWithRefs(r *bitReader) error {
	hd := &d.hdr
	var refs [3]*frameBuf
	for i := range refs {
		fb := d.refs[hd.refIdx[i]]
		if fb == nil || fb.bitDepth != d.cc.bitDepth || fb.ssX != d.cc.ssX || fb.ssY != d.cc.ssY {
			return ErrInvalid
		}
		refs[i] = fb
	}
	w, h := 0, 0
	found := false
	for _, fb := range refs {
		if r.flag() {
			w, h = fb.w, fb.h
			found = true

			break
		}
	}
	if !found {
		w, h = readFrameSize(r)
	}
	valid := false
	for _, fb := range refs {
		valid = valid || validRefSize(fb.w, fb.h, w, h)
	}
	if !valid {
		return ErrInvalid
	}
	if err := d.resize(w, h); err != nil {
		return err
	}
	d.readRenderSize(r)
	d.newFrame()

	return nil
}

func (d *Decoder) readRenderSize(r *bitReader) {
	d.hdr.renderW, d.hdr.renderH = d.width, d.height
	if r.flag() {
		d.hdr.renderW, d.hdr.renderH = readFrameSize(r)
	}
}

func (d *Decoder) resize(w, h int) error {
	area := int64(w+63) * int64(h+63)
	if lim := d.sizeLimit(); lim >= 0 && int64(w)*int64(h) > int64(lim) || area > math.MaxInt>>4 {
		return ErrUnsupported
	}
	if w == d.width && h == d.height {
		return nil
	}
	miCols := (w + 7) >> 3
	miRows := (h + 7) >> 3
	n := miCols * miRows
	if miCols > d.miCols || miRows > d.miRows || n > len(d.mis) {
		d.mis = make([]modeInfo, n)
		d.grid = make([]*modeInfo, n)
		d.segMaps[0] = make([]uint8, n)
		d.segMaps[1] = make([]uint8, n)
	} else {
		d.mis = d.mis[:n]
		d.grid = d.grid[:n]
		d.segMaps[0] = d.segMaps[0][:n]
		d.segMaps[1] = d.segMaps[1][:n]
	}
	d.miCols, d.miRows = miCols, miRows
	d.sb64Cols = (miCols + 7) >> 3
	clear(d.segMaps[d.segCur^1])
	aligned := d.sb64Cols * 16
	for i := range d.aboveNonzero {
		d.aboveNonzero[i] = make([]uint8, aligned)
	}
	d.abovePartition = make([]uint8, d.sb64Cols*8)
	d.width, d.height = w, h

	return nil
}

func (d *Decoder) newFrame() {
	d.releaseCur()

	var fb *frameBuf
	if d.Accel != nil {
		fb = &frameBuf{accel: d.Accel, w: d.width, h: d.height, bitDepth: d.cc.bitDepth, ssX: d.cc.ssX, ssY: d.cc.ssY}
		fb.refs.Store(1)
	} else {
		fb = d.pool.get(d.width, d.height, d.cc, d.miCols, d.miRows)
	}

	fb.colorSpace = d.cc.colorSpace
	fb.fullRange = d.cc.fullRange
	fb.renderW, fb.renderH = d.hdr.renderW, d.hdr.renderH
	d.cur = fb
}

func (d *Decoder) setupPastIndependence() {
	d.seg.clearFeatures()
	d.seg.absDelta = false
	clear(d.segMaps[0])
	clear(d.segMaps[1])
	d.lf.setDefaultDeltas()
	d.fc.setDefaults()
	h := &d.hdr
	if h.frameType == keyFrame || h.errorResilient || h.resetContext == 3 {
		for i := range d.fcs {
			d.fcs[i] = d.fc
		}
	} else if h.resetContext == 2 {
		d.fcs[h.contextIdx] = d.fc
	}
	h.signBias = [4]bool{}
	h.contextIdx = 0
}

func qIndex(s *segmentation, seg, base int) int {
	if s.active(seg, segLvlAltQ) {
		v := int(s.featureData[seg][segLvlAltQ])
		if !s.absDelta {
			v += base
		}

		return min(max(v, 0), 255)
	}

	return base
}

var dcQLookup = [3]*[256]int16{&dcQLookup8, &dcQLookup10, &dcQLookup12}

var acQLookup = [3]*[256]int16{&acQLookup8, &acQLookup10, &acQLookup12}

func dcQ(q, delta, bd int) int32 {
	return int32(dcQLookup[(bd-8)>>1][min(max(q+delta, 0), 255)])
}

func acQ(q, delta, bd int) int32 {
	return int32(acQLookup[(bd-8)>>1][min(max(q+delta, 0), 255)])
}

func (d *Decoder) setupSegDequant() {
	h := &d.hdr
	bd := d.cc.bitDepth
	n := 1
	if d.seg.enabled {
		n = maxSegments
	}
	for i := range n {
		q := h.baseQ
		if d.seg.enabled {
			q = qIndex(&d.seg, i, h.baseQ)
		}
		d.segDequant[i][0] = [2]int32{dcQ(q, h.deltaQYDC, bd), acQ(q, 0, bd)}
		d.segDequant[i][1] = [2]int32{dcQ(q, h.deltaQUVDC, bd), acQ(q, h.deltaQUVAC, bd)}
	}
}

func (d *Decoder) readCompressedHeader(data []byte) error {
	var r boolcoder.Decoder
	r.Init(data)
	if r.Bit(128) != 0 {
		return ErrInvalid
	}
	h := &d.hdr
	fc := &d.fc
	if h.lossless {
		d.txMode = txMode4x4
	} else {
		d.txMode = int(r.Literal(2))
		if d.txMode == txMode32x32 {
			d.txMode += int(r.Literal(1))
		}
	}
	if d.txMode == txModeSelect {
		for i := range 2 {
			diffUpdateProb(&r, &fc.tx8[i][0])
		}
		for i := range 2 {
			for j := range 2 {
				diffUpdateProb(&r, &fc.tx16[i][j])
			}
		}
		for i := range 2 {
			for j := range 3 {
				diffUpdateProb(&r, &fc.tx32[i][j])
			}
		}
	}
	for t := 0; t <= int(txModeToBiggest[d.txMode]); t++ {
		if !r.Flag() {
			continue
		}
		for i := range 2 {
			for j := range 2 {
				for k := range 6 {
					n := 6
					if k == 0 {
						n = 3
					}
					for l := range n {
						for m := range 3 {
							diffUpdateProb(&r, &fc.coef[t][i][j][k][l][m])
						}
					}
				}
			}
		}
	}
	for i := range fc.skip {
		diffUpdateProb(&r, &fc.skip[i])
	}
	if !h.intra() {
		for i := range fc.interMode {
			for j := range 3 {
				diffUpdateProb(&r, &fc.interMode[i][j])
			}
		}
		if h.interpFilter == filterSwitchable {
			for i := range fc.switchInterp {
				for j := range 2 {
					diffUpdateProb(&r, &fc.switchInterp[i][j])
				}
			}
		}
		for i := range fc.intraInter {
			diffUpdateProb(&r, &fc.intraInter[i])
		}
		d.refMode = refSingle
		if h.signBias[refGold] != h.signBias[refLast] || h.signBias[refAlt] != h.signBias[refLast] {
			if r.Flag() {
				d.refMode = refCompound
				if r.Flag() {
					d.refMode = refSelect
				}
			}
		}
		if d.refMode != refSingle {
			d.setupCompoundReference()
		}
		if d.refMode == refSelect {
			for i := range fc.compInter {
				diffUpdateProb(&r, &fc.compInter[i])
			}
		}
		if d.refMode != refCompound {
			for i := range fc.singleRef {
				diffUpdateProb(&r, &fc.singleRef[i][0])
				diffUpdateProb(&r, &fc.singleRef[i][1])
			}
		}
		if d.refMode != refSingle {
			for i := range fc.compRef {
				diffUpdateProb(&r, &fc.compRef[i])
			}
		}
		for i := range fc.yMode {
			for j := range 9 {
				diffUpdateProb(&r, &fc.yMode[i][j])
			}
		}
		for i := range fc.partition {
			for j := range 3 {
				diffUpdateProb(&r, &fc.partition[i][j])
			}
		}
		mv := &fc.mv
		for i := range mv.joints {
			updateMVProb(&r, &mv.joints[i])
		}
		for i := range 2 {
			c := &mv.comps[i]
			updateMVProb(&r, &c.sign)
			for j := range c.classes {
				updateMVProb(&r, &c.classes[j])
			}
			updateMVProb(&r, &c.class0[0])
			for j := range c.bits {
				updateMVProb(&r, &c.bits[j])
			}
		}
		for i := range 2 {
			c := &mv.comps[i]
			for j := range 2 {
				for k := range 3 {
					updateMVProb(&r, &c.class0FP[j][k])
				}
			}
			for j := range 3 {
				updateMVProb(&r, &c.fp[j])
			}
		}
		if h.allowHP {
			for i := range 2 {
				c := &mv.comps[i]
				updateMVProb(&r, &c.class0HP)
				updateMVProb(&r, &c.hp)
			}
		}
	}
	if r.Overrun() {
		return ErrInvalid
	}

	return nil
}

func (d *Decoder) setupCompoundReference() {
	b := &d.hdr.signBias
	switch {
	case b[refLast] == b[refGold]:
		d.compFixedRef = refAlt
		d.compVarRef = [2]int{refLast, refGold}
	case b[refLast] == b[refAlt]:
		d.compFixedRef = refGold
		d.compVarRef = [2]int{refLast, refAlt}
	default:
		d.compFixedRef = refLast
		d.compVarRef = [2]int{refGold, refAlt}
	}
}
