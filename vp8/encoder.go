package vp8

import "math"

// EncodeOptions are the lossy encoding parameters.
type EncodeOptions struct {
	// Quality in the range [0,100].
	Quality int
	// Method is the quality/speed trade-off in the range [0,6].
	Method int
	// Threads is the number of goroutines to encode with. Zero means
	// [runtime.GOMAXPROCS], one is serial.
	Threads int
}

const y2Block = 24

var (
	fixedCostsI16 = [4]int{663, 919, 872, 919}
	fixedCostsUV  = [4]int{302, 984, 439, 642}
)

type mbInfo struct {
	ymode  uint8
	uvMode uint8
	skip   bool
	i4x4   bool
	inter  bool
	mode   uint8
	mv     mv
	imodes [16]uint8
}

const (
	maxPartition0   = 1 << 19
	maxI4HeaderBits = 256 * 16 * 16
	minI4HeaderBits = 256
)

// Encoder encodes VP8 frames. The zero value is ready to use, and reusing one
// across frames reuses its buffers and its reference frames.
type Encoder struct {
	mbEncoder
	rec   Decoder
	proba proba
	costs levelCostTables
	src   *Picture

	mbW, mbH             int
	baseQ                int
	uvDCBoost, uvACBoost int
	quants               [numSegments]segmentQuant
	i4HeaderBits         int
	p0Limit              int
	filterLevel          int
	useSkip              bool
	skipProb             uint8
	info                 []mbInfo
	ctx                  []mbCtx

	hdr     boolEnc
	tok     boolEnc
	out     []byte
	pipe    *encPipeline
	wf      *wfState
	rowToks []tokenRow

	i4Modes                   int
	rdUV, trellis, trellisAll bool
	keyFrame                  bool
	probIntra                 uint8
	probaNew                  [numSlots]uint8
	probaFlat                 [2048]uint8
	intraSaved                i16State
	threads                   int
}

// mbEncoder is private to one row worker. The serial encoder uses the
// same path with the decoder's reconstruction buffer for inter prediction.
type mbEncoder struct {
	frame *Encoder
	row   *mbPixels
	*segmentQuant
	sc     [yuvSize]uint8
	lv     mbLevels
	tokens tokenBuf

	// Mode search may run ahead of the token writer on inter frames.
	leftCtx, writeLeftCtx mbCtx
	topNZ, leftNZ         [4]int
	topUV, leftUV         uint8
	dcNZ                  int
	leftB                 [4]uint8
	i4Levels, i4Coeffs    [16]int16
	saved                 i16State
	savedUV               uvState
	dc                    [16]int16
}

func qualityToQuant(quality int) int {
	c := float64(quality) / 100

	linear := c * 2 / 3
	if c >= 0.75 {
		linear = 2*c - 1
	}

	return clampQ(int(127*(1-math.Pow(linear, 1.0/3))), 127)
}

func (e *Encoder) setup(o EncodeOptions) {
	e.threads = o.Threads
	e.i4Modes = 0
	if o.Method == 2 {
		e.i4Modes = bTMPred + 1 // DC and true motion only.
	} else if o.Method >= 3 {
		e.i4Modes = numBModes
	}
	e.rdUV = o.Method >= 4
	e.trellis = o.Method >= 5
	e.trellisAll = o.Method >= 6
	e.baseQ = qualityToQuant(o.Quality)

	// Preserve color in smooth areas and at edges. VP8 signals one pair
	// of chroma deltas for the entire frame, applied after segmentation.
	e.uvDCBoost = min(5, (e.baseQ+3)/4)
	e.uvACBoost = min(4, (e.baseQ+3)/4)

	e.filterLevel = filterForQuant(e.baseQ)

	e.i4HeaderBits = maxI4HeaderBits

	if e.p0Limit == 0 {
		e.p0Limit = maxPartition0
	}
}

type segmentQuant struct {
	y1, y2, uv       qmatrix
	lambdaI4         int
	lambdaI4Residual int
	lambdaMode       int
	lambdaUV         int

	lambdaTrellisI4  int
	lambdaTrellisI16 int
	lambdaTrellisUV  int
}

func (e *segmentQuant) init(q, dcBoost, acBoost int) {
	e.y1.q[0] = uint32(dcTable[q])
	e.y1.q[1] = uint32(acTable[q])
	e.y2.q[0] = uint32(dcTable[q]) * 2
	e.y2.q[1] = max(uint32(int(acTable[q])*101581>>16), 8)
	e.uv.q[0] = uint32(dcTable[clampQ(q-dcBoost, 117)])
	e.uv.q[1] = uint32(acTable[clampQ(q-acBoost, 127)])

	qi4 := e.y1.expand(0)
	quv := e.uv.expand(2)
	qi16 := e.y2.expand(1)

	// At fine quantizers keep the penalty for expensive directions
	// but reduce the cost of preserving detail in the residual.
	e.lambdaMode = max(1, qi4*qi4>>7)
	e.lambdaI4 = max(e.lambdaMode, 3*qi4*qi4>>7)
	e.lambdaI4Residual = max(e.lambdaMode, qi4*qi4*min(48, qi4+12)>>11)
	e.lambdaUV = 3 * quv * quv >> 6
	if dcBoost > 0 {
		// Round UV DC to the nearest level to preserve small color offsets.
		e.uv.bias[0] = 1 << (qfix - 1)
		e.uv.zthresh[0] = (e.uv.bias[0] - 1) / e.uv.iq[0]
		e.lambdaUV = max(1, quv*quv>>6)
	}

	// Weight low-frequency errors more heavily in the trellis. Keep
	// the chroma rate penalty low enough to retain small color offsets.
	e.lambdaTrellisI4 = max(5*qi4*qi4>>3, 1)
	e.lambdaTrellisI16 = max(3*qi16*qi16>>4, 1)
	e.lambdaTrellisUV = quv * quv >> 1
}

func filterForQuant(q int) int {
	qstep := int(acTable[q]) >> 2
	level := int(levelsFromDelta[0][min(qstep, len(levelsFromDelta[0])-1)]) * 300 / 256

	if level < 2 {
		return 0
	}

	return min(level, 63)
}

func (e *Encoder) allocFrame(still bool) {
	e.rec.hdr = FrameHeader{KeyFrame: e.keyFrame, Show: true, Width: e.src.Width, Height: e.src.Height}
	e.rec.mbW, e.rec.mbH = e.mbW, e.mbH

	e.rec.sixtap = true
	e.rec.fullPixel = -1
	if still {
		// Prediction needs only unfiltered edge samples. There is no
		// future reference frame to store, filter or extend.
		e.rec.allocW, e.rec.allocH = 0, 0
		e.rec.pic = Picture{}
		e.rec.allocRows()
		n := e.mbW * e.mbH
		if cap(e.rec.segmap) < n {
			e.rec.segmap = make([]uint8, n)
		}
		e.rec.segmap = e.rec.segmap[:n]
	} else {
		e.rec.alloc()
	}
	e.setupSegments()
	if !e.rec.seg.enabled {
		e.useBaseQuant()
	}
	if still {
		e.rec.filterType = 0
		return
	}
	e.rec.filter = filterHeader{level: e.filterLevel}

	e.rec.precomputeFilterStrengths()

	e.rec.newIdx = e.rec.freeBuffer()
	e.rec.refCnt[e.rec.newIdx] = 1

	e.rec.frames[e.rec.newIdx].alloc(e.mbW, e.mbH, e.src.Width, e.src.Height)
	e.rec.pic = e.rec.frames[e.rec.newIdx].pic
}

func (e *Encoder) alloc() {
	e.frame, e.row = e, &e.rec.mbPixels
	if cap(e.info) < e.mbW*e.mbH {
		e.info = make([]mbInfo, e.mbW*e.mbH)
	}

	e.info = e.info[:e.mbW*e.mbH]
	if cap(e.rowToks) < e.mbH {
		e.rowToks = make([]tokenRow, e.mbH)
	}
	e.rowToks = e.rowToks[:e.mbH]

	if cap(e.ctx) < e.mbW {
		e.ctx = make([]mbCtx, e.mbW)
	}

	e.ctx = e.ctx[:e.mbW]

	// The encoder uses the decoder's column buffers for neighbor state.
	clear(e.rec.intraT)
	clear(e.ctx)
	clear(e.rec.mbCtx)
}

func loadPlane(dst []byte, off int, src []byte, stride, x0, y0, size, w, h int) {
	for j := range size {
		row := src[min(y0+j, h-1)*stride:]
		d := dst[off+j*bps : off+j*bps+size]

		if x0+size <= w {
			copy(d, row[x0:x0+size])

			continue
		}

		for i := range size {
			d[i] = row[min(x0+i, w-1)]
		}
	}
}

func (e *mbEncoder) loadSource(mbX, mbY int) {
	src := e.frame.src
	uvW, uvH := (src.Width+1)/2, (src.Height+1)/2

	loadPlane(e.sc[:], yOff, src.Y, src.YStride, mbX*16, mbY*16, 16, src.Width, src.Height)
	loadPlane(e.sc[:], uOff, src.U, src.UVStride, mbX*8, mbY*8, 8, uvW, uvH)
	loadPlane(e.sc[:], vOff, src.V, src.UVStride, mbX*8, mbY*8, 8, uvW, uvH)
}

func sse(a, b []byte, off, size int) int {
	if sseAsm != nil && off >= 0 && len(a)-off >= (size-1)*bps+size && len(b)-off >= (size-1)*bps+size {
		return sseAsm(a, b, off, size)
	}

	return sseGo(a, b, off, size)
}

func sseGo(a, b []byte, off, size int) int {
	total := 0

	for j := range size {
		x := a[off+j*bps : off+j*bps+size]
		y := b[off+j*bps : off+j*bps+size]

		for i := range size {
			d := int(x[i]) - int(y[i])
			total += d * d
		}
	}

	return total
}

func (e *mbEncoder) pickLumaMode(mbX, mbY int) uint8 {
	b := e.row.yuv[:]

	best, bestScore := 0, math.MaxInt

	for mode := range 4 {
		predLuma16[checkMode(mbX, mbY, mode)](b, yOff)

		score := 256*sseFast(e.sc[:], b, yOff, 16) + e.lambdaMode*fixedCostsI16[mode]
		if score < bestScore {
			best, bestScore = mode, score
		}
	}

	predLuma16[checkMode(mbX, mbY, best)](b, yOff)

	return uint8(best)
}

func (e *mbEncoder) pickChromaMode(mbX, mbY int, m *mbData, lv *mbLevels) (uint8, uint32) {
	b := e.row.yuv[:]

	best, bestScore := 0, math.MaxInt

	if !e.frame.rdUV {
		for mode := range 4 {
			k := checkMode(mbX, mbY, mode)

			predChroma8[k](b, uOff)
			predChroma8[k](b, vOff)

			score := 256*(sseFast(e.sc[:], b, uOff, 8)+sseFast(e.sc[:], b, vOff, 8)) +
				e.lambdaUV*fixedCostsUV[mode]

			if score < bestScore {
				best, bestScore = mode, score
			}
		}

		k := checkMode(mbX, mbY, best)

		predChroma8[k](b, uOff)
		predChroma8[k](b, vOff)

		return uint8(best), e.transformChroma(m, lv, false)
	}

	refine := e.frame.trellis && !e.frame.trellisAll
	for mode := range 4 {
		k := checkMode(mbX, mbY, mode)

		predChroma8[k](b, uOff)
		predChroma8[k](b, vOff)

		bits := e.transformChroma(m, lv, e.frame.trellisAll)

		doUVTransform(bits, m.coeffs[16*16:], b, uOff)
		doUVTransform(bits>>8, m.coeffs[20*16:], b, vOff)

		score := 256*(sseFast(e.sc[:], b, uOff, 8)+sseFast(e.sc[:], b, vOff, 8)) +
			e.lambdaUV*fixedCostsUV[mode]

		// Residual costs can only increase the score.
		if score >= bestScore {
			continue
		}

		for n := 16; n < 24; n++ {
			ctx := e.chromaContext(lv, n)
			score += e.lambdaUV * coeffCostFast(&e.frame.costs.ptr[2], ctx, 0, lv.levels[n][:], lv.nz[n])
		}

		if score < bestScore {
			best, bestScore = mode, score

			if !refine {
				e.savedUV.store(m, lv, bits)
			}
		}
	}

	if refine {
		k := checkMode(mbX, mbY, best)
		predChroma8[k](b, uOff)
		predChroma8[k](b, vOff)
		return uint8(best), e.transformChroma(m, lv, true)
	}
	return uint8(best), e.savedUV.restore(m, lv)
}

func (e *mbEncoder) transformLuma(m *mbData, lv *mbLevels, trellis bool) uint32 {
	b := e.row.yuv[:]

	for n := 0; n < 16; n += 2 {
		fTransform2(e.sc[:], b, yOff+scan[n], yOff+scan[n], m.coeffs[16*n:])
	}

	fTransformWHT(m.coeffs[:], e.dc[:])

	lv.nz[y2Block] = quantizeBlockFast(e.dc[:], lv.levels[y2Block][:], &e.y2, 0)

	if lv.nz[y2Block] > 1 {
		transformWHT(e.dc[:], m.coeffs[:])
	} else {
		dc0 := (e.dc[0] + 3) >> 3

		for i := 0; i < 16*16; i += 16 {
			m.coeffs[i] = dc0
		}
	}

	bits := uint32(0)

	tnz, lnz := e.topNZ, e.leftNZ

	for n := range 16 {
		blk := m.coeffs[16*n : 16*n+16]

		if trellis {
			x, y := n&3, n>>2

			lv.nz[n] = e.trellisQuantize(blk, lv.levels[n][:], &e.y1, 0, tnz[x]+lnz[y], 1, e.lambdaTrellisI16)

			tnz[x] = b2i(lv.nz[n] > 1)
			lnz[y] = tnz[x]
		} else {
			lv.nz[n] = quantizeBlockFast(blk, lv.levels[n][:], &e.y1, 1)
		}

		bits = nzCodeBits(bits, lv.nz[n], blk[0] != 0)
	}

	return bits
}

// Each chroma plane has two columns and two rows of 4x4 blocks.
// Use the same above/left nonzero contexts as the residual writer.
func (e *mbEncoder) chromaContext(lv *mbLevels, n int) int {
	plane := (n - 16) / 4 * 2
	x, y := n&1, (n>>1)&1
	ctx := 0
	if x != 0 {
		ctx = b2i(lv.nz[n-1] != 0)
	} else {
		ctx = int(e.leftUV >> (plane + y) & 1)
	}
	if y != 0 {
		ctx += b2i(lv.nz[n-2] != 0)
	} else {
		ctx += int(e.topUV >> (plane + x) & 1)
	}
	return ctx
}

func (e *mbEncoder) transformChroma(m *mbData, lv *mbLevels, trellis bool) uint32 {
	b := e.row.yuv[:]
	planes := [2]int{uOff, vOff}

	bits := uint32(0)

	for p, base := range planes {
		plane := uint32(0)

		for i := range 4 {
			n := 16 + 4*p + i
			off := base + (i&1)*4 + (i>>1)*4*bps
			blk := m.coeffs[n*16 : n*16+16]

			fTransformFast(e.sc[:], b, off, off, blk)

			if trellis {
				lv.nz[n] = e.trellisQuantize(blk, lv.levels[n][:], &e.uv, 2, e.chromaContext(lv, n), 0, e.lambdaTrellisUV)
			} else {
				lv.nz[n] = quantizeBlockFast(blk, lv.levels[n][:], &e.uv, 0)
			}
			plane = nzCodeBits(plane, lv.nz[n], blk[0] != 0)
		}

		bits |= plane << (8 * p)
	}

	return bits
}

func (e *mbEncoder) startRow(mbY int) {
	e.row.initRowContext(mbY)
	e.leftCtx = mbCtx{}
	e.leftB = [4]uint8{}
}

func (e *mbEncoder) codeMB(mbX, mbY int, lv *mbLevels, writeTokens bool) {
	e.loadSource(mbX, mbY)
	e.row.loadNeighbors(mbX, mbY)
	e.analyzeMB(mbX, mbY, lv)
	if writeTokens {
		e.writeMB(mbX, lv, e.frame.info[mbY*e.frame.mbW+mbX])
	}
	m := &e.row.mb
	if m.inter() {
		e.frame.rec.predictInter(m, mbX, mbY)
	}
	e.row.finishPixels(m, mbX, mbY, e.frame.keyFrame)
}

func (e *mbEncoder) loadContext(mbX int) {
	top, left := e.frame.rec.mbCtx[1+mbX], e.leftCtx
	for i := range 4 {
		e.topNZ[i] = int(top.nz >> i & 1)
		e.leftNZ[i] = int(left.nz >> i & 1)
	}
	e.dcNZ = int(top.nzDC + left.nzDC)
	e.topUV, e.leftUV = top.nz>>4, left.nz>>4
}

// Only the chosen mode contributes to the next block's context. Intra4
// codes DC with AC, leaving the separate Y2 context untouched.
func (e *mbEncoder) saveContext(mbX int, lv *mbLevels, i4 bool) {
	top, left := &e.frame.rec.mbCtx[1+mbX], &e.leftCtx
	first := b2i(!i4)
	top.nz, left.nz = 0, 0
	for i := range 4 {
		top.nz |= uint8(b2i(lv.nz[12+i] > first)) << i
		left.nz |= uint8(b2i(lv.nz[4*i+3] > first)) << i
	}
	if e.frame.rdUV {
		for i := range 4 {
			n := 16 + 4*(i/2)
			top.nz |= uint8(b2i(lv.nz[n+2+i%2] != 0)) << (4 + i)
			left.nz |= uint8(b2i(lv.nz[n+1+2*(i%2)] != 0)) << (4 + i)
		}
	}
	if !i4 {
		top.nzDC = uint8(b2i(lv.nz[y2Block] > 0))
		left.nzDC = top.nzDC
	}
}

func (e *mbEncoder) analyzeMB(mbX, mbY int, lv *mbLevels) {
	m := &e.row.mb

	clear(m.coeffs[:])

	m.isI4x4 = false
	m.segment = 0
	if e.frame.rec.seg.enabled {
		m.segment = e.frame.rec.segmap[mbY*e.frame.mbW+mbX]
		e.segmentQuant = &e.frame.quants[m.segment]
	}
	m.refFrame = refIntra
	m.mode = 0
	m.needClamp = false

	e.loadContext(mbX)
	intra := e.lumaI16(mbX, mbY, m, lv)

	if e.frame.i4Modes > 0 {
		e.saved.store(m, lv)

		if i4, bits, ok := e.pickIntra4(mbX, mbY, m, lv, intra); ok {
			m.isI4x4 = true
			m.nonZeroY = bits
			lv.nz[y2Block] = 0
			intra = i4
		} else {
			e.saved.restore(m, lv)
		}
	}

	if !m.isI4x4 {
		top := e.frame.rec.intraT[4*mbX : 4*mbX+4 : 4*mbX+4]

		for i := range 4 {
			top[i] = m.imodes[0]
			e.leftB[i] = m.imodes[0]
		}

		if e.frame.trellis && !e.frame.trellisAll {
			predLuma16[checkMode(mbX, mbY, int(m.imodes[0]))](e.row.yuv[:], yOff)
			m.nonZeroY = e.transformLuma(m, lv, true)
		}
	}

	if !e.frame.keyFrame && e.frame.tryInter(mbX, mbY, m, lv, intra) {
		e.finishMB(mbX, mbY, m, lv)

		return
	}

	m.uvMode, m.nonZeroUV = e.pickChromaMode(mbX, mbY, m, lv)

	e.finishMB(mbX, mbY, m, lv)
}

func (e *Encoder) tryInter(mbX, mbY int, m *mbData, lv *mbLevels, intra int) bool {
	e.intraSaved.store(m, lv)

	i4x4, imodes := m.isI4x4, m.imodes

	if e.pickInter(mbX, mbY, m, lv) < intra {
		m.nonZeroY = e.transformLuma(m, lv, e.trellis)
		m.nonZeroUV = e.transformChroma(m, lv, e.trellis)

		return true
	}

	e.intraSaved.restore(m, lv)

	m.isI4x4, m.imodes = i4x4, imodes
	m.refFrame = refIntra
	m.mode = 0
	m.needClamp = false

	*e.rec.modeAt(mbX, mbY) = modeInfo{}

	return false
}

func (e *mbEncoder) finishMB(mbX, mbY int, m *mbData, lv *mbLevels) {
	e.saveContext(mbX, lv, m.isI4x4)

	skip := m.nonZeroY|m.nonZeroUV == 0 && lv.nz[y2Block] == 0

	m.skip = skip
	m.skipped = skip

	info := mbInfo{ymode: m.imodes[0], uvMode: m.uvMode, skip: skip, i4x4: m.isI4x4}

	if m.inter() {
		info = mbInfo{inter: true, mode: m.mode, mv: e.frame.rec.modeAt(mbX, mbY).mv, skip: skip}
	} else if m.isI4x4 {
		info.imodes = m.imodes
	}

	e.frame.info[mbY*e.frame.mbW+mbX] = info
}

type uvState struct {
	coeffs [128]int16
	levels [8][16]int16
	nz     [8]int
	bits   uint32
}

func (s *uvState) store(m *mbData, lv *mbLevels, bits uint32) {
	copy(s.coeffs[:], m.coeffs[16*16:])
	copy(s.levels[:], lv.levels[16:])
	copy(s.nz[:], lv.nz[16:])

	s.bits = bits
}

func (s *uvState) restore(m *mbData, lv *mbLevels) uint32 {
	copy(m.coeffs[16*16:], s.coeffs[:])
	copy(lv.levels[16:], s.levels[:])
	copy(lv.nz[16:], s.nz[:])

	return s.bits
}

type i16State struct {
	coeffs [384]int16
	levels [y2Block + 1][16]int16
	nz     [y2Block + 1]int
	nonZY  uint32
	ymode  uint8
}

func (s *i16State) store(m *mbData, lv *mbLevels) {
	s.coeffs = m.coeffs
	s.levels = lv.levels
	s.nz = lv.nz
	s.nonZY = m.nonZeroY
	s.ymode = m.imodes[0]
}

func (s *i16State) restore(m *mbData, lv *mbLevels) {
	m.coeffs = s.coeffs
	lv.levels = s.levels
	lv.nz = s.nz
	m.nonZeroY = s.nonZY
	m.imodes[0] = s.ymode
}

func (e *mbEncoder) lumaI16(mbX, mbY int, m *mbData, lv *mbLevels) int {
	if !e.frame.trellis {
		m.imodes[0] = e.pickLumaMode(mbX, mbY)
		m.nonZeroY = e.transformLuma(m, lv, false)

		return e.lumaScore(m, lv, fixedCostsI16[m.imodes[0]], math.MaxInt)
	}

	b := e.row.yuv[:]
	best := math.MaxInt

	for mode := range 4 {
		predLuma16[checkMode(mbX, mbY, mode)](b, yOff)

		m.imodes[0] = uint8(mode)
		m.nonZeroY = e.transformLuma(m, lv, e.frame.trellisAll)

		if s := e.lumaScore(m, lv, fixedCostsI16[mode], best); s < best {
			best = s
			e.saved.store(m, lv)
		}
	}

	e.saved.restore(m, lv)

	return best
}

func (e *mbEncoder) lumaScore(m *mbData, lv *mbLevels, rate, limit int) int {
	b := e.row.yuv[:]

	bits := m.nonZeroY

	for n := range 16 {
		doTransform(bits, m.coeffs[n*16:n*16+16], b, yOff+scan[n])
		bits <<= 2
	}

	distortion := 256 * sseFast(e.sc[:], b, yOff, 16)
	if distortion+e.lambdaMode*rate >= limit {
		return limit
	}

	rate += coeffCostFast(&e.frame.costs.ptr[1], e.dcNZ, 0, lv.levels[y2Block][:], lv.nz[y2Block])

	tnz, lnz := e.topNZ, e.leftNZ
	costs0 := &e.frame.costs.ptr[0]
	for n := range 16 {
		x, y := n&3, n>>2
		rate += coeffCostFast(costs0, tnz[x]+lnz[y], 1, lv.levels[n][:], lv.nz[n])
		tnz[x] = b2i(lv.nz[n] > 1)
		lnz[y] = tnz[x]
	}

	return distortion + e.lambdaMode*rate
}

func (e *mbEncoder) writeMB(mbX int, lv *mbLevels, info mbInfo) {
	if info.skip {
		top := &e.frame.ctx[mbX]
		left := &e.writeLeftCtx

		dcT, dcL := top.nzDC, left.nzDC

		*top = mbCtx{}
		*left = mbCtx{}

		if info.i4x4 {
			top.nzDC, left.nzDC = dcT, dcL
		}

		return
	}

	e.putResiduals(mbX, lv, info.i4x4)
}

func b2i(v bool) int {
	if v {
		return 1
	}

	return 0
}

func (e *mbEncoder) putResiduals(mbX int, lv *mbLevels, i4x4 bool) {
	top := &e.frame.ctx[mbX]
	left := &e.writeLeftCtx

	first := 0
	acType := 3

	if !i4x4 {
		e.recordCoeffs(1, int(top.nzDC)+int(left.nzDC), 0, lv.levels[y2Block][:], lv.nz[y2Block])

		nzDC := uint8(0)
		if lv.nz[y2Block] > 0 {
			nzDC = 1
		}

		top.nzDC, left.nzDC = nzDC, nzDC

		first = 1
		acType = 0
	}

	tnz := top.nz & 0x0f
	lnz := left.nz & 0x0f
	n := 0

	for range 4 {
		l := lnz & 1

		for range 4 {
			ctx := int(l) + int(tnz&1)

			e.recordCoeffs(acType, ctx, first, lv.levels[n][:], lv.nz[n])

			l = 0
			if lv.nz[n] > first {
				l = 1
			}

			tnz = tnz>>1 | l<<7
			n++
		}

		tnz >>= 4
		lnz = lnz>>1 | l<<7
	}

	outTNZ := uint32(tnz)
	outLNZ := uint32(lnz >> 4)

	n = 16

	for ch := 0; ch < 4; ch += 2 {
		tnz := top.nz >> (4 + ch)
		lnz := left.nz >> (4 + ch)

		for range 2 {
			l := lnz & 1

			for range 2 {
				ctx := int(l) + int(tnz&1)

				e.recordCoeffs(2, ctx, 0, lv.levels[n][:], lv.nz[n])

				l = 0
				if lv.nz[n] > 0 {
					l = 1
				}

				tnz = tnz>>1 | l<<3
				n++
			}

			tnz >>= 2
			lnz = lnz>>1 | l<<5
		}

		outTNZ |= uint32(tnz) << 4 << ch
		outLNZ |= uint32(lnz&0xf0) << ch
	}

	top.nz = uint8(outTNZ)
	left.nz = uint8(outLNZ)
}

func (e *Encoder) putModes() {
	w := &e.hdr

	clear(e.rec.intraT)

	for i, m := range e.info {
		mbX := i % e.mbW

		if mbX == 0 {
			e.leftB = [4]uint8{}
		}

		if e.rec.seg.enabled {
			id := int(e.rec.segmap[i])
			p := e.proba.segments
			w.putBit(id>>1, p[0])
			w.putBit(id&1, p[1+(id>>1)])
		}

		if e.useSkip {
			w.putBool(m.skip, e.skipProb)
		}

		top := e.rec.intraT[4*mbX : 4*mbX+4 : 4*mbX+4]

		if m.i4x4 {
			w.putBit(0, 145)

			for n := range 16 {
				x, y := n&3, n>>2
				mode := m.imodes[n]

				putBMode(w, &bModeProbs[top[x]][e.leftB[y]], mode)

				top[x] = mode
				e.leftB[y] = mode
			}
		} else {
			w.putBit(1, 145)

			switch m.ymode {
			case dcPred:
				w.putBit(0, 156)
				w.putBit(0, 163)
			case vPred:
				w.putBit(0, 156)
				w.putBit(1, 163)
			case hPred:
				w.putBit(1, 156)
				w.putBit(0, 128)
			default:
				w.putBit(1, 156)
				w.putBit(1, 128)
			}

			for j := range 4 {
				top[j] = m.ymode
				e.leftB[j] = m.ymode
			}
		}

		switch m.uvMode {
		case dcPred:
			w.putBit(0, 142)
		case vPred:
			w.putBit(1, 142)
			w.putBit(0, 114)
		case hPred:
			w.putBit(1, 142)
			w.putBit(1, 114)
			w.putBit(0, 183)
		default:
			w.putBit(1, 142)
			w.putBit(1, 114)
			w.putBit(1, 183)
		}
	}
}

func (e *Encoder) putQuantHeader() {
	w := &e.hdr
	w.putBits(uint32(e.baseQ), 7)

	w.putBits(0, 3) // No Y1 DC, Y2 DC or Y2 AC adjustment.
	for _, boost := range [2]int{e.uvDCBoost, e.uvACBoost} {
		w.putFlag(boost != 0)
		if boost != 0 {
			w.putBits(uint32(boost), 4)
			w.putFlag(true) // Negative delta.
		}
	}
}

func (e *Encoder) putHeader() {
	w := &e.hdr

	w.putBits(0, 2)

	e.putSegments()

	w.putFlag(false)
	w.putBits(uint32(e.filterLevel), 6)
	w.putBits(0, 3)
	w.putFlag(false)

	w.putBits(0, 2)

	e.putQuantHeader()

	w.putFlag(true)

	e.putTokenProbs()

	w.putFlag(e.useSkip)

	if e.useSkip {
		w.putBits(uint32(e.skipProb), 8)
	}
}

func (e *Encoder) putTokenProbs() {
	w := &e.hdr

	for t := range numBlockTypes {
		for b := range numBands {
			for c := range numCtx {
				for p := range numProbas {
					fresh := e.probaNew[slotIndex(t, bandFirst[b], c)+p]

					if fresh == 0 {
						w.putBit(0, coeffUpdateProbs[t][b][c][p])

						continue
					}

					w.putBit(1, coeffUpdateProbs[t][b][c][p])
					w.putBits(uint32(fresh), 8)
				}
			}
		}
	}
}

func (e *Encoder) skipProbability() {
	skips := 0

	for _, m := range e.info {
		if m.skip {
			skips++
		}
	}

	total := len(e.info)

	e.useSkip = skips != 0
	e.skipProb = uint8((total - skips) * 255 / total)
}

// Release drops the encoder's reference to the source picture and its output
// buffer, so that a pooled encoder does not pin them. The reference frames and
// the working buffers are kept for the next encode.
func (e *Encoder) Release() {
	e.src = nil
	e.out = e.out[:0]
}

// Encode writes src as a key frame. Every reference buffer is refreshed, so the
// frame stands alone and any following inter frame predicts from it.
func (e *Encoder) Encode(src *Picture, o EncodeOptions) ([]byte, error) {
	return e.encodeFrame(src, o, true, false)
}

// EncodeStill writes the same key frame as Encode without retaining a
// reconstructed picture. A subsequent EncodeInter requires a new Encode.
func (e *Encoder) EncodeStill(src *Picture, o EncodeOptions) ([]byte, error) {
	return e.encodeFrame(src, o, true, true)
}

// EncodeInter writes src as an inter frame predicted from the frame last
// encoded. It fails with [ErrInvalid] before any key frame, or if src does not
// have the dimensions of that key frame.
func (e *Encoder) EncodeInter(src *Picture, o EncodeOptions) ([]byte, error) {
	return e.encodeFrame(src, o, false, false)
}

func (e *Encoder) encodeFrame(src *Picture, o EncodeOptions, key, still bool) ([]byte, error) {
	if src.Width <= 0 || src.Height <= 0 || src.Width >= maxDimension || src.Height >= maxDimension {
		return nil, ErrInvalid
	}

	if !key && (e.rec.allocW != src.Width || e.rec.allocH != src.Height) {
		return nil, ErrInvalid
	}

	e.src = src
	e.mbW = (src.Width + 15) / 16
	e.mbH = (src.Height + 15) / 16
	e.keyFrame = key

	if key && !still {
		e.rec.lastIdx, e.rec.goldenIdx, e.rec.altIdx = 0, 0, 0
		e.rec.ensureBuffers()
		clear(e.rec.refCnt)
		e.rec.refCnt[0] = 1
	}

	e.setup(o)
	e.allocFrame(still)

	if e.keyFrame {
		e.rec.resetEntropy()
		e.proba.reset()
	}

	e.costs.build(&e.proba)
	saved := e.proba.bands

	var header []byte

	for {
		e.alloc()
		e.proba.bands = saved
		e.tokens.reset()

		e.encodeRows()

		e.updateProbas()
		e.skipProbability()
		e.interProbability()

		e.hdr.init(e.hdr.buf)

		if e.keyFrame {
			e.putHeader()
			e.putModes()
		} else {
			e.putInterHeader()
			e.putInterModes()
		}

		header = e.hdr.finish()

		if len(header) < e.p0Limit {
			break
		}

		if e.i4Modes == 0 {
			// A large map alone can push partition zero over its limit.
			if e.rec.seg.enabled {
				e.useBaseQuant()
				if !still {
					e.rec.precomputeFilterStrengths()
				}
				continue
			}

			return nil, ErrUnsupported
		}

		e.i4HeaderBits = min(e.i4HeaderBits>>1, 2048*(e.p0Limit*7/8)/(e.mbW*e.mbH))
		if e.i4HeaderBits < minI4HeaderBits {
			e.i4Modes = 0
		}
	}

	// Reserve roughly one bit per decision. The arithmetic coder can
	// still grow the buffer if the model underestimates the bit rate.
	size := 0
	for _, row := range e.rowToks {
		for _, page := range row {
			size += (len(page) + 7) / 8
		}
	}
	if cap(e.tok.buf) < size {
		e.tok.buf = make([]byte, 0, size)
	}
	e.tok.init(e.tok.buf)
	e.replayTokens()

	tokens := e.tok.finish()

	tag := uint32(1<<4 | len(header)<<5)
	if !e.keyFrame {
		tag |= 1
	}

	if !still {
		e.rec.frames[e.rec.newIdx].extend(e.mbW, e.mbH)
		e.rec.refreshGolden = true
		e.rec.refreshAlt = true
		e.rec.refreshLast = true
		e.rec.copyGolden = 0
		e.rec.copyAlt = 0
		e.rec.rotateBuffers()
	}

	if n := 10 + len(header) + len(tokens); cap(e.out) < n {
		e.out = make([]byte, 0, n)
	}
	out := e.out[:0]

	out = append(out, byte(tag), byte(tag>>8), byte(tag>>16))

	if e.keyFrame {
		out = append(out, startCode[0], startCode[1], startCode[2])
		out = append(out, byte(src.Width), byte(src.Width>>8), byte(src.Height), byte(src.Height>>8))
	}

	out = append(out, header...)
	out = append(out, tokens...)

	e.out = out

	return out, nil
}

type mbLevels struct {
	levels [y2Block + 1][16]int16
	nz     [y2Block + 1]int
}
