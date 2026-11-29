package vp9

type bitReader struct {
	buf []byte
	pos int
}

func (r *bitReader) bit() int {
	i := r.pos >> 3
	b := 0
	if i < len(r.buf) {
		b = int(r.buf[i]>>(7-uint(r.pos&7))) & 1
	}
	r.pos++

	return b
}

func (r *bitReader) flag() bool {
	return r.bit() != 0
}

func (r *bitReader) f(n int) int {
	v := 0
	for range n {
		v = v<<1 | r.bit()
	}

	return v
}

func (r *bitReader) s(n int) int {
	v := r.f(n)
	if r.flag() {
		return -v
	}

	return v
}

func (r *bitReader) bytes() int {
	return (r.pos + 7) >> 3
}

func (r *bitReader) overrun() bool {
	return r.pos > len(r.buf)*8
}

const (
	keyFrame = iota
	interFrame
)

const (
	filterEightTap = iota
	filterEightTapSmooth
	filterEightTapSharp
	filterBilinear
	filterSwitchable
)

var literalToFilter = [4]uint8{filterEightTapSmooth, filterEightTap, filterEightTapSharp, filterBilinear}

const (
	segLvlAltQ = iota
	segLvlAltLF
	segLvlRefFrame
	segLvlSkip
	segLvlMax
)

const maxSegments = 8

var segFeatureBits = [segLvlMax]int{8, 6, 2, 0}
var segFeatureSigned = [segLvlMax]bool{true, true, false, false}
var segFeatureMax = [segLvlMax]int{255, 63, 3, 0}

type segmentation struct {
	enabled        bool
	updateMap      bool
	temporalUpdate bool
	updateData     bool
	absDelta       bool
	treeProbs      [7]uint8
	predProbs      [3]uint8
	featureMask    [maxSegments]uint8
	featureData    [maxSegments][segLvlMax]int16
}

func (s *segmentation) active(seg, lvl int) bool {
	return s.enabled && s.featureMask[seg]&(1<<lvl) != 0
}

func (s *segmentation) clearFeatures() {
	s.featureMask = [maxSegments]uint8{}
	s.featureData = [maxSegments][segLvlMax]int16{}
}

type loopFilter struct {
	level        int
	sharpness    int
	deltaEnabled bool
	deltaUpdate  bool
	refDeltas    [4]int8
	modeDeltas   [2]int8
}

func (lf *loopFilter) setDefaultDeltas() {
	lf.refDeltas = [4]int8{1, 0, -1, -1}
	lf.modeDeltas = [2]int8{0, 0}
}

type colorConfig struct {
	bitDepth   int
	colorSpace int
	fullRange  bool
	ssX, ssY   int
}

type frameHeader struct {
	profile           int
	showExisting      bool
	showExistingIdx   int
	frameType         int
	showFrame         bool
	errorResilient    bool
	intraOnly         bool
	resetContext      int
	refreshFlags      int
	refIdx            [3]int
	signBias          [4]bool
	width, height     int
	renderW, renderH  int
	sizeFromRef       int
	allowHP           bool
	interpFilter      int
	refreshContext    bool
	parallelMode      bool
	contextIdx        int
	baseQ             int
	deltaQYDC         int
	deltaQUVDC        int
	deltaQUVAC        int
	lossless          bool
	tileColsLog2      int
	tileRowsLog2      int
	compressedSize    int
	uncompressedBytes int
}

func (h *frameHeader) intra() bool {
	return h.frameType == keyFrame || h.intraOnly
}

func tileColsLog2Range(miCols int) (lo, hi int) {
	sb64 := (miCols + 7) >> 3
	for 64<<lo < sb64 {
		lo++
	}
	hi = 1
	for sb64>>hi >= 4 {
		hi++
	}

	return lo, hi - 1
}

func readColorConfig(r *bitReader, profile int, cc *colorConfig) error {
	cc.bitDepth = 8
	if profile >= 2 {
		cc.bitDepth = 10
		if r.flag() {
			cc.bitDepth = 12
		}
	}
	cc.colorSpace = r.f(3)
	if cc.colorSpace != ColorSpaceSRGB {
		cc.fullRange = r.flag()
		cc.ssX, cc.ssY = 1, 1
		if profile == 1 || profile == 3 {
			cc.ssX, cc.ssY = r.bit(), r.bit()
			if cc.ssX == 1 && cc.ssY == 1 {
				return ErrInvalid
			}
			if r.flag() {
				return ErrInvalid
			}
		}

		return nil
	}
	cc.fullRange = true
	if profile != 1 && profile != 3 {
		return ErrInvalid
	}
	cc.ssX, cc.ssY = 0, 0
	if r.flag() {
		return ErrInvalid
	}

	return nil
}

func readSyncCode(r *bitReader) bool {
	return r.f(8) == 0x49 && r.f(8) == 0x83 && r.f(8) == 0x42
}

func readFrameSize(r *bitReader) (int, int) {
	w := r.f(16) + 1
	h := r.f(16) + 1

	return w, h
}

func readDeltaQ(r *bitReader) int {
	if r.flag() {
		return r.s(4)
	}

	return 0
}

func readLoopFilter(r *bitReader, lf *loopFilter) {
	lf.level = r.f(6)
	lf.sharpness = r.f(3)
	lf.deltaUpdate = false
	lf.deltaEnabled = r.flag()
	if !lf.deltaEnabled {
		return
	}
	lf.deltaUpdate = r.flag()
	if !lf.deltaUpdate {
		return
	}
	for i := range lf.refDeltas {
		if r.flag() {
			lf.refDeltas[i] = int8(r.s(6))
		}
	}
	for i := range lf.modeDeltas {
		if r.flag() {
			lf.modeDeltas[i] = int8(r.s(6))
		}
	}
}

func readProbOrMax(r *bitReader) uint8 {
	if r.flag() {
		return uint8(r.f(8))
	}

	return 255
}

func readSegmentation(r *bitReader, s *segmentation) {
	s.updateMap = false
	s.updateData = false
	s.enabled = r.flag()
	if !s.enabled {
		return
	}
	s.updateMap = r.flag()
	if s.updateMap {
		for i := range s.treeProbs {
			s.treeProbs[i] = readProbOrMax(r)
		}
		s.temporalUpdate = r.flag()
		for i := range s.predProbs {
			s.predProbs[i] = 255
			if s.temporalUpdate {
				s.predProbs[i] = readProbOrMax(r)
			}
		}
	}
	s.updateData = r.flag()
	if !s.updateData {
		return
	}
	s.absDelta = r.flag()
	s.clearFeatures()
	for i := range maxSegments {
		for j := range segLvlMax {
			if !r.flag() {
				continue
			}
			s.featureMask[i] |= 1 << j
			v := min(r.f(segFeatureBits[j]), segFeatureMax[j])
			if segFeatureSigned[j] && r.flag() {
				v = -v
			}
			s.featureData[i][j] = int16(v)
		}
	}
}
