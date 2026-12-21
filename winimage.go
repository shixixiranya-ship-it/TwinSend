package main

import (
	"bytes"
	"encoding/binary"
	"image/png"

	"golang.org/x/image/bmp"
)

// DIB starts after the 14 byte BMP file header. Build a bounded header for
// x/image, and publish CF_DIB as well as PNG for older Windows applications.
func fromDIB(d []byte) ([]byte, error) {
	if len(d) < 40 || len(d) > 100<<20 {
		return nil, errClip
	}
	le := binary.LittleEndian
	header := int(le.Uint32(d))
	if header != 40 && header != 108 && header != 124 || header > len(d) {
		return nil, errClip
	}
	bits := int(le.Uint16(d[14:]))
	if bits != 8 && bits != 24 && bits != 32 {
		return nil, errClip
	}
	offset := header
	if bits == 8 {
		n := int(le.Uint32(d[32:]))
		if n == 0 {
			n = 256
		}
		if n > 256 {
			return nil, errClip
		}
		offset += 4 * n
	}
	if offset >= len(d) {
		return nil, errClip
	}
	b := make([]byte, len(d)+14)
	copy(b, "BM")
	le.PutUint32(b[2:], uint32(len(b)))
	le.PutUint32(b[10:], uint32(offset+14))
	copy(b[14:], d)
	info, e := bmp.DecodeConfig(bytes.NewReader(b))
	if e != nil || info.Width <= 0 || info.Height <= 0 || info.Width > maxPixels/info.Height {
		return nil, errClip
	}
	img, e := bmp.Decode(bytes.NewReader(b))
	if e != nil {
		return nil, errClip
	}
	var out bytes.Buffer
	if png.Encode(&out, img) != nil || out.Len() > imageLimit {
		return nil, errClip
	}
	return out.Bytes(), nil
}

func asDIB(data []byte) ([]byte, error) {
	if !validClip(clip{kind: "image", data: data}) {
		return nil, errClip
	}
	img, e := png.Decode(bytes.NewReader(data))
	if e != nil {
		return nil, errClip
	}
	var buf bytes.Buffer
	if bmp.Encode(&buf, img) != nil || buf.Len() < 54 {
		return nil, errClip
	}
	return buf.Bytes()[14:], nil
}
