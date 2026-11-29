package vp8

import "github.com/gen2brain/vpx/internal/boolcoder"

type boolDec struct {
	boolcoder.Decoder
}

func (d *boolDec) getSignedBits(n int) int {
	v := int(d.Literal(n))

	if d.Flag() {
		return -v
	}

	return v
}

func (d *boolDec) flagged(n int) int {
	if !d.Flag() {
		return 0
	}

	return d.getSignedBits(n)
}
