package vp9

func splitSuperframe(data []byte) ([][]byte, error) {
	if len(data) == 0 {
		return nil, ErrInvalid
	}
	marker := data[len(data)-1]
	if marker&0xe0 != 0xc0 {
		return [][]byte{data}, nil
	}
	frames := int(marker&7) + 1
	mag := int(marker>>3&3) + 1
	size := 2 + mag*frames
	if len(data) < size || data[len(data)-size] != marker {
		return nil, ErrInvalid
	}
	idx := data[len(data)-size+1:]
	out := make([][]byte, 0, frames)
	off := 0
	for i := range frames {
		var size uint64
		for j := range mag {
			size |= uint64(idx[i*mag+j]) << (8 * j)
		}
		if size > uint64(len(data)-off) {
			return nil, ErrInvalid
		}
		n := int(size)
		if n > 0 {
			out = append(out, data[off:off+n])
		}
		off += n
	}

	return out, nil
}
