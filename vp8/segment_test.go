package vp8

import (
	"bytes"
	"testing"
)

func TestSegmentQuantization(t *testing.T) {
	// Four stripes with increasing contrast, including partial edge blocks.
	src := testPicture(255, 253)
	for y := range src.Height {
		for x := range src.Width {
			amplitude := [4]int{0, 18, 36, 80}[x/64]
			src.Y[y*src.YStride+x] = byte(96 + ((x+y)&1)*amplitude)
		}
	}

	var e, parallel Encoder
	var d Decoder
	for _, method := range []int{0, 4, 6} {
		o := EncodeOptions{Quality: 75, Method: method, Threads: 1}
		frame, err := e.Encode(src, o)
		if err != nil {
			t.Fatal(err)
		}
		o.Threads = 2
		other, err := parallel.Encode(src, o)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(frame, other) {
			t.Fatalf("method %d: parallel encoding differs", method)
		}

		check := func(frame []byte) {
			t.Helper()
			pic, err := d.DecodeFrame(frame)
			if err != nil {
				t.Fatal(err)
			}
			if d.quant.uvDC != -e.uvDCBoost || d.quant.uvAC != -e.uvACBoost || d.quant.uvDC >= 0 || d.quant.uvAC >= 0 {
				t.Fatalf("method %d: unexpected chroma deltas %+v", method, d.quant)
			}
			if pictureSum(pic) != pictureSum(&e.rec.frames[e.rec.lastIdx].pic) {
				t.Fatalf("method %d: reconstruction differs from decoder", method)
			}
		}
		check(frame)
		if !d.seg.enabled || d.seg != e.rec.seg || d.proba.segments != e.proba.segments {
			t.Fatalf("decoded segment header %+v, encoder %+v", d.seg, e.rec.seg)
		}
		for i, id := range d.segmap {
			if want := uint8((i % d.mbW) / 4); id != want {
				t.Fatalf("block %d: segment %d, want %d", i, id, want)
			}
		}
		q := d.seg.quantizer
		if !(q[0] < q[1] && q[1] < q[2] && q[2] < q[3]) {
			t.Fatalf("expected increasing quantizers, got %v", q)
		}

		inter, err := e.EncodeInter(src, o)
		if err != nil {
			t.Fatal(err)
		}
		check(inter)
		if d.seg.enabled || d.seg.updateMap {
			t.Fatal("stale segmentation on inter frame")
		}

		flat := testPicture(src.Width, src.Height)
		clear(flat.Y)
		frame, err = e.Encode(flat, o)
		if err != nil {
			t.Fatal(err)
		}
		check(frame)
		if d.seg.enabled {
			t.Fatal("uniform luma should not need a map")
		}
	}
}

func TestSegmentFallback(t *testing.T) {
	var e Encoder
	src := testPicture(256, 128)
	for y := range src.Height {
		for x := range src.Width / 2 {
			src.Y[y*src.YStride+x] = 128
		}
	}
	for _, q := range []int{0, 5, 25, 50, 75, 90, 100} {
		frame, err := e.Encode(src, EncodeOptions{Quality: q, Method: 4})
		if err != nil {
			t.Fatal(err)
		}
		var d Decoder
		pic, err := d.DecodeFrame(frame)
		if err != nil {
			t.Fatal(err)
		}
		if d.seg.enabled != (q != 0 && q != 100) {
			t.Fatalf("quality %d: segmentation %v", q, d.seg.enabled)
		}
		if pictureSum(pic) != pictureSum(&e.rec.frames[e.rec.lastIdx].pic) {
			t.Fatalf("quality %d: reconstruction differs", q)
		}
	}
}

func TestSegmentPartitionLimit(t *testing.T) {
	src := testPicture(256, 256)
	for y := range src.Height {
		for x := range src.Width {
			src.Y[y*src.YStride+x] = byte(96 + ((x+y)&1)*((x/16)%4)*4)
		}
	}
	var e Encoder
	o := EncodeOptions{Quality: 75}
	frame, err := e.Encode(src, o)
	if err != nil {
		t.Fatal(err)
	}
	if !e.rec.seg.enabled {
		t.Fatal("expected segmentation")
	}
	e.p0Limit = int(uint32(frame[0])|uint32(frame[1])<<8|uint32(frame[2])<<16) >> 5
	frame, err = e.Encode(src, o)
	if err != nil {
		t.Fatal(err)
	}
	var d Decoder
	pic, err := d.DecodeFrame(frame)
	if err != nil {
		t.Fatal(err)
	}
	if d.seg.enabled || pictureSum(pic) != pictureSum(&e.rec.frames[e.rec.lastIdx].pic) {
		t.Fatal("invalid partition limit fallback")
	}
}

func TestBlockActivity(t *testing.T) {
	// Only the top-left 8x8 is textured. Padding and the other three
	// quadrants should not influence its variance.
	src := testPicture(25, 25)
	clear(src.Y)
	for y := range 8 {
		for x := range 8 {
			v := byte(28 * ((x + y) & 1))
			src.Y[y*src.YStride+x] = v
			src.Y[(y+16)*src.YStride+x+16] = v + 100
		}
	}
	if got := blockActivity(src, 0, 0); got != 127*64/256 {
		t.Fatalf("full macroblock activity %d", got)
	}
	if got := blockActivity(src, 16, 16); got != 127*64/81 {
		t.Fatalf("partial macroblock activity %d", got)
	}
}

func TestActivityClusters(t *testing.T) {
	// The same four distinct textures should remain separable when the
	// whole distribution shifts toward the high-contrast end of the scale.
	for _, offset := range []int{0, 140} {
		var hist [256]int
		for i := range numSegments {
			hist[offset+32*i] = 3
			hist[offset+32*i+4] = 1
		}
		centers, lookup := clusterActivity(&hist, offset, offset+100)
		for i, c := range centers {
			a := offset + 32*i
			if c != a+1 || lookup[a] != uint8(i) || lookup[a+4] != uint8(i) {
				t.Fatalf("offset %d, cluster %d: centers %v, assignments %d, %d", offset, i, centers, lookup[a], lookup[a+4])
			}
		}
	}
}
