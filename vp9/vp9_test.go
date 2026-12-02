package vp9

import (
	"bytes"
	"crypto/md5"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

var testStreams = map[string]string{
	"p0.ivf":       "8e6960fbd1e93bd1fff6b81380afc5cd",
	"rt.ivf":       "8a9a96f982b79a1ac401a805a7d83602",
	"lossless.ivf": "5588f972f1db60d1c1e30270113ddcc3",
	"p1.ivf":       "2e04335a979314f020dbbf9d41f01eeb",
	"p2.ivf":       "ec5a937a8085b8046db277fa77a4af0d",
	"p3.ivf":       "225b65ef458021feaf5c57c0f087b3e6",
	"tiles.ivf":    "486d99e8ee2ae32769a6c5c7c5d05bce",
}

func writePlanes(w io.Writer, p *Picture) {
	bpp := 1
	if p.BitDepth > 8 {
		bpp = 2
	}
	for i := range 3 {
		pw, ph := p.Width, p.Height
		if i > 0 {
			if p.Layout == 420 || p.Layout == 422 {
				pw = (pw + 1) >> 1
			}
			if p.Layout == 420 || p.Layout == 440 {
				ph = (ph + 1) >> 1
			}
		}
		for y := range ph {
			w.Write(p.Data[i][y*p.Stride[i] : y*p.Stride[i]+pw*bpp])
		}
	}
}

func decodeAll(data []byte, w io.Writer) (int, error) {
	r, err := NewReader(bytes.NewReader(data))
	if err != nil {
		return 0, err
	}
	n := 0
	for {
		p, _, err := r.Next()
		if errors.Is(err, io.EOF) {
			return n, nil
		}
		if err != nil {
			return n, err
		}
		if w != nil {
			writePlanes(w, p)
		}
		n++
	}
}

func TestDecodeStreams(t *testing.T) {
	for name, want := range testStreams {
		data, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		h := md5.New()
		n, err := decodeAll(data, h)
		if err != nil {
			t.Errorf("%s: %v after %d frames", name, err, n)

			continue
		}
		if got := hex.EncodeToString(h.Sum(nil)); got != want {
			t.Errorf("%s: md5 %s, want %s (%d frames)", name, got, want, n)
		}
	}
}

func ivfSamples(t testing.TB, data []byte) [][]byte {
	var out [][]byte
	p := 32
	for p+12 <= len(data) {
		n := int(binary.LittleEndian.Uint32(data[p:]))
		p += 12
		if p+n > len(data) {
			t.Fatal("truncated ivf")
		}
		out = append(out, data[p:p+n])
		p += n
	}

	return out
}

func sendAll(samples [][]byte) {
	var d Decoder
	for _, s := range samples {
		d.Send(s)
		for {
			p, _ := d.Receive()
			if p == nil {
				break
			}
			p.Release()
		}
	}
}

func TestMalformedFrames(t *testing.T) {
	for name := range testStreams {
		data, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		samples := ivfSamples(t, data)
		for i := range samples {
			orig := samples[i]
			for _, n := range []int{0, 1, 2, 3, 5, 8, 16, len(orig) / 3, len(orig) / 2, len(orig) - 1} {
				if n < 0 || n >= len(orig) {
					continue
				}
				samples[i] = orig[:n]
				sendAll(samples)
			}
			mut := bytes.Clone(orig)
			for b := 0; b < len(mut); b += max(1, len(mut)/24) {
				for bit := range 8 {
					mut[b] ^= 1 << bit
					samples[i] = mut
					sendAll(samples)
					mut[b] ^= 1 << bit
				}
			}
			samples[i] = orig
		}
	}
}

func TestReaderErrors(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "p0.ivf"))
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{0, 4, 31, 32, 40, len(data) - 1} {
		decodeAll(data[:n], nil)
	}
	bad := bytes.Clone(data)
	copy(bad[8:], "VP80")
	if _, err := NewReader(bytes.NewReader(bad)); err == nil {
		t.Error("VP80 fourcc accepted")
	}
}

func TestFrameSizeLimit(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "p0.ivf"))
	if err != nil {
		t.Fatal(err)
	}
	d := Decoder{FrameSizeLimit: 64 * 64}
	if err := d.Send(ivfSamples(t, data)[0]); !errors.Is(err, ErrUnsupported) {
		t.Errorf("over the limit: %v", err)
	}
}

func FuzzDecode(f *testing.F) {
	for name := range testStreams {
		data, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			f.Fatal(err)
		}
		for _, s := range ivfSamples(f, data)[:2] {
			f.Add(s)
		}
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		d := Decoder{FrameSizeLimit: 1 << 16}
		d.Send(b)
		d.Send(b)
		d.Flush()
	})
}

func TestConv8KernelMatchesScalar(t *testing.T) {
	if conv8Asm == nil {
		t.Skip("no kernel compiled in")
	}
	const stride = 96
	r := rand.New(rand.NewPCG(1, 2))
	src := make([]byte, stride*96)
	want := make([]byte, stride*80)
	got := make([]byte, stride*80)
	for iter := range 20000 {
		for i := range src {
			src[i] = uint8(r.IntN(256))
		}
		if iter%3 == 0 {
			for i := range src {
				src[i] = []uint8{0, 255}[r.IntN(2)]
			}
		}
		for i := range want {
			want[i] = uint8(r.IntN(256))
		}
		copy(got, want)
		w := []int{4, 8, 16, 32, 64}[r.IntN(5)]
		h := 1 + r.IntN(64)
		k := filterKernels[r.IntN(4)]
		phase := 1 + r.IntN(15)
		f := &k[phase]
		step := 1
		if iter&1 == 1 {
			step = stride
		}
		sOff := r.IntN(stride - w - 8)
		dOff := r.IntN(stride - w)
		for y := range h {
			for x := range w {
				sum := 0
				for j := range 8 {
					sum += int(src[sOff+y*stride+x+j*step]) * int(f[j])
				}
				want[dOff+y*stride+x] = uint8(min(max((sum+64)>>7, 0), 255))
			}
		}
		conv8Asm(got, dOff, stride, src, sOff, stride, step, w, h, f)
		if !bytes.Equal(want, got) {
			t.Fatalf("iter %d: w=%d h=%d step=%d phase %d: kernel differs from scalar", iter, w, h, step, phase)
		}
	}
}

func TestLoopFilterKernelsMatchScalar(t *testing.T) {
	if lfAsm[0] == nil {
		t.Skip("no kernel compiled in")
	}
	const stride = 48
	r := rand.New(rand.NewPCG(3, 4))
	want := make([]byte, stride*48)
	got := make([]byte, stride*48)
	for iter := range 30000 {
		base := r.IntN(256)
		noise := []int{0, 1, 2, 4, 16, 255}[r.IntN(6)]
		for i := range want {
			want[i] = uint8(min(max(base+r.IntN(noise+1)-noise/2, 0), 255))
			if r.IntN(40) == 0 {
				want[i] = uint8(r.IntN(256))
			}
		}
		copy(got, want)
		lvl := 1 + r.IntN(63)
		sharp := r.IntN(8)
		l := lvl >> (b2i(sharp > 0) + b2i(sharp > 4))
		if sharp > 0 && l > 9-sharp {
			l = 9 - sharp
		}
		l = max(l, 1)
		lim, blim, thr := l, 2*(lvl+2)+l, lvl>>4
		size := r.IntN(3)
		along, s := 1, stride
		if iter&1 == 1 {
			along, s = stride, 1
		}
		off := 16*stride + 16 + r.IntN(8)
		for k := range 8 {
			filterSample(want, off+k*along, s, size, lim, blim, thr, 8)
		}
		if !filterRun8(got, off, along, s, size, lim, blim, thr) {
			t.Fatalf("iter %d: kernel refused", iter)
		}
		if !bytes.Equal(want, got) {
			t.Fatalf("iter %d: size %d along %d lim %d blim %d thr %d: kernel differs from scalar", iter, size, along, lim, blim, thr)
		}
	}
}

func TestTransformKernelsMatchScalar(t *testing.T) {
	if itxAsm[0][0] == nil {
		t.Skip("no kernel compiled in")
	}
	r := rand.New(rand.NewPCG(5, 6))
	scalar := [3][2]tx1d{{idct8, iadst8}, {idct16, iadst16}, {idct32, idct32}}
	var s txScratch
	l := itxLanes
	for iter := range 4000 {
		tx := r.IntN(3)
		kind := r.IntN(2)
		n := 8 << tx
		amp := []int{16, 256, 4096, 1 << 14}[r.IntN(4)]
		for i := range n * n {
			s.a[i] = 0
			if r.IntN(3) == 0 {
				s.a[i] = int32(r.IntN(2*amp) - amp)
			}
		}
		itxAsm[tx][kind](&s.a[0], &s.b[0], n, &s.tmp[0])
		var in, out [32]int64
		for c := range l {
			for j := range n {
				in[j] = int64(s.a[j*n+c])
			}
			scalar[tx][kind](in[:n], out[:n])
			for j := range n {
				if int32(out[j]) != s.b[j*n+c] {
					t.Fatalf("iter %d: n=%d kind %d lane %d row %d: %d, want %d", iter, n, kind, c, j, s.b[j*n+c], out[j])
				}
			}
		}
	}
}

func TestFrameCountsAreUint32(t *testing.T) {
	var walk func(reflect.Type)
	walk = func(ty reflect.Type) {
		switch ty.Kind() {
		case reflect.Struct:
			for i := range ty.NumField() {
				walk(ty.Field(i).Type)
			}
		case reflect.Array:
			walk(ty.Elem())
		case reflect.Uint32:
		default:
			t.Fatalf("frameCounts holds a %v; add sums it as uint32 words", ty)
		}
	}
	walk(reflect.TypeOf(frameCounts{}))
}

func TestOneAxisScaledReference(t *testing.T) {
	const w, h = 128, 128
	ref := make([]uint8, w*h)
	for i := range ref {
		ref[i] = uint8(i * 7)
	}
	dst := make([]uint8, 64*64)
	var s mcScratch[uint8]
	for _, c := range []struct{ rw, rh int }{{2 * w, h}, {w, 2 * h}} {
		var rb refBuf
		rb.setup(c.rw, c.rh, w, h)
		for _, at := range [][2]int{{0, 0}, {0, 15}, {15, 0}, {15, 15}} {
			a := interArgs{
				bw: 64, bh: 64, x: 0, y: 0, w: 64, h: 64,
				miX: at[1] * 8, miY: at[0] * 8,
				toLeft: -at[1] * 64, toTop: -at[0] * 64,
				toRight: (16 - 8 - at[1]) * 64, toBot: (16 - 8 - at[0]) * 64,
				ref: &rb,
			}
			buildInterPredictor(&s, &a, ref, w, w, h, dst, 0, 64, filterKernels[0], 255)
		}
	}
}

func TestConv8wKernelMatchesScalar(t *testing.T) {
	if conv8wAsm == nil {
		t.Skip("no kernel compiled in")
	}
	const stride = 96
	r := rand.New(rand.NewPCG(7, 8))
	src := make([]uint16, stride*96)
	want := make([]uint16, stride*80)
	got := make([]uint16, stride*80)
	for iter := range 20000 {
		bd := []int{10, 12}[r.IntN(2)]
		maxV := 1<<bd - 1
		for i := range src {
			src[i] = uint16(r.IntN(maxV + 1))
			if iter%3 == 0 {
				src[i] = []uint16{0, uint16(maxV)}[r.IntN(2)]
			}
		}
		for i := range want {
			want[i] = uint16(r.IntN(maxV + 1))
		}
		copy(got, want)
		w := []int{4, 8, 16, 32, 64}[r.IntN(5)]
		h := 1 + r.IntN(64)
		f := &filterKernels[r.IntN(4)][1+r.IntN(15)]
		step := 1
		if iter&1 == 1 {
			step = stride
		}
		sOff := r.IntN(stride - w - 8)
		dOff := r.IntN(stride - w)
		for y := range h {
			for x := range w {
				sum := 0
				for j := range 8 {
					sum += int(src[sOff+y*stride+x+j*step]) * int(f[j])
				}
				want[dOff+y*stride+x] = uint16(min(max((sum+64)>>7, 0), maxV))
			}
		}
		conv8wAsm(got, dOff, stride, src, sOff, stride, step, w, h, f, maxV)
		if !slices.Equal(want, got) {
			t.Fatalf("iter %d: bd %d w=%d h=%d step=%d: kernel differs from scalar", iter, bd, w, h, step)
		}
	}
}

func TestLoopFilterWordKernelsMatchScalar(t *testing.T) {
	if lfwAsm[0] == nil {
		t.Skip("no kernel compiled in")
	}
	const stride = 48
	r := rand.New(rand.NewPCG(9, 10))
	want := make([]uint16, stride*48)
	got := make([]uint16, stride*48)
	for iter := range 30000 {
		bd := []int{10, 12}[r.IntN(2)]
		maxV := 1<<bd - 1
		base := r.IntN(maxV + 1)
		noise := []int{0, 1, 4, 16, 64, maxV}[r.IntN(6)] << (bd - 8) >> 2
		for i := range want {
			want[i] = uint16(min(max(base+r.IntN(noise+1)-noise/2, 0), maxV))
			if r.IntN(40) == 0 {
				want[i] = uint16(r.IntN(maxV + 1))
			}
		}
		copy(got, want)
		lvl := 1 + r.IntN(63)
		sharp := r.IntN(8)
		l := lvl >> (b2i(sharp > 0) + b2i(sharp > 4))
		if sharp > 0 && l > 9-sharp {
			l = 9 - sharp
		}
		l = max(l, 1)
		shift := bd - 8
		lim, blim, thr := l<<shift, (2*(lvl+2)+l)<<shift, (lvl>>4)<<shift
		size := r.IntN(3)
		along, s := 1, stride
		if iter&1 == 1 {
			along, s = stride, 1
		}
		off := 16*stride + 16 + r.IntN(8)
		for k := range 8 {
			filterSample(want, off+k*along, s, size, lim, blim, thr, bd)
		}
		if !filterRun16(got, off, along, s, size, lim, blim, thr, bd) {
			t.Fatalf("iter %d: kernel refused", iter)
		}
		if !slices.Equal(want, got) {
			t.Fatalf("iter %d: bd %d size %d along %d: kernel differs from scalar", iter, bd, size, along)
		}
	}
}

func TestTransformWideKernelsMatchScalar(t *testing.T) {
	if itxwAsm[0][0] == nil {
		t.Skip("no kernel compiled in")
	}
	r := rand.New(rand.NewPCG(11, 12))
	scalar := [3][2]tx1d{{idct8, iadst8}, {idct16, iadst16}, {idct32, idct32}}
	var s txScratch
	l := itxwLanes
	for iter := range 4000 {
		tx := r.IntN(3)
		kind := r.IntN(2)
		n := 8 << tx
		amp := []int{16, 1024, 1 << 16, 1 << 19}[r.IntN(4)]
		for i := range n * n {
			s.a64[i] = 0
			if r.IntN(3) == 0 {
				s.a64[i] = int64(r.IntN(2*amp) - amp)
			}
		}
		itxwAsm[tx][kind](&s.a64[0], &s.b64[0], n, &s.tmp64[0])
		var in, out [32]int64
		for c := range l {
			for j := range n {
				in[j] = s.a64[j*n+c]
			}
			scalar[tx][kind](in[:n], out[:n])
			for j := range n {
				if out[j] != s.b64[j*n+c] {
					t.Fatalf("iter %d: n=%d kind %d lane %d row %d: %d, want %d", iter, n, kind, c, j, s.b64[j*n+c], out[j])
				}
			}
		}
	}
}

type fakeVP9Surface struct {
	id             int
	decoded, freed bool
}

type fakeVP9Accel struct {
	t       *testing.T
	name    string
	live    int
	next    int
	decodes int
}

func (a *fakeVP9Accel) NewSurface(f AccelFormat) (any, error) {
	if f.Width <= 0 || f.Height <= 0 || f.BitDepth < 8 {
		a.t.Errorf("%s: surface format %+v", a.name, f)
	}
	a.live++
	a.next++

	return &fakeVP9Surface{id: a.next}, nil
}

func (a *fakeVP9Accel) FreeSurface(surface any) {
	s := surface.(*fakeVP9Surface)
	if s.freed {
		a.t.Errorf("%s: surface %d freed twice", a.name, s.id)
	}
	s.freed = true
	a.live--
}

func (a *fakeVP9Accel) Decode(f *AccelFrame) error {
	a.decodes++
	s, ok := f.Surface.(*fakeVP9Surface)
	if !ok || s.freed {
		a.t.Errorf("%s: decode into %v", a.name, f.Surface)

		return nil
	}
	if f.Params.HeaderSize <= 0 || f.Params.CompressedSize <= 0 || f.Params.HeaderSize+f.Params.CompressedSize > len(f.Data) {
		a.t.Errorf("%s: header %d + %d of %d bytes", a.name, f.Params.HeaderSize, f.Params.CompressedSize, len(f.Data))
	}
	for i, r := range f.Refs {
		if r == nil {
			continue
		}
		rs := r.(*fakeVP9Surface)
		if rs.freed || !rs.decoded || f.Params.RefWidth[i] <= 0 {
			a.t.Errorf("%s: reference %d is surface %d, freed %v, decoded %v", a.name, i, rs.id, rs.freed, rs.decoded)
		}
	}
	if !f.Params.KeyFrame && !f.Params.IntraOnly {
		for _, i := range f.Params.RefIdx {
			if f.Refs[i] == nil {
				a.t.Errorf("%s: inter frame refers to empty slot %d", a.name, i)
			}
		}
	}
	s.decoded = true

	return nil
}

func TestAccelerator(t *testing.T) {
	for name := range testStreams {
		data, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		samples := ivfSamples(t, data)

		type shown struct{ seq, w, h int }

		var want, got []shown

		var soft Decoder
		a := &fakeVP9Accel{t: t, name: name}
		hard := Decoder{Accel: a}

		for _, s := range samples {
			if err := soft.Send(s); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			for p, _ := soft.Receive(); p != nil; p, _ = soft.Receive() {
				want = append(want, shown{p.Seq, p.Width, p.Height})
				p.Release()
			}

			if err := hard.Send(s); err != nil {
				t.Fatalf("%s: accelerated: %v", name, err)
			}
			for p, _ := hard.Receive(); p != nil; p, _ = hard.Receive() {
				got = append(got, shown{p.Seq, p.Width, p.Height})
				if sf, ok := p.Surface.(*fakeVP9Surface); !ok || !sf.decoded || sf.freed || p.Data[0] != nil {
					t.Errorf("%s: picture %d with surface %v", name, p.Seq, p.Surface)
				}
				p.Release()
			}
		}

		if !slices.Equal(got, want) {
			t.Errorf("%s: pictures %v, want %v", name, got, want)
		}
		if a.decodes == 0 {
			t.Errorf("%s: nothing decoded", name)
		}

		hard.Flush()
		if a.live != 0 {
			t.Errorf("%s: %d surfaces left after Flush", name, a.live)
		}
	}
}
