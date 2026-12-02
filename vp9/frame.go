package vp9

import (
	"sync"
	"sync/atomic"
	"unsafe"
)

type mvRef struct {
	mv  [2]mv
	ref [2]int8
}

type frameBuf struct {
	refs       atomic.Int32
	pool       *framePool
	accel      Accelerator
	surface    any
	w, h       int
	bitDepth   int
	ssX, ssY   int
	colorSpace int
	fullRange  bool
	renderW    int
	renderH    int
	stride     [3]int
	pw, ph     [3]int
	p8         [3][]uint8
	p16        [3][]uint16
	mvs        []mvRef
}

func (fb *frameBuf) ref() {
	fb.refs.Add(1)
}

func (fb *frameBuf) unref() {
	switch n := fb.refs.Add(-1); {
	case n == 0 && fb.accel != nil:
		if fb.surface != nil {
			fb.accel.FreeSurface(fb.surface)
			fb.surface = nil
		}
	case n == 0:
		fb.pool.put(fb)
	case n < 0:
		panic("vp9: picture released more times than it was held")
	}
}

func (fb *frameBuf) planeSize(i int) (int, int) {
	if i == 0 {
		return fb.w, fb.h
	}

	return (fb.w + fb.ssX) >> fb.ssX, (fb.h + fb.ssY) >> fb.ssY
}

func (fb *frameBuf) picture() *Picture {
	fb.ref()
	p := &Picture{
		Width:        fb.w,
		Height:       fb.h,
		BitDepth:     fb.bitDepth,
		RenderWidth:  fb.renderW,
		RenderHeight: fb.renderH,
		ColorSpace:   fb.colorSpace,
		FullRange:    fb.fullRange,
		fb:           fb,
	}
	switch {
	case fb.ssX == 1 && fb.ssY == 1:
		p.Layout = 420
	case fb.ssX == 1:
		p.Layout = 422
	case fb.ssY == 1:
		p.Layout = 440
	default:
		p.Layout = 444
	}
	if fb.accel != nil {
		p.Surface = fb.surface

		return p
	}
	for i := range 3 {
		w, h := fb.planeSize(i)
		n := (h-1)*fb.stride[i] + w
		if fb.bitDepth == 8 {
			p.Data[i] = fb.p8[i][:n:n]
			p.Stride[i] = fb.stride[i]
		} else {
			s := fb.p16[i][:n:n]
			p.Data[i] = unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(s))), 2*n)
			p.Stride[i] = 2 * fb.stride[i]
		}
	}

	return p
}

type framePool struct {
	mu   sync.Mutex
	free []*frameBuf
}

func (p *framePool) get(w, h int, cc colorConfig, miCols, miRows int) *frameBuf {
	aw := (w + 63) &^ 63
	ah := (h + 63) &^ 63
	p.mu.Lock()
	var fb *frameBuf
	for i, f := range p.free {
		if f.pw[0] == aw && f.ph[0] == ah && f.bitDepth == cc.bitDepth && f.ssX == cc.ssX && f.ssY == cc.ssY {
			fb = f
			p.free[i] = p.free[len(p.free)-1]
			p.free = p.free[:len(p.free)-1]

			break
		}
	}
	p.mu.Unlock()
	if fb == nil {
		fb = &frameBuf{pool: p, bitDepth: cc.bitDepth, ssX: cc.ssX, ssY: cc.ssY}
		for i := range 3 {
			pw, ph := aw, ah
			if i > 0 {
				pw >>= cc.ssX
				ph >>= cc.ssY
			}
			fb.pw[i], fb.ph[i] = pw, ph
			fb.stride[i] = pw
			if cc.bitDepth == 8 {
				fb.p8[i] = make([]uint8, pw*ph)
			} else {
				fb.p16[i] = make([]uint16, pw*ph)
			}
		}
	}
	fb.w, fb.h = w, h
	if n := miCols * miRows; cap(fb.mvs) >= n {
		fb.mvs = fb.mvs[:n]
	} else {
		fb.mvs = make([]mvRef, n)
	}
	fb.refs.Store(1)

	return fb
}

func (p *framePool) put(fb *frameBuf) {
	p.mu.Lock()
	keep := p.free[:0]
	for _, f := range p.free {
		if f.pw == fb.pw && f.ph == fb.ph && f.bitDepth == fb.bitDepth {
			keep = append(keep, f)
		}
	}
	clear(p.free[len(keep):])
	p.free = keep
	if len(p.free) < 4 {
		p.free = append(p.free, fb)
	}
	p.mu.Unlock()
}
