package vp8

import (
	"math"
	"sync"
)

const (
	yBorder         = 32
	uvBorder        = yBorder / 2
	numFrameBuffers = 4
)

type frameBuffer struct {
	pic      Picture
	y, u, v  []byte
	yOrigin  int
	uvOrigin int
	prog     *progress
}

const progressDone = math.MaxInt

type progress struct {
	mu   sync.Mutex
	cond sync.Cond
	rows int
}

func newProgress() *progress {
	p := &progress{}
	p.cond.L = &p.mu

	return p
}

func (p *progress) wait(rows int) {
	p.mu.Lock()

	for p.rows < rows {
		p.cond.Wait()
	}

	p.mu.Unlock()
}

func (p *progress) set(rows int) {
	p.mu.Lock()

	if rows > p.rows {
		p.rows = rows
		p.cond.Broadcast()
	}

	p.mu.Unlock()
}

func (f *frameBuffer) alloc(mbW, mbH, width, height int) {
	yStride := mbW*16 + 2*yBorder
	uvStride := mbW*8 + 2*uvBorder

	if f.pic.YStride == yStride && f.pic.Height == height && f.pic.Width == width {
		return
	}

	ySize := yStride * (mbH*16 + 2*yBorder)
	uvSize := uvStride * (mbH*8 + 2*uvBorder)

	if cap(f.y) < ySize || cap(f.u) < uvSize {
		f.y = make([]byte, ySize)
		f.u = make([]byte, uvSize)
		f.v = make([]byte, uvSize)
	}

	f.y, f.u, f.v = f.y[:ySize], f.u[:uvSize], f.v[:uvSize]

	f.yOrigin = yBorder*yStride + yBorder
	f.uvOrigin = uvBorder*uvStride + uvBorder

	f.pic = Picture{
		Y: f.y[f.yOrigin:], U: f.u[f.uvOrigin:], V: f.v[f.uvOrigin:],
		YStride:  yStride,
		UVStride: uvStride,
		Width:    width,
		Height:   height,
	}
}

func extendPlane(p []byte, origin, stride, w, h, border int) {
	for y := range h {
		row := origin + y*stride

		fill(p, row-border, border, p[row])
		fill(p, row+w, border, p[row+w-1])
	}

	top := origin - border
	for y := 1; y <= border; y++ {
		copy(p[top-y*stride:top-y*stride+stride], p[top:top+stride])
	}

	bottom := origin + (h-1)*stride - border
	for y := 1; y <= border; y++ {
		copy(p[bottom+y*stride:bottom+y*stride+stride], p[bottom:bottom+stride])
	}
}

func extendSides(p []byte, origin, stride, w, from, to, border int) {
	for y := from; y < to; y++ {
		row := origin + y*stride

		fill(p, row-border, border, p[row])
		fill(p, row+w, border, p[row+w-1])
	}
}

func extendTop(p []byte, origin, stride, border int) {
	top := origin - border
	for y := 1; y <= border; y++ {
		copy(p[top-y*stride:top-y*stride+stride], p[top:top+stride])
	}
}

func extendBottom(p []byte, origin, stride, h, border int) {
	bottom := origin + (h-1)*stride - border
	for y := 1; y <= border; y++ {
		copy(p[bottom+y*stride:bottom+y*stride+stride], p[bottom:bottom+stride])
	}
}

func (f *frameBuffer) extendRows(mbW, from, to int) {
	if from >= to {
		return
	}

	extendSides(f.y, f.yOrigin, f.pic.YStride, mbW*16, from, to, yBorder)
	extendSides(f.u, f.uvOrigin, f.pic.UVStride, mbW*8, from/2, to/2, uvBorder)
	extendSides(f.v, f.uvOrigin, f.pic.UVStride, mbW*8, from/2, to/2, uvBorder)

	if from == 0 {
		extendTop(f.y, f.yOrigin, f.pic.YStride, yBorder)
		extendTop(f.u, f.uvOrigin, f.pic.UVStride, uvBorder)
		extendTop(f.v, f.uvOrigin, f.pic.UVStride, uvBorder)
	}
}

func (f *frameBuffer) extendEnd(mbH int) {
	extendBottom(f.y, f.yOrigin, f.pic.YStride, mbH*16, yBorder)
	extendBottom(f.u, f.uvOrigin, f.pic.UVStride, mbH*8, uvBorder)
	extendBottom(f.v, f.uvOrigin, f.pic.UVStride, mbH*8, uvBorder)
}

func (f *frameBuffer) extend(mbW, mbH int) {
	extendPlane(f.y, f.yOrigin, f.pic.YStride, mbW*16, mbH*16, yBorder)
	extendPlane(f.u, f.uvOrigin, f.pic.UVStride, mbW*8, mbH*8, uvBorder)
	extendPlane(f.v, f.uvOrigin, f.pic.UVStride, mbW*8, mbH*8, uvBorder)
}

func (d *Decoder) freeBuffer() int {
	for i := range d.refCnt {
		if d.refCnt[i] == 0 {
			return i
		}
	}

	d.frames = append(d.frames, frameBuffer{})
	d.refCnt = append(d.refCnt, 0)

	return len(d.frames) - 1
}

func (d *Decoder) ensureBuffers() {
	for len(d.frames) < numFrameBuffers {
		d.frames = append(d.frames, frameBuffer{})
		d.refCnt = append(d.refCnt, 0)
	}
}

func (d *Decoder) assignBuffer(slot *int, to int) {
	d.refCnt[*slot]--
	*slot = to
	d.refCnt[to]++
}

func (d *Decoder) rotateBuffers() {
	switch d.copyAlt {
	case 1:
		d.assignBuffer(&d.altIdx, d.lastIdx)
	case 2:
		d.assignBuffer(&d.altIdx, d.goldenIdx)
	}

	switch d.copyGolden {
	case 1:
		d.assignBuffer(&d.goldenIdx, d.lastIdx)
	case 2:
		d.assignBuffer(&d.goldenIdx, d.altIdx)
	}

	if d.refreshGolden {
		d.assignBuffer(&d.goldenIdx, d.newIdx)
	}

	if d.refreshAlt {
		d.assignBuffer(&d.altIdx, d.newIdx)
	}

	if d.refreshLast {
		d.assignBuffer(&d.lastIdx, d.newIdx)
	}

	d.refCnt[d.newIdx]--
}
