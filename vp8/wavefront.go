package vp8

import (
	"sync"
	"sync/atomic"
)

const wfMinMBs = 128

// Each row must trail the preceding row by two macroblocks. Leave
// enough independent work between workers to amortize synchronization.
func (e *Encoder) wavefrontWorkers() int {
	if !e.keyFrame || e.mbH < pipeMinRows || e.mbW*e.mbH < wfMinMBs {
		return 1
	}
	return max(1, min(e.workers(), e.mbH, e.mbW/4))
}

type rowProgress struct {
	done atomic.Int32
	want atomic.Int32
	wake chan struct{}
	_    [112]byte // Keep neighboring rows on separate cache lines.
}

// Each row has exactly one consumer. If the producer claimed our wakeup
// before the second check, consume its notification even if already done.
func (p *rowProgress) wait(need int32) {
	for spin := 0; spin < 128; spin++ {
		if p.done.Load() >= need {
			return
		}
	}

	p.want.Store(need)
	if p.done.Load() >= need && p.want.CompareAndSwap(need, 0) {
		return
	}
	<-p.wake
}

func (p *rowProgress) publish(done int32) {
	p.done.Store(done)
	if want := p.want.Load(); want > 0 && done >= want && p.want.CompareAndSwap(want, 0) {
		p.wake <- struct{}{}
	}
}

type wfWorker struct {
	mbEncoder
	pixels mbPixels
}

type wfState struct {
	workers []wfWorker
	done    []rowProgress
	rowToks [][]uint16
	fInfo   []uint8
	wg      sync.WaitGroup
}

func (e *Encoder) prepareWavefront(n int) *wfState {
	if e.wf == nil {
		e.wf = &wfState{}
	}
	wf := e.wf
	if cap(wf.workers) < n {
		wf.workers = make([]wfWorker, n)
	}
	wf.workers = wf.workers[:n]

	if cap(wf.done) < e.mbH {
		wf.done = make([]rowProgress, e.mbH)
		wf.rowToks = make([][]uint16, e.mbH)
	}
	wf.done = wf.done[:e.mbH]
	wf.rowToks = wf.rowToks[:e.mbH]
	for i := range wf.done {
		wf.done[i].done.Store(0)
		if wf.done[i].wake == nil {
			wf.done[i].wake = make(chan struct{}, 1)
		}
	}

	if e.rec.filterType > 0 {
		nMB := e.mbW * e.mbH
		if cap(wf.fInfo) < nMB {
			wf.fInfo = make([]uint8, nMB)
		}
		wf.fInfo = wf.fInfo[:nMB]
	}
	return wf
}

func (e *Encoder) encodeRowsWavefront(n int) {
	wf := e.prepareWavefront(n)
	wf.wg.Add(n - 1)
	wf.run(e, 0)
	wf.wg.Wait()

	for i := range wf.workers {
		for slot, count := range wf.workers[i].tokens.count {
			e.tokens.count[slot][0] += count[0]
			e.tokens.count[slot][1] += count[1]
		}
	}
	e.useRowToks = true

	if e.rec.filterType > 0 {
		for y := range e.mbH {
			e.rec.filterRow(wf.fInfo[y*e.mbW:(y+1)*e.mbW], y)
		}
	}
	e.rec.frames[e.rec.newIdx].extend(e.mbW, e.mbH)
}

func (wf *wfState) run(e *Encoder, id int) {
	if id != 0 {
		defer wf.wg.Done()
	}

	w := &wf.workers[id]
	w.frame, w.row = e, &w.pixels
	w.segmentQuant = &e.quants[0]
	w.pixels.mbW, w.pixels.mbH = e.mbW, e.mbH
	w.pixels.pic = e.rec.pic
	w.pixels.topSamples = e.rec.topSamples
	w.tokens.reset()

	for y := id; y < e.mbH; y += len(wf.workers) {
		w.startRow(y)
		w.writeLeftCtx = mbCtx{}
		w.tokens.buf = wf.rowToks[y][:0]

		for x := range e.mbW {
			// Once the preceding row has published x+1 it no longer
			// reads column x. Reuse its pixels, modes and coefficient
			// contexts in place, just as for a serial scanline.
			if y > 0 {
				wf.done[y-1].wait(int32(min(x+2, e.mbW)))
			}
			w.codeMB(x, y, &w.lv, true)
			if e.rec.filterType > 0 {
				wf.fInfo[y*e.mbW+x] = w.pixels.mb.filterFlags()
			}
			wf.done[y].publish(int32(x + 1))
			if y == id && x == 1 && id+1 < len(wf.workers) {
				go wf.run(e, id+1)
			}
		}
		wf.rowToks[y] = w.tokens.buf
	}

	// Inactive workers must not retain old frame or token buffers.
	w.tokens.buf = nil
	w.pixels.pic = Picture{}
	w.pixels.topSamples = nil
}
