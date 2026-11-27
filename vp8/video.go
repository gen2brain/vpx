package vp8

import (
	"errors"
	"runtime"
	"sync"
)

// Video decodes a VP8 stream with several frames in flight.
type Video struct {
	// Threads bounds the frames decoded at once: zero is GOMAXPROCS, one is serial.
	Threads int

	// FrameSizeLimit is as for [Decoder].
	FrameSizeLimit int

	d      Decoder
	mu     sync.Mutex
	gen    int
	queue  []*videoJob
	free   []*videoWorker
	parse  *progress
	broken bool
	out    []*Frame
	seq    int
}

// Frame is a decoded frame, valid until Release.
type Frame struct {
	Picture

	// Seq numbers the frame among those given to Decode, from zero.
	Seq int

	v   *Video
	idx int
	gen int
}

// Release hands the frame's buffer back to the decoder; releasing twice does nothing.
func (f *Frame) Release() {
	if f.v == nil {
		return
	}

	f.v.mu.Lock()

	if f.gen == f.v.gen {
		f.v.d.refCnt[f.idx]--
	}

	f.v.mu.Unlock()

	f.v = nil
}

type videoWorker struct {
	d    Decoder
	data []byte
}

type videoJob struct {
	w     *videoWorker
	done  chan struct{}
	err   error
	key   bool
	frame *Frame
	refs  [4]int
	gen   int
}

func (v *Video) workers() int {
	n := v.Threads
	if n == 0 {
		n = runtime.GOMAXPROCS(0)
	}

	return max(n, 1)
}

func (v *Video) takeWorker() *videoWorker {
	if n := len(v.free); n > 0 {
		w := v.free[n-1]
		v.free = v.free[:n-1]

		return w
	}

	return &videoWorker{}
}

// Decode queues one frame and returns the complete frames in order, with the errors of failed ones.
func (v *Video) Decode(data []byte) ([]*Frame, error) {
	v.out = v.out[:0]

	err := v.collect(len(v.queue) >= v.workers())

	if h, herr := ParseFrameHeader(data); herr == nil && h.KeyFrame && (h.Width != v.d.width || h.Height != v.d.height) {
		for len(v.queue) > 0 {
			err = errors.Join(err, v.collect(true))
		}

		v.mu.Lock()
		v.gen++
		v.d.frames, v.d.refCnt = nil, nil
		v.d.allocW, v.d.allocH = 0, 0
		v.parse = nil
		v.mu.Unlock()
	}

	seq := v.seq
	v.seq++

	w := v.takeWorker()
	w.data = append(w.data[:0], data...)

	v.d.FrameSizeLimit = v.FrameSizeLimit

	if herr := v.d.parseHeader(w.data); herr != nil {
		v.free = append(v.free, w)

		return v.out, errors.Join(err, herr)
	}

	v.mu.Lock()

	v.d.alloc()

	d := &v.d

	d.newIdx = d.freeBuffer()
	d.refCnt[d.newIdx] = 1

	f := &d.frames[d.newIdx]
	f.alloc(d.mbW, d.mbH, d.hdr.Width, d.hdr.Height)
	f.prog = newProgress()

	d.pic = f.pic

	j := &videoJob{w: w, done: make(chan struct{}), key: d.hdr.KeyFrame, gen: v.gen}
	j.refs = [4]int{d.lastIdx, d.goldenIdx, d.altIdx, d.newIdx}

	for _, r := range j.refs {
		d.refCnt[r]++
	}

	v.prepare(w)

	if !d.refreshProbs {
		d.restoreEntropy(d.saved)
	}

	d.rotateBuffers()
	d.ready = true

	if d.hdr.Show {
		d.refCnt[d.newIdx]++
		j.frame = &Frame{Picture: f.pic, Seq: seq, v: v, idx: d.newIdx, gen: v.gen}
	}

	v.mu.Unlock()

	v.queue = append(v.queue, j)

	go func() {
		defer close(j.done)

		j.err = w.d.decodeFrame()

		if w.d.prevParse != nil {
			w.d.prevParse.wait(w.d.mbH)
		}

		w.d.frames[w.d.newIdx].prog.set(progressDone)
		w.d.parsed.set(progressDone)
	}()

	return v.out, errors.Join(err, v.collect(false))
}

func (v *Video) prepare(w *videoWorker) {
	wd := &w.d

	modes := wd.modes
	mbCtx, intraT, top, fInfo, pipe := wd.mbCtx, wd.intraT, wd.topSamples, wd.fInfoRow, wd.pipe

	*wd = v.d

	wd.modes = modes
	wd.mbCtx, wd.intraT, wd.topSamples, wd.fInfoRow, wd.pipe = mbCtx, intraT, top, fInfo, pipe

	for t := range numBlockTypes {
		for b := range 17 {
			wd.proba.bandsPtr[t][b] = &wd.proba.bands[t][coeffBands[b]]
		}
	}

	n := (wd.mbW + 1) * (wd.mbH + 1)
	if len(wd.modes) != n {
		wd.modes = make([]modeInfo, n)
	}

	wd.segmap = v.d.segmap
	wd.allocRows()

	wd.waitRefs = true
	wd.prevParse = v.parse
	wd.parsed = newProgress()
	wd.extended = 0

	v.parse = wd.parsed
}

func (v *Video) collect(wait bool) error {
	var errs []error

	for len(v.queue) > 0 {
		j := v.queue[0]

		if wait {
			<-j.done
		} else {
			select {
			case <-j.done:
			default:
				return errors.Join(errs...)
			}
		}

		v.queue = v.queue[1:]

		v.mu.Lock()

		if j.gen == v.gen {
			for _, r := range j.refs {
				v.d.refCnt[r]--
			}
		}

		v.mu.Unlock()

		v.free = append(v.free, j.w)

		err := j.err
		if err == nil && v.broken && !j.key {
			err = ErrInvalid
		}

		if err != nil {
			v.broken = true

			if j.frame != nil {
				j.frame.Release()
			}

			errs = append(errs, err)

			continue
		}

		if j.key {
			v.broken = false
		}

		if j.frame != nil {
			v.out = append(v.out, j.frame)
		}

		if wait && len(v.queue) < v.workers() {
			wait = false
		}
	}

	return errors.Join(errs...)
}

// Flush waits for the frames in flight and returns them.
func (v *Video) Flush() ([]*Frame, error) {
	v.out = v.out[:0]

	var errs []error

	for len(v.queue) > 0 {
		errs = append(errs, v.collect(true))
	}

	return v.out, errors.Join(errs...)
}
