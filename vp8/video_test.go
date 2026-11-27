package vp8

import (
	"crypto/md5"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func pictureSum(p *Picture) [16]byte {
	h := md5.New()

	for y := range p.Height {
		h.Write(p.Y[y*p.YStride : y*p.YStride+p.Width])
	}

	cw, ch := (p.Width+1)/2, (p.Height+1)/2

	for y := range ch {
		h.Write(p.U[y*p.UVStride : y*p.UVStride+cw])
	}

	for y := range ch {
		h.Write(p.V[y*p.UVStride : y*p.UVStride+cw])
	}

	var s [16]byte
	copy(s[:], h.Sum(nil))

	return s
}

type outcome struct {
	sums   [][16]byte
	errors int
}

func serialOutcome(frames [][]byte) outcome {
	var (
		d   Decoder
		out outcome
	)

	d.Threads = 1

	for _, f := range frames {
		pic, err := d.DecodeFrame(f)
		if err != nil {
			out.errors++

			continue
		}

		if pic != nil {
			out.sums = append(out.sums, pictureSum(pic))
		}
	}

	return out
}

func videoOutcome(frames [][]byte, threads int) outcome {
	v := Video{Threads: threads}

	var out outcome

	take := func(list []*Frame, err error) {
		out.errors += countErrors(err)

		for _, f := range list {
			out.sums = append(out.sums, pictureSum(&f.Picture))
			f.Release()
		}
	}

	for _, f := range frames {
		take(v.Decode(f))
	}

	take(v.Flush())

	return out
}

func videoStreams(t *testing.T) map[string][][]byte {
	t.Helper()

	paths, err := filepath.Glob(filepath.Join("testdata", "*.ivf"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no ivf files: %v", err)
	}

	streams := map[string][][]byte{}

	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}

		frames, err := ivfFrames(data)
		if err != nil {
			t.Fatal(err)
		}

		streams[filepath.Base(path)] = frames
	}

	streams["size change"] = slices.Concat(streams["small_a.ivf"], streams["small_b.ivf"], streams["small_a.ivf"][:5])

	return streams
}

func damaged(frames [][]byte) map[string][][]byte {
	out := map[string][][]byte{}

	n := len(frames)

	for _, k := range []int{1, n / 3, n / 2, n - 2} {
		if k <= 0 || k >= n {
			continue
		}

		cut := slices.Clone(frames)
		cut = append(cut[:k], cut[k+1:]...)
		out[fmt.Sprintf("frame %d dropped", k)] = cut

		short := slices.Clone(frames)
		short[k] = short[k][:len(short[k])*2/3]
		out[fmt.Sprintf("frame %d truncated", k)] = short

		for _, at := range []int{3, 2} {
			bad := slices.Clone(frames)
			b := slices.Clone(bad[k])

			for i := len(b) / at; i < len(b)/at+12 && i < len(b); i++ {
				b[i] ^= 0x5a
			}

			bad[k] = b
			out[fmt.Sprintf("frame %d corrupted at 1/%d", k, at)] = bad
		}
	}

	return out
}

func TestVideoMatchesDecoder(t *testing.T) {
	for name, frames := range videoStreams(t) {
		cases := damaged(frames)
		cases["intact"] = frames

		for c, stream := range cases {
			want := serialOutcome(stream)

			for _, threads := range []int{1, 2, 4, 8} {
				for range 3 {
					got := videoOutcome(stream, threads)

					if got.errors != want.errors || !slices.Equal(got.sums, want.sums) {
						t.Fatalf("%s, %s, %d threads: %d pictures and %d errors, want %d and %d, or different pictures",
							name, c, threads, len(got.sums), got.errors, len(want.sums), want.errors)
					}
				}
			}

			if c == "intact" && (want.errors != 0 || len(want.sums) == 0) {
				t.Fatalf("%s: %d pictures, %d errors decoding the intact stream", name, len(want.sums), want.errors)
			}
		}
	}
}

func TestVideoStreamsCoverage(t *testing.T) {
	var segOn, segKeep, golden, alt, hidden, parts int

	for name, frames := range videoStreams(t) {
		var d Decoder

		d.Threads = 1

		for _, f := range frames {
			if _, err := d.DecodeFrame(f); err != nil {
				t.Fatalf("%s: %v", name, err)
			}

			if d.seg.enabled {
				segOn++
			}

			if d.seg.enabled && !d.seg.updateMap {
				segKeep++
			}

			if !d.hdr.KeyFrame && d.refreshGolden {
				golden++
			}

			if !d.hdr.KeyFrame && d.refreshAlt {
				alt++
			}

			if !d.hdr.Show {
				hidden++
			}

			if d.numParts > 1 {
				parts++
			}
		}
	}

	t.Logf("segmentation on %d, map kept %d, golden refreshed %d, alt refreshed %d, hidden %d, partitioned %d",
		segOn, segKeep, golden, alt, hidden, parts)

	if golden == 0 || alt == 0 || hidden == 0 || parts == 0 {
		t.Errorf("the streams do not exercise every reference path")
	}
}

func countErrors(err error) int {
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		n := 0
		for _, e := range j.Unwrap() {
			n += countErrors(e)
		}

		return n
	}

	if err != nil {
		return 1
	}

	return 0
}
