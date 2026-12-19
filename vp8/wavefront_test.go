package vp8

import (
	"bytes"
	"math/rand/v2"
	"testing"
)

func TestWavefrontWorkers(t *testing.T) {
	for _, tt := range []struct{ w, h, threads, want int }{
		{1, 512, 8, 1}, {2, 256, 8, 1}, {4, 128, 8, 1},
		{8, 16, 8, 2}, {32, 4, 8, 4}, {48, 32, 3, 3},
		{48, 32, 1, 1}, {48, 2, 8, 1}, {8, 15, 8, 1},
	} {
		e := Encoder{mbW: tt.w, mbH: tt.h, threads: tt.threads, keyFrame: true}
		if n := e.wavefrontWorkers(); n != tt.want {
			t.Errorf("%+v: got %d workers", tt, n)
		}
		e.keyFrame = false
		if n := e.wavefrontWorkers(); n != 1 {
			t.Errorf("inter frame uses %d wavefront workers", n)
		}
	}
}

func TestWavefrontReuse(t *testing.T) {
	// Switch between row counts, worker counts, partial macroblocks and
	// serial fallback. Check that an inter frame sees the same reference.
	var serial, parallel Encoder
	var dec Decoder
	rng := rand.New(rand.NewPCG(11, 52))
	for _, tt := range []struct{ width, height, threads, quality, method int }{
		{513, 259, 8, 75, 4}, {16, 2048, 8, 75, 4}, {257, 193, 3, 99, 6},
		{127, 255, 2, 1, 0}, {641, 65, 5, 100, 3}, {193, 181, 3, 80, 5},
	} {
		src := testPicture(tt.width, tt.height)
		for _, plane := range [][]byte{src.Y, src.U, src.V} {
			for i := range plane {
				plane[i] = uint8(rng.Uint32())
			}
		}
		for frame := range 2 {
			a, b := serial.Encode, parallel.Encode
			if frame == 1 {
				a, b = serial.EncodeInter, parallel.EncodeInter
				src.Y[0] ^= 0xff
			}
			o := EncodeOptions{Quality: tt.quality, Method: tt.method, Threads: 1}
			want, err := a(src, o)
			if err != nil {
				t.Fatal(err)
			}
			o.Threads = tt.threads
			got, err := b(src, o)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("%+v frame %d: parallel output differs", tt, frame)
			}
			pic, err := dec.DecodeFrame(got)
			if err != nil {
				t.Fatal(err)
			}
			if pictureSum(pic) != pictureSum(&parallel.rec.frames[parallel.rec.lastIdx].pic) {
				t.Fatalf("%+v frame %d: reconstruction differs", tt, frame)
			}
		}
	}
}
