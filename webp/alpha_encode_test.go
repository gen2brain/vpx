package webp

import (
	"bytes"
	"image"
	"math"
	"math/rand"
	"slices"
	"testing"
)

func TestAlphaEncodingChoices(t *testing.T) {
	const width, height = 129, 97
	var e losslessEncoder
	rng := rand.New(rand.NewSource(91))
	for _, tc := range []struct {
		name   string
		header byte
		value  func(x, y int) byte
	}{
		{"rows", alphaLossless | filterHorizontal<<2, func(x, y int) byte { return byte(x + y*y) }},
		{"columns", alphaLossless | filterVertical<<2, func(x, y int) byte { return byte(y + x*x) }},
		{"noise", alphaNoCompression, func(x, y int) byte { return byte(rng.Intn(256)) }},
		{"mask", alphaLossless, func(x, y int) byte { return byte((x^y)&1) * 255 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pix := make([]uint32, width*height)
			want := make([]byte, len(pix))
			for i := range pix {
				want[i] = tc.value(i%width, i/width)
				pix[i] = argbBlack | uint32(want[i])<<8
			}
			for _, method := range []int{4, 6, 0, 3, 5, 4} {
				chunk := e.encodeAlpha(pix, width, height, EncodeOptions{Method: method, Quality: 75})
				if len(chunk) > 1+len(pix) || method == 4 && chunk[0] != tc.header {
					t.Fatalf("method %d: header %d, len %d", method, chunk[0], len(chunk))
				}
				got := make([]byte, len(pix))
				if err := decodeAlpha(new(losslessDecoder), chunk, got, width, width, height, 0); err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(got, want) {
					t.Fatalf("method %d: changed alpha", method)
				}
			}
		})
	}
}

func TestCleanupTransparent(t *testing.T) {
	const w, h = 11, 5
	p := image.NewYCbCr(image.Rect(0, 0, w, h), image.YCbCrSubsampleRatio420)
	alpha := make([]uint32, w*h)
	for i := range p.Y {
		p.Y[i] = byte(i + 1)
		alpha[i] = argbBlack
	}
	for i := range p.Cb {
		p.Cb[i] = byte(i + 2)
		p.Cr[i] = byte(i + 3)
	}
	alpha[8], alpha[9], alpha[4*w+10] = argbBlack|1<<8, argbBlack|255<<8, argbBlack|128<<8
	cleanupTransparent(p, alpha)
	// The partial bottom row must reuse the same color as the rows above.
	for j := range h {
		for i := range 8 {
			if p.Y[j*w+i] != 1 || p.Cb[j/2*p.CStride+i/2] != 2 || p.Cr[j/2*p.CStride+i/2] != 3 {
				t.Fatalf("flat block at (%d,%d)", i, j)
			}
		}
	}
	if p.Y[8] != 9 || p.Y[9] != 10 || p.Y[10] != 9 || p.Y[4*w+8] != 55 || p.Y[4*w+10] != 55 || p.Cb[4] != 6 {
		t.Fatal("partial blocks or visible samples changed")
	}
}

func TestAlphaExactAndOwnership(t *testing.T) {
	im := image.NewNRGBA(image.Rect(0, 0, 67, 45))
	rng := rand.New(rand.NewSource(13))
	rng.Read(im.Pix)
	for i := 3; i < len(im.Pix); i += 4 {
		im.Pix[i] = 0
	}
	original := slices.Clone(im.Pix)
	var exact, clean bytes.Buffer
	for _, exactRGB := range []bool{true, false} {
		dst := &clean
		if exactRGB {
			dst = &exact
		}
		if err := Encode(dst, im, EncodeOptions{Method: 4, Quality: 75, Exact: exactRGB}); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(im.Pix, original) {
			t.Fatal("input modified")
		}
	}
	if clean.Len() >= exact.Len() {
		t.Fatalf("hidden RGB cleanup: %d vs exact %d", clean.Len(), exact.Len())
	}
}

func TestGreenCacheBits(t *testing.T) {
	var e losslessEncoder
	rng := rand.New(rand.NewSource(75))
	for pass := range 48 {
		px := make([]uint32, 4096+rng.Intn(8192))
		levels := 1 << uint(pass%8+1)
		for i := range px {
			if i > 0 && rng.Intn(6) != 0 {
				px[i] = px[i-1]
			} else {
				px[i] = uint32(rng.Intn(levels)) << 8
				if pass%3 == 0 {
					px[i] |= argbBlack
				}
			}
		}
		// Include cycles, overlapping matches and literals following copies.
		for i := 200; i < len(px)-80; i += 150 {
			period := 1 + rng.Intn(50)
			for k := i; k < i+80; k++ {
				px[k] = px[k-period]
			}
		}
		e.chain.fill(px, 123, 75, false)
		refs := backwardRefsLz77(px, &e.chain, nil)
		want := e.bestCacheBits(px, refs, false)
		if got := greenCacheBits(px, refs); got != want {
			t.Fatalf("pass %d: got %d bits, want %d", pass, got, want)
		}
	}
}

func TestGradientAlphaCompression(t *testing.T) {
	const width, height = 321, 239
	var e losslessEncoder
	for _, tc := range []struct {
		name  string
		level func(x, y float64) float64
		limit int
	}{
		{"radial", func(x, y float64) float64 { return 256 - 2*math.Hypot(x, y) }, 4000},
		{"waves", func(x, y float64) float64 { return 128 + 70*math.Sin(x/12) + 60*math.Cos(y/16) }, 5000},
		{"interference", func(x, y float64) float64 { return 145 + 45*math.Sin((x+y)/20) + 60*math.Cos(math.Hypot(x, y)/9) }, 16000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pixels := make([]uint32, width*height)
			want := make([]byte, len(pixels))
			for i := range pixels {
				x, y := float64(i%width-width/2), float64(i/width-height/2)
				want[i] = byte(min(255, max(0, math.Round(tc.level(x, y)))))
				pixels[i] = argbBlack | uint32(want[i])<<8
			}
			chunk := e.encodeAlpha(pixels, width, height, EncodeOptions{Quality: 90, Method: 4})
			if len(chunk) > tc.limit {
				t.Fatalf("alpha size %d exceeds %d", len(chunk), tc.limit)
			}
			got := make([]byte, len(want))
			if err := decodeAlpha(new(losslessDecoder), chunk, got, width, width, height, 0); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Fatal("gradient alpha changed")
			}
		})
	}
}

func TestAlphaRemapDropsUnusedTrees(t *testing.T) {
	var e losslessEncoder
	e.blocks = make([]histogram, 3)
	e.groupHist = make([]histogram, 3)
	e.groupCost = make([]float64, 3)
	e.blockGroup = []int{0, 1, 2}
	for i := range e.blocks {
		e.blocks[i].resetGreen(0)
		e.blocks[i].addRefGreen(literalRef(argbBlack), 1)
		e.groupHist[i].resetGreen(0)
		e.groupHist[i].addGreen(&e.blocks[i])
		e.groupCost[i] = e.groupHist[i].cost(true)
	}
	if groups := e.remapBlocks(3, 0, true); groups != 1 || !slices.Equal(e.blockGroup, []int{0, 0, 0}) || e.groupHist[0].literal[0] != 3 {
		t.Fatalf("groups %d, map %v", groups, e.blockGroup)
	}
}

func TestGreenHistogramEntropy(t *testing.T) {
	rng := rand.New(rand.NewSource(308))
	var acc [256]uint32
	var sum uint32
	var shan float64
	for i := range acc {
		acc[i] = uint32(rng.Intn(8192))
		sum += acc[i]
		shan += shannon(acc[i])
	}
	for _, n := range []int{0, 1, 8, 64, 256, 4096} {
		var h greenHistogram
		for range n {
			h.add(byte(rng.Intn(256)))
		}
		want := combinedEntropyFast(h.count[:], acc[:], sum, shan)
		if got := h.entropy(&acc, sum, shan); got != want {
			t.Fatalf("%d samples: entropy %.12f, want %.12f", n, got, want)
		}
	}
}
