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

// The lossy encoder samples chroma once per 2x2 block, weighting partial
// transparency by coverage. The lossless decoder's MODE_YUVA conversion
// uses a different rounding convention and stays in argbToYUVA.
func downsampleARGB(px []uint32, dst *image.YCbCr) {
	w, h := dst.Rect.Dx(), dst.Rect.Dy()
	for y := 0; y < h; y += 2 {
		top := px[y*w : (y+1)*w]
		bottom := top
		argbRowToY(top, dst.Y[y*dst.YStride:])
		if y+1 < h {
			bottom = px[(y+1)*w : (y+2)*w]
			argbRowToY(bottom, dst.Y[(y+1)*dst.YStride:])
		}
		for x := 0; x < w; x += 2 {
			right := min(x+1, w-1)
			a, b, c, d := top[x], top[right], bottom[x], bottom[right]
			alpha := (a >> 24) + (b >> 24) + (c >> 24) + (d >> 24)
			var inv uint32
			if alpha != 0 && alpha != 4*255 {
				inv = (1 << 19) / alpha
			}
			r := chromaSum(a, b, c, d, 16, inv)
			g := chromaSum(a, b, c, d, 8, inv)
			bl := chromaSum(a, b, c, d, 0, inv)
			i := (y/2)*dst.CStride + x/2
			dst.Cb[i] = rgbToU(r, g, bl, yuvHalf<<2)
			dst.Cr[i] = rgbToV(r, g, bl, yuvHalf<<2)
		}
	}
}

// Go's JPEG decoder supplies full-range YCbCr. VP8 uses studio range.
// Convert aligned 4:2:0 planes directly, without an RGB round trip.
func jpegToYUV(src, dst *image.YCbCr) {
	// Scale around neutral 128, rounding signed excursions symmetrically.
	chroma := func(v byte) byte {
		return byte((128*255 + (int(v)-128)*224 + 127) / 255)
	}
	w, h := dst.Rect.Dx(), dst.Rect.Dy()
	for y := range h {
		for x := range w {
			dst.Y[y*dst.YStride+x] = byte(16 + (219*int(src.Y[y*src.YStride+x])+127)/255)
		}
	}
	for y := range (h + 1) / 2 {
		for x := range (w + 1) / 2 {
			i, j := y*src.CStride+x, y*dst.CStride+x
			dst.Cb[j] = chroma(src.Cb[i])
			dst.Cr[j] = chroma(src.Cr[i])
		}
	}
}
