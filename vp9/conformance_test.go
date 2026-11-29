package vp9

import (
	"bufio"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const conformanceBaseline = 334

const clipFrames = 300

func pictureMD5(p *Picture) string {
	h := md5.New()
	bpp := 1
	if p.BitDepth > 8 {
		bpp = 2
	}
	for i := range 3 {
		w, hh := p.Width, p.Height
		if i > 0 {
			switch p.Layout {
			case 420:
				w, hh = (w+1)>>1, (hh+1)>>1
			case 422:
				w = (w + 1) >> 1
			case 440:
				hh = (hh + 1) >> 1
			}
		}
		for y := range hh {
			h.Write(p.Data[i][y*p.Stride[i] : y*p.Stride[i]+w*bpp])
		}
	}

	return hex.EncodeToString(h.Sum(nil))
}

func readMD5s(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []string
	s := bufio.NewScanner(f)
	for s.Scan() {
		if fields := strings.Fields(s.Text()); len(fields) > 0 {
			out = append(out, fields[0])
		}
	}

	return out, s.Err()
}

type vector struct {
	name string
	ivf  string
	md5  string
}

func conformanceVectors(t *testing.T) []vector {
	dir := os.Getenv("CONFORMANCE_DIR")
	if dir == "" {
		t.Skip("CONFORMANCE_DIR not set")
	}
	var out []vector
	for _, suite := range []string{"VP9-TEST-VECTORS", "VP9-TEST-VECTORS-HIGH"} {
		entries, _ := os.ReadDir(filepath.Join(dir, suite))
		for _, e := range entries {
			name := e.Name()
			base := filepath.Join(dir, suite, name)
			v := vector{name: name, md5: filepath.Join(base, name+".md5")}
			switch {
			case strings.HasSuffix(name, ".ivf"):
				v.ivf = filepath.Join(base, name)
			case strings.HasSuffix(name, ".webm"):
				v.ivf = filepath.Join(base, strings.TrimSuffix(name, ".webm")+".ivf")
			default:
				continue
			}
			if only := os.Getenv("VP9_VECTOR"); only != "" && !strings.Contains(name, only) {
				continue
			}
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		t.Skip("no vectors under CONFORMANCE_DIR")
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })

	return out
}

func decodeVector(v vector) (int, int, error) {
	want, err := readMD5s(v.md5)
	if err != nil {
		return 0, 0, err
	}
	if len(want) > 1000 {
		want = want[:clipFrames]
	}
	f, err := os.Open(v.ivf)
	if err != nil {
		return 0, len(want), err
	}
	defer f.Close()
	r, err := NewReader(f)
	if err != nil {
		return 0, len(want), err
	}
	n := 0
	for {
		p, _, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return n, len(want), err
		}
		if n >= len(want) {
			if len(want) == clipFrames {
				break
			}

			return n, len(want), nil
		}
		if pictureMD5(p) != want[n] {
			return n, len(want), nil
		}
		n++
	}

	return n, len(want), nil
}

func TestConformance(t *testing.T) {
	vectors := conformanceVectors(t)
	exact := 0
	for _, v := range vectors {
		good, total, err := decodeVector(v)
		switch {
		case err != nil:
			t.Logf("%s: %d/%d frames, %v", v.name, good, total, err)
		case good != total:
			t.Logf("%s: first mismatch at frame %d of %d", v.name, good, total)
		default:
			exact++
		}
	}
	t.Logf("exact=%d/%d", exact, len(vectors))
	if exact < conformanceBaseline && os.Getenv("VP9_VECTOR") == "" {
		t.Errorf("exact=%d, baseline %d", exact, conformanceBaseline)
	}
}
