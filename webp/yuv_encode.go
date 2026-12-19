package webp

import (
	"image"
	"math"
)

// Match libwebp's default RGB import curve. The inverse table interpolates
// a sum of four 12-bit samples and retains two fractional bits for U and V.
var chromaLinear, chromaGamma = func() ([256]uint32, [33]int) {
	var linear [256]uint32
	var gamma [33]int
	for i := range linear {
		linear[i] = uint32(4095*math.Pow(float64(i)/255, 0.8) + 0.5)
	}
	for i := range gamma {
		gamma[i] = int(255*math.Pow(float64(i*128)/4095, 1.25) + 0.5)
	}
	return linear, gamma
}()

func chromaSum(a, b, c, d uint32, shift uint, invAlpha uint32) int {
	x, y := chromaLinear[byte(a>>shift)], chromaLinear[byte(b>>shift)]
	z, w := chromaLinear[byte(c>>shift)], chromaLinear[byte(d>>shift)]
	sum := x + y + z + w
	if invAlpha != 0 {
		// invAlpha is 2^19 / total alpha. Keep the scale of a four-pixel sum.
		sum = ((a>>24)*x + (b>>24)*y + (c>>24)*z + (d>>24)*w) * invAlpha >> 17
	}
	i, f := sum>>9, int(sum&511)
	return (chromaGamma[i]*(512-f) + chromaGamma[i+1]*f + 64) >> 7
}

var jpegYTable, jpegCTable = func() ([256]byte, [256]byte) {
	var yt, ct [256]byte
	for i := range 256 {
		yt[i] = byte(16 + (219*i+127)/255)
		ct[i] = byte((128*255 + (i-128)*224 + 127) / 255)
	}
	return yt, ct
}()

// The lossy encoder samples chroma once per 2x2 block, weighting partial
// transparency by coverage. The lossless decoder's MODE_YUVA conversion
// uses a different rounding convention and stays in argbToYUVA.
func downsampleARGB(px []uint32, dst *image.YCbCr) {
	w, h := dst.Rect.Dx(), dst.Rect.Dy()
	for y := 0; y < h; y += 2 {
		n := min(2, h-y) * w
		downsamplePair(px[y*w:y*w+n], dst, y)
	}
}

// For opaque four-byte inputs RGBA and NRGBA have the same layout.
// Only the two scanlines used by the current chroma row need staging.
func (e *encoder) downsampleOpaque(m image.Image) bool {
	var pix []byte
	var stride int
	switch src := m.(type) {
	case *image.NRGBA:
		if !src.Opaque() {
			return false
		}
		pix, stride = src.Pix, src.Stride
	case *image.RGBA:
		if !src.Opaque() {
			return false
		}
		pix, stride = src.Pix, src.Stride
	default:
		return false
	}
	w, h := e.yuv.Rect.Dx(), e.yuv.Rect.Dy()
	e.argb = grow(e.argb, 2*w)
	for y := 0; y < h; y += 2 {
		nrgbaRowToARGB(e.argb[:w], pix[y*stride:], w)
		if y+1 < h {
			nrgbaRowToARGB(e.argb[w:], pix[(y+1)*stride:], w)
		}
		downsamplePair(e.argb, &e.yuv, y)
	}
	return true
}

func downsamplePair(px []uint32, dst *image.YCbCr, y int) {
	w, h := dst.Rect.Dx(), dst.Rect.Dy()
	lin := &chromaLinear
	gam := &chromaGamma
	top := px[:w]
	bottom := top
	argbRowToYFast(top, dst.Y[y*dst.YStride:])
	if y+1 < h {
		bottom = px[w : 2*w]
		argbRowToYFast(bottom, dst.Y[(y+1)*dst.YStride:])
	}
	cbRow := dst.Cb[(y/2)*dst.CStride:]
	crRow := dst.Cr[(y/2)*dst.CStride:]

	pairEnd := w &^ 1
	for x := 0; x < pairEnd; x += 2 {
		a, b, c, d := top[x], top[x+1], bottom[x], bottom[x+1]
		var r, g, bl int
		if (a & b & c & d) >= argbBlack {
			sr := lin[byte(a>>16)] + lin[byte(b>>16)] + lin[byte(c>>16)] + lin[byte(d>>16)]
			sg := lin[byte(a>>8)] + lin[byte(b>>8)] + lin[byte(c>>8)] + lin[byte(d>>8)]
			sb := lin[byte(a)] + lin[byte(b)] + lin[byte(c)] + lin[byte(d)]

			ir, fr := sr>>9, int(sr&511)
			ig, fg := sg>>9, int(sg&511)
			ib, fb := sb>>9, int(sb&511)
			r = (gam[ir]*(512-fr) + gam[ir+1]*fr + 64) >> 7
			g = (gam[ig]*(512-fg) + gam[ig+1]*fg + 64) >> 7
			bl = (gam[ib]*(512-fb) + gam[ib+1]*fb + 64) >> 7
		} else {
			alpha := (a >> 24) + (b >> 24) + (c >> 24) + (d >> 24)
			var inv uint32
			if alpha != 0 {
				inv = (1 << 19) / alpha
			}
			r = chromaSum(a, b, c, d, 16, inv)
			g = chromaSum(a, b, c, d, 8, inv)
			bl = chromaSum(a, b, c, d, 0, inv)
		}
		idx := x >> 1
		cbRow[idx] = rgbToU(r, g, bl, yuvHalf<<2)
		crRow[idx] = rgbToV(r, g, bl, yuvHalf<<2)
	}

	if w&1 != 0 {
		x := pairEnd
		a, c := top[x], bottom[x]
		alpha := (a>>24)*2 + (c>>24)*2
		var inv uint32
		if alpha != 0 && alpha != 4*255 {
			inv = (1 << 19) / alpha
		}
		r := chromaSum(a, a, c, c, 16, inv)
		g := chromaSum(a, a, c, c, 8, inv)
		bl := chromaSum(a, a, c, c, 0, inv)
		idx := x >> 1
		cbRow[idx] = rgbToU(r, g, bl, yuvHalf<<2)
		crRow[idx] = rgbToV(r, g, bl, yuvHalf<<2)
	}
}

// Go's JPEG decoder supplies full-range YCbCr. VP8 uses studio range.
// Convert aligned 4:2:0 planes directly, without an RGB round trip.
func jpegToYUV(src, dst *image.YCbCr) {
	w, h := dst.Rect.Dx(), dst.Rect.Dy()
	yt := &jpegYTable
	ct := &jpegCTable

	for y := range h {
		srow := src.Y[y*src.YStride : y*src.YStride+w]
		drow := dst.Y[y*dst.YStride : y*dst.YStride+w]
		for x, v := range srow {
			drow[x] = yt[v]
		}
	}

	cw := (w + 1) / 2
	for y := range (h + 1) / 2 {
		scb := src.Cb[y*src.CStride : y*src.CStride+cw]
		scr := src.Cr[y*src.CStride : y*src.CStride+cw]
		dcb := dst.Cb[y*dst.CStride : y*dst.CStride+cw]
		dcr := dst.Cr[y*dst.CStride : y*dst.CStride+cw]
		for x := range cw {
			dcb[x] = ct[scb[x]]
			dcr[x] = ct[scr[x]]
		}
	}
}
