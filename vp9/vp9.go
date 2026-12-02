/*
Package vp9 decodes the VP9 bitstream.

	d := vp9.Decoder{}

	err := d.Send(sample)
	pic, err := d.Receive()

[Decoder.Send] takes one container sample, which may be a superframe holding
several frames, and [Decoder.Receive] returns the shown pictures in order. A
[Reader] does both for an IVF file.

All four profiles decode: 8, 10 and 12 bit, 4:2:0, 4:2:2, 4:4:0 and 4:4:4.

A malformed frame gives [ErrInvalid] and a well formed one this package cannot
decode gives [ErrUnsupported]; after an error, decoding resumes at the next key
frame. Nothing panics on untrusted input, and [Decoder.FrameSizeLimit] bounds the
pixel area of each frame a header may ask to allocate. [Decoder.Flush] before a
seek forgets the references, so the next sample sent should be a key frame.
*/
package vp9

import (
	"errors"
	"math"
)

var (
	// ErrInvalid is returned for a malformed bitstream.
	ErrInvalid = errors.New("vp9: invalid bitstream")
	// ErrUnsupported is returned for a well formed bitstream this package cannot decode.
	ErrUnsupported = errors.New("vp9: unsupported feature")
)

// DefaultFrameSizeLimit bounds the pixel area a frame header may ask to allocate.
const DefaultFrameSizeLimit = min(1<<28, math.MaxInt>>6)

// Color spaces of the VP9 color_space field.
const (
	ColorSpaceUnknown = iota
	ColorSpaceBT601
	ColorSpaceBT709
	ColorSpaceSMPTE170
	ColorSpaceSMPTE240
	ColorSpaceBT2020
	ColorSpaceReserved
	ColorSpaceSRGB
)

// Picture is a decoded frame.
type Picture struct {
	// Width and Height are the decoded frame size.
	Width, Height int
	// Layout is 420, 422, 440 or 444.
	Layout int
	// BitDepth is 8, 10 or 12.
	BitDepth int
	// Data holds the planes; above 8 bits as native-endian uint16, Stride in bytes.
	Data   [3][]byte
	Stride [3]int

	// RenderWidth and RenderHeight are the intended display size.
	RenderWidth, RenderHeight int

	// ColorSpace is one of the ColorSpace constants.
	ColorSpace int
	// FullRange reports full-range samples rather than studio range.
	FullRange bool

	// Seq numbers the Send call whose sample showed the picture, from zero.
	Seq int

	// Surface is the accelerator's memory of the frame, nil without one.
	Surface any

	fb *frameBuf
}

// Release hands the picture's memory back to the decoder; reading Data after it, or releasing twice, is a mistake.
func (p *Picture) Release() {
	fb := p.fb
	p.fb = nil
	p.Data = [3][]byte{}
	if fb != nil {
		fb.unref()
	}
}
