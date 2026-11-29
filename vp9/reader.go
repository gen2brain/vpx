package vp9

import (
	"bufio"
	"encoding/binary"
	"io"
	"time"
)

const maxSample = 1 << 26

// Reader decodes an IVF file read from an io.Reader.
type Reader struct {
	// Decoder decodes the samples; set its options before the first Next.
	Decoder *Decoder

	// Width and Height are the frame size the IVF header declares.
	Width, Height int

	br     *bufio.Reader
	rate   int64
	scale  int64
	sample []byte
	times  []time.Duration
	base   int
	shown  *Picture
}

// NewReader reads the IVF header of r and returns a Reader for it.
func NewReader(r io.Reader) (*Reader, error) {
	m := &Reader{Decoder: &Decoder{}, br: bufio.NewReaderSize(r, 1<<16)}

	var h [32]byte
	if _, err := io.ReadFull(m.br, h[:]); err != nil {
		return nil, ErrInvalid
	}
	if string(h[:4]) != "DKIF" || string(h[8:12]) != "VP90" {
		return nil, ErrInvalid
	}
	m.Width = int(binary.LittleEndian.Uint16(h[12:]))
	m.Height = int(binary.LittleEndian.Uint16(h[14:]))
	m.rate = int64(binary.LittleEndian.Uint32(h[16:]))
	m.scale = int64(binary.LittleEndian.Uint32(h[20:]))
	if m.rate == 0 || m.scale == 0 {
		m.rate, m.scale = 30, 1
	}
	if n := int(binary.LittleEndian.Uint16(h[6:])); n > 32 {
		if _, err := m.br.Discard(n - 32); err != nil {
			return nil, ErrInvalid
		}
	}

	return m, nil
}

func (m *Reader) next() ([]byte, time.Duration, error) {
	var h [12]byte
	if _, err := io.ReadFull(m.br, h[:]); err != nil {
		if err == io.ErrUnexpectedEOF {
			return nil, 0, ErrInvalid
		}

		return nil, 0, err
	}
	size := binary.LittleEndian.Uint32(h[:])
	if size > maxSample {
		return nil, 0, ErrInvalid
	}
	n := int(size)
	if cap(m.sample) < n {
		m.sample = make([]byte, n)
	}
	m.sample = m.sample[:n]
	if _, err := io.ReadFull(m.br, m.sample); err != nil {
		return nil, 0, ErrInvalid
	}
	t := int64(binary.LittleEndian.Uint64(h[4:])) * m.scale

	return m.sample, time.Duration(t/m.rate)*time.Second + time.Duration(t%m.rate)*time.Second/time.Duration(m.rate), nil
}

// Next returns the next shown picture and its time, or io.EOF at the end; it releases the previous picture.
func (m *Reader) Next() (*Picture, time.Duration, error) {
	if m.shown != nil {
		m.shown.Release()
		m.shown = nil
	}
	for {
		p, err := m.Decoder.Receive()
		if err != nil {
			return nil, 0, err
		}
		if p != nil {
			var at time.Duration
			if i := p.Seq - m.base; i >= 0 && i < len(m.times) {
				at = m.times[i]
				m.times, m.base = m.times[i:], p.Seq
			}
			m.shown = p

			return p, at, nil
		}
		s, at, err := m.next()
		if err != nil {
			return nil, 0, err
		}
		m.times = append(m.times, at)
		if err := m.Decoder.Send(s); err != nil {
			return nil, 0, err
		}
	}
}
