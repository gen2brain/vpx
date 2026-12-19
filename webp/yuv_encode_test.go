package webp

import (
	"bytes"
	"image"
	"testing"
)

func TestDownsampleARGB(t *testing.T) {
	// WebPPictureImportRGBA in libwebp 1.6.0, including replicated edges
	// and a mix of fully transparent and partially covered samples.
	pixels := []uint32{
		0xffff0000, 0xff00ff00, 0xff0000ff,
		0xff000000, 0xffffffff, 0xff553311,
		0x40ff00ff, 0x8000ffff, 0x00ffff00,
	}
	p := image.NewYCbCr(image.Rect(0, 0, 3, 3), image.YCbCrSubsampleRatio420)
	downsampleARGB(pixels, p)
	if !bytes.Equal(p.Y, []byte{82, 145, 41, 16, 235, 65, 107, 170, 210}) ||
		!bytes.Equal(p.Cb, []byte{101, 170, 186, 16}) ||
		!bytes.Equal(p.Cr, []byte{132, 127, 81, 146}) {
		t.Fatalf("unexpected planes Y=%v Cb=%v Cr=%v", p.Y, p.Cb, p.Cr)
	}

	p = image.NewYCbCr(image.Rect(0, 0, 2, 2), image.YCbCrSubsampleRatio420)
	downsampleARGB([]uint32{0xffff0000, 0x0000ff00, 0x000000ff, 0x00ffffff}, p)
	if p.Cb[0] != 90 || p.Cr[0] != 240 {
		t.Fatalf("transparent neighbors changed red to Cb=%d Cr=%d", p.Cb[0], p.Cr[0])
	}
}

func TestJPEGRange(t *testing.T) {
	parent := image.NewYCbCr(image.Rect(0, 0, 12, 10), image.YCbCrSubsampleRatio420)
	src := parent.SubImage(image.Rect(2, 2, 7, 5)).(*image.YCbCr)
	copy(src.Y[2*src.YStride:], []byte{0, 128, 255})
	copy(src.Cb, []byte{127, 128, 129})
	copy(src.Cb[src.CStride:], []byte{0, 128, 255})
	copy(src.Cr[src.CStride:], []byte{255, 128, 0})

	var e encoder
	p, _, _ := e.yuvPlanes(src)
	if !bytes.Equal(p.Y[2*p.YStride:][:3], []byte{16, 126, 235}) ||
		!bytes.Equal(p.U[:3], []byte{127, 128, 129}) ||
		!bytes.Equal(p.U[p.UVStride:][:3], []byte{16, 128, 240}) ||
		!bytes.Equal(p.V[p.UVStride:][:3], []byte{240, 128, 16}) {
		t.Fatalf("unexpected planes Y=%v Cb=%v Cr=%v", p.Y, p.U, p.V)
	}

	native := &image.NYCbCrA{YCbCr: *src, A: make([]byte, 15), AStride: 5}
	p, a, stride := e.yuvPlanes(native)
	if &p.Y[0] != &src.Y[0] || &p.U[0] != &src.Cb[0] || &p.V[0] != &src.Cr[0] ||
		&a[0] != &native.A[0] || stride != native.AStride {
		t.Fatal("native WebP planes should be reused directly")
	}
}

func TestAlphaPredictorChoice(t *testing.T) {
	const width, height = 129, 65
	var e losslessEncoder
	o := EncodeOptions{Quality: 75, Method: 4}
	for _, levels := range []int{256, 17, 2, 256} {
		pixels := make([]uint32, width*height)
		want := make([]byte, len(pixels))
		for i := range pixels {
			want[i] = byte((i%width + 2*(i/width)) % levels)
			pixels[i] = argbBlack | uint32(want[i])<<8
		}
		var w lbitWriter
		w.init(nil)
		w.write(alphaLossless, 8)
		// Compare against forced palette encoding, independent of the
		// lossless image encoder's choice of transforms.
		e.method, e.optimal = o.Method, true
		e.palette, _ = e.pmap.build(pixels, e.palette)
		e.encodePalette(&w, pixels, width, height, o)
		paletteSize := len(w.flush())
		chunk := e.encodeAlpha(pixels, width, height, o)
		if len(chunk) > paletteSize || (levels == 256 && len(chunk) == paletteSize) {
			t.Fatalf("%d levels: encoded %d bytes, palette %d", levels, len(chunk), paletteSize)
		}
		got := make([]byte, len(want))
		if err := decodeAlpha(new(losslessDecoder), chunk, got, width, width, height, 0); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("%d levels: alpha changed", levels)
		}
	}
}

func TestOpaqueScanlineImport(t *testing.T) {
	var e, reference encoder
	for _, size := range []image.Point{{X: 63, Y: 35}, {X: 35, Y: 63}, {X: 1, Y: 1}, {X: 28, Y: 31}} {
		parent := image.NewNRGBA(image.Rect(0, 0, 81, 81))
		for i := range parent.Pix {
			parent.Pix[i] = byte(i * 17)
			if i%4 == 3 {
				parent.Pix[i] = 255
			}
		}
		start := image.Pt(3, 5)
		sub := parent.SubImage(image.Rectangle{Min: start, Max: start.Add(size)}).(*image.NRGBA)
		for _, img := range []image.Image{sub, &image.RGBA{Pix: sub.Pix, Stride: sub.Stride, Rect: sub.Rect}} {
			e.picture(size.X, size.Y)
			if !e.downsampleOpaque(img) {
				t.Fatal("opaque input fell back to full-frame conversion")
			}
			if len(e.argb) != 2*size.X {
				t.Fatal("unexpected scratch size")
			}
			want := image.NewYCbCr(e.yuv.Rect, image.YCbCrSubsampleRatio420)
			downsampleARGB(reference.toARGB(img), want)
			if !bytes.Equal(want.Y, e.yuv.Y) || !bytes.Equal(want.Cb, e.yuv.Cb) || !bytes.Equal(want.Cr, e.yuv.Cr) {
				t.Fatalf("%T %v: different planes", img, size)
			}
		}
		sub.Pix[3] = 127
		if e.downsampleOpaque(sub) {
			t.Fatal("transparent input took opaque path")
		}
	}
}
