package vp9

// Accelerator decodes frames in place of the decoder.
type Accelerator interface {
	// NewSurface returns the memory for a frame of the given format.
	NewSurface(f AccelFormat) (any, error)
	// FreeSurface takes back a surface nothing needs any more. It may be called from any goroutine.
	FreeSurface(surface any)
	// Decode decodes one frame into its surface.
	Decode(f *AccelFrame) error
}

// AccelFormat is the format of a frame.
type AccelFormat struct {
	Width, Height              int
	BitDepth                   int
	SubsamplingX, SubsamplingY int
}

// AccelFrame describes a frame to decode.
type AccelFrame struct {
	Surface any
	// Refs are the surfaces of the eight reference slots, nil for an empty one.
	Refs [8]any
	// Data is the frame as in the stream.
	Data   []byte
	Params AccelParams
}

// AccelParams are the parameters of a frame.
type AccelParams struct {
	// RefWidth and RefHeight are the sizes of the reference slots.
	RefWidth, RefHeight [8]int

	// HeaderSize is the bytes of the uncompressed header and CompressedSize those of the compressed one.
	HeaderSize, CompressedSize int

	Profile, BitDepth          int
	SubsamplingX, SubsamplingY int
	Width, Height              int

	KeyFrame, ShowFrame, ErrorResilient, IntraOnly    bool
	RefreshContext, ParallelMode, AllowHP, UsePrevMVs bool
	ContextIdx, ResetContext, InterpFilter            int

	RefIdx   [3]int
	SignBias [4]bool

	FilterLevel, Sharpness int
	DeltaEnabled           bool
	RefDeltas              [4]int
	ModeDeltas             [2]int

	BaseQ, DeltaQYDC, DeltaQUVDC, DeltaQUVAC int

	SegEnabled, SegUpdateMap, SegTemporal, SegAbsDelta bool
	SegTreeProbs                                       [7]uint8
	SegPredProbs                                       [3]uint8
	SegFeatureMask                                     [8]uint8
	SegFeatureData                                     [8][4]int16

	// SegQuant are the luma and chroma DC and AC dequantizers of each segment, SegFilterLevel its loop filter levels by reference and mode.
	SegQuant       [8][2][2]int
	SegFilterLevel [8][4][2]int

	TileColsLog2, TileRowsLog2 int
}

func (d *Decoder) accelFrame(data []byte, start int) (*frameBuf, error) {
	h := &d.hdr
	cur := d.cur

	if cur.surface == nil {
		s, err := d.Accel.NewSurface(AccelFormat{Width: d.width, Height: d.height, BitDepth: d.cc.bitDepth, SubsamplingX: d.cc.ssX, SubsamplingY: d.cc.ssY})
		if err != nil {
			return nil, err
		}

		cur.surface = s
	}

	f := &AccelFrame{Surface: cur.surface, Data: data}
	p := &f.Params
	*p = AccelParams{
		HeaderSize: start, CompressedSize: h.compressedSize,
		Profile: h.profile, BitDepth: d.cc.bitDepth, SubsamplingX: d.cc.ssX, SubsamplingY: d.cc.ssY,
		Width: d.width, Height: d.height,
		KeyFrame: h.frameType == keyFrame, ShowFrame: h.showFrame, ErrorResilient: h.errorResilient, IntraOnly: h.intraOnly,
		RefreshContext: h.refreshContext, ParallelMode: h.parallelMode, AllowHP: h.allowHP, UsePrevMVs: d.usePrevMVs,
		ContextIdx: h.contextIdx, ResetContext: h.resetContext, InterpFilter: h.interpFilter,
		RefIdx: h.refIdx, SignBias: h.signBias,
		FilterLevel: d.lf.level, Sharpness: d.lf.sharpness, DeltaEnabled: d.lf.deltaEnabled,
		BaseQ: h.baseQ, DeltaQYDC: h.deltaQYDC, DeltaQUVDC: h.deltaQUVDC, DeltaQUVAC: h.deltaQUVAC,
		SegEnabled: d.seg.enabled, SegUpdateMap: d.seg.updateMap, SegTemporal: d.seg.temporalUpdate, SegAbsDelta: d.seg.absDelta,
		SegTreeProbs: d.seg.treeProbs, SegPredProbs: d.seg.predProbs, SegFeatureMask: d.seg.featureMask,
		TileColsLog2: h.tileColsLog2, TileRowsLog2: h.tileRowsLog2,
	}

	for i, v := range d.lf.refDeltas {
		p.RefDeltas[i] = int(v)
	}

	for i, v := range d.lf.modeDeltas {
		p.ModeDeltas[i] = int(v)
	}

	d.loopFilterInit()

	for s := range p.SegFeatureData {
		copy(p.SegFeatureData[s][:], d.seg.featureData[s][:])

		q := s
		if !d.seg.enabled {
			q = 0
		}

		for c := range 2 {
			p.SegQuant[s][c] = [2]int{int(d.segDequant[q][c][0]), int(d.segDequant[q][c][1])}
		}

		for r := range 4 {
			p.SegFilterLevel[s][r] = [2]int{int(d.lfLevels[s][r][0]), int(d.lfLevels[s][r][1])}
		}

		p.SegFilterLevel[s][0][1] = p.SegFilterLevel[s][0][0]
	}

	for i, r := range d.refs {
		if r != nil {
			f.Refs[i], p.RefWidth[i], p.RefHeight[i] = r.surface, r.w, r.h
		}
	}

	if err := d.Accel.Decode(f); err != nil {
		return nil, err
	}

	return cur, nil
}
