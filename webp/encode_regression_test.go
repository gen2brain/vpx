package webp

import (
	"bytes"
	"image"
	"math"
	"math/rand"
	"runtime"
	"slices"
	"testing"
)

func TestLosslessTransformChoice(t *testing.T) {
	const width, height = 131, 97
	var e losslessEncoder
	var d losslessDecoder
	rng := rand.New(rand.NewSource(11))
	for _, kind := range []string{"gray", "palette", "color", "noise", "gray"} {
		px := make([]uint32, width*height)
		for i := range px {
			x, y := i%width, i/width
			v := uint32((x + 3*y) & 255)
			switch kind {
			case "gray":
				px[i] = argbBlack | v*0x010101
			case "palette":
				px[i] = argbBlack | uint32(rng.Intn(64))*0x010307
			case "color":
				// After green subtraction both other channels follow green.
				v = uint32(rng.Intn(128))
				px[i] = uint32(y)<<24 | v*0x020102
			case "noise":
				px[i] = argbBlack | rng.Uint32()&0x070707
			}
		}
		buf := e.encode(slices.Clone(px), width, height, EncodeOptions{Quality: 75, Method: 4, Exact: true})
		got, _, _, err := decodeVP8L(&d, buf)
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		if !slices.Equal(px, got) {
			t.Fatalf("%s: lossless pixels changed", kind)
		}
		if (d.transforms[colorIndexingTransform] != nil) != (kind == "palette") {
			t.Fatalf("%s: unexpected palette decision", kind)
		}
		switch kind {
		case "gray":
			if d.transforms[predictorTransform] == nil || len(buf) > 512 {
				t.Fatalf("gray gradient used %d bytes with transforms %v", len(buf), d.order)
			}
		case "noise":
			if d.transforms[predictorTransform] != nil {
				t.Fatal("spatial prediction selected for independent samples")
			}
		case "color":
			if d.transforms[crossColorTransform] == nil {
				t.Fatal("missing cross-color transform for correlated channels")
			}
		}
	}
}

func TestPaletteCacheRuns(t *testing.T) {
	// Adjacent runs can reuse cache codes even if only green varies after
	// palette packing. Without the cache both outputs grow past 56 KiB.
	const size = 256
	for _, lossless := range []bool{true, false} {
		img := image.NewNRGBA(image.Rect(0, 0, size, size))
		rng := rand.New(rand.NewSource(42))
		var v byte
		for i := range size * size {
			if i%3 == 0 {
				v = byte(rng.Intn(256))
			}
			if lossless {
				copy(img.Pix[4*i:], []byte{v, v, v, 255})
			} else {
				copy(img.Pix[4*i:], []byte{255, 255, 255, v})
			}
		}
		o := EncodeOptions{Quality: 75, Method: 4, Threads: 1, Lossless: lossless}
		if !lossless {
			// Isolate the palette path without a second predictor trial.
			o.Method = 3
		}
		var buf bytes.Buffer
		if err := Encode(&buf, img, o); err != nil {
			t.Fatal(err)
		}
		if buf.Len() > 36*1024 {
			t.Fatalf("lossless=%t: palette runs grew to %d bytes", lossless, buf.Len())
		}
		got, err := Decode(&buf)
		if err != nil {
			t.Fatal(err)
		}
		if lossless {
			if !bytes.Equal(got.(*image.NRGBA).Pix, img.Pix) {
				t.Fatal("palette pixels changed")
			}
		} else {
			y := got.(*image.NYCbCrA)
			for i := range size * size {
				if y.A[i/size*y.AStride+i%size] != img.Pix[4*i+3] {
					t.Fatalf("alpha changed at pixel %d", i)
				}
			}
		}
	}
}

func TestFrameWorkerBudget(t *testing.T) {
	for _, tt := range []struct {
		threads, pixels, method int
		alpha, parallel         bool
	}{
		{1, 65536, 4, true, false}, {2, 65536, 4, true, true}, {8, 65536, 4, true, true},
		{2, 16383, 4, true, false}, {2, 16384, 3, true, true}, {2, 16384, 2, true, false},
		{2, 65536, 0, true, true}, {8, 65536, 4, false, false},
		{0, 65536, 4, true, runtime.GOMAXPROCS(0) > 1},
	} {
		o := EncodeOptions{Threads: tt.threads, Method: tt.method}
		video, parallel := frameWorkers(o, tt.pixels, tt.alpha)
		budget := tt.threads
		if budget == 0 {
			budget = runtime.GOMAXPROCS(0)
		}
		if parallel {
			budget--
		}
		if video < 1 || video != budget || parallel != tt.parallel {
			t.Errorf("%+v: got %d VP8 workers, parallel alpha=%t", tt, video, parallel)
		}
	}
}

func TestEncodeParallelAlpha(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 193, 181))
	rng := rand.New(rand.NewSource(41))
	rng.Read(img.Pix)
	var want bytes.Buffer
	for _, n := range []int{1, 2, 3, 8, 0} {
		var out bytes.Buffer
		if err := Encode(&out, img, EncodeOptions{Quality: 75, Method: 4, Threads: n}); err != nil {
			t.Fatal(err)
		}
		if n == 1 {
			want = out
		} else if !bytes.Equal(want.Bytes(), out.Bytes()) {
			t.Fatalf("Threads=%d differs from serial", n)
		}
	}
}

func TestEncodeRowKernels(t *testing.T) {
	rng := rand.New(rand.NewSource(70))
	for w := 1; w <= 129; w++ {
		b := make([]byte, 4*w)
		rng.Read(b)
		v := make([]uint32, w)
		nrgbaRowToARGB(v, b, w)
		for i, argb := range v {
			p := b[4*i:]
			if argb != uint32(p[3])<<24|uint32(p[0])<<16|uint32(p[1])<<8|uint32(p[2]) {
				t.Fatalf("NRGBA width %d, pixel %d", w, i)
			}
		}
		want, got := make([]byte, w), make([]byte, w)
		argbRowToY(v, want)
		argbRowToYFast(v, got)
		if !bytes.Equal(want, got) {
			t.Fatalf("luma width %d", w)
		}
	}
}

func TestChainMatchesScalar(t *testing.T) {
	rng := rand.New(rand.NewSource(456))
	for i := range 64 {
		n := 3 + rng.Intn(10000)
		w := 1 + rng.Intn(n)
		win := windowForQuality(75, w)
		pix := make([]uint32, n)
		chain := make([]uint32, n)
		for k := 1; k < n; k++ {
			pix[k] = uint32(rng.Intn(1 + (i%5)*(i%5)))
			chain[k] = uint32(rng.Intn(k+1) - 1)
		}
		want := slices.Clone(chain)
		fillChainMatchesGo(pix, want, w, win, 15, i%2 == 0)
		fillChainMatches(pix, chain, w, win, 15, i%2 == 0)
		if !slices.Equal(chain, want) {
			t.Fatalf("iteration %d, size %d, width %d", i, n, w)
		}
	}
}

func TestOverlappingCopyCosts(t *testing.T) {
	// Compare every prefix with exhaustive relaxation, including ties
	// and matches beyond the span limit.
	const n = 1024
	rng := rand.New(rand.NewSource(44))
	pix := make([]uint32, n)
	var chain hashChain
	var model costModel
	var hist histogram
	for pass := range 10 {
		for i := range pix {
			pix[i] = uint32((i/(pass+1))%3) << 8
		}
		chain.fill(pix, 32, 75, false)
		hist.reset(0)
		for i := range hist.literal {
			hist.literal[i] = uint32(rng.Intn(200))
		}
		model.build(&hist, 0)
		got, want := make([]float64, n), make([]float64, n)
		dist, steps := make([]uint16, n), make([]uint16, n)
		backwardRefsCost(pix, 32, &chain, 0, &model, nil, got, dist, nil, true)
		for i := range want {
			want[i] = math.Inf(1)
		}
		for i, v := range pix {
			prev := 0.0
			if i > 0 {
				prev = want[i-1]
			}
			if c := prev + model.literalCost(v)*costFudge; c < want[i] {
				want[i], steps[i] = c, 1
			}
			length := chain.findLength(i)
			if length < minLength {
				continue
			}
			base := prev + model.distanceCost(distanceToPlaneCode(32, chain.findOffset(i)))
			for l := 2; l <= length; l++ {
				if l > costMaxSpan && l != length {
					continue
				}
				j := i + l - 1
				if c := base + model.lengths[l]; c < want[j] {
					want[j], steps[j] = c, uint16(l)
				}
			}
		}
		if !slices.Equal(got, want) || !slices.Equal(dist, steps) {
			t.Fatalf("pass %d: copy costs or tie-breaking changed", pass)
		}
	}
}

func TestChainMatchBoundaries(t *testing.T) {
	// Exercise propagation at the length cap, including a period > 1.
	for _, period := range []int{1, 2, 17, 257} {
		pix := make([]uint32, 3*maxLength+13)
		chain := make([]uint32, len(pix))
		for i := range pix {
			pix[i] = uint32(i % period)
			chain[i] = ^uint32(0)
			if i >= period {
				chain[i] = uint32(i - period)
			}
		}
		for _, low := range []bool{false, true} {
			want, got := slices.Clone(chain), slices.Clone(chain)
			fillChainMatchesGo(pix, want, 17, 257, 8, low)
			fillChainMatches(pix, got, 17, 257, 8, low)
			if !slices.Equal(got, want) {
				t.Fatalf("chain differs at period %d, low effort %v", period, low)
			}
		}
	}
}

func TestColorHistogramRemap(t *testing.T) {
	// Both tiles have the same coding cost, but use different red and
	// alpha symbols. Start with the tiles assigned to the opposite group.
	e := losslessEncoder{
		blocks:     make([]histogram, 2),
		groupHist:  make([]histogram, 2),
		groupCost:  make([]float64, 2),
		blockGroup: []int{1, 0},
	}
	colors := [2]uint32{0xff001122, 0x80ee1122}
	for i, v := range colors {
		e.blocks[i].reset(0)
		e.blocks[i].addRef(literalRef(v), 2)
		e.groupHist[i].reset(0)
		e.groupHist[i].add(&e.blocks[i])
		e.groupCost[i] = e.groupHist[i].cost(false)
	}
	if n := e.remapBlocks(2, 0, false); n != 2 || e.blockGroup[0] == e.blockGroup[1] {
		t.Fatalf("lost color groups: %v", e.blockGroup)
	}
	for i, v := range colors {
		h := &e.groupHist[e.blockGroup[i]]
		if h.red[byte(v>>16)] != 1 || h.alpha[v>>24] != 1 || h.blue[byte(v)] != 1 || h.literal[byte(v>>8)] != 1 {
			t.Fatalf("tile %d: literal counts lost", i)
		}
	}
}
