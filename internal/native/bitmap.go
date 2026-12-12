package native

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/draw"
	"image/png"

	"github.com/haoch1/EcoPaste/internal/clipboard"
)

var le = binary.LittleEndian

// Decode the uncompressed clipboard DIBs used by Snipping Tool, Paint and
// browsers. A negative height marks rows stored top-down. Validate every
// offset before allocating pixels. BI_RGB's fourth byte is reserved.
func decodeDIB(data []byte) ([]byte, error) {
	if len(data) < 40 {
		return nil, clipboard.ErrImage
	}
	header := int(le.Uint32(data))
	if header < 40 || header > len(data) {
		return nil, clipboard.ErrImage
	}
	w, h := int(int32(le.Uint32(data[4:]))), int(int32(le.Uint32(data[8:])))
	topDown := h < 0
	if topDown {
		h = -h
	}
	bpp := int(le.Uint16(data[14:]))
	comp := le.Uint32(data[16:])
	if !clipboard.ValidSize(w, h) || le.Uint16(data[12:]) != 1 || (bpp != 24 && bpp != 32) || (comp != 0 && comp != 3) {
		return nil, clipboard.ErrImage
	}
	offset := header + int(le.Uint32(data[32:]))*4
	alpha := false
	if comp == 3 {
		if len(data) < 52 || le.Uint32(data[40:]) != 0xff0000 || le.Uint32(data[44:]) != 0xff00 || le.Uint32(data[48:]) != 0xff {
			return nil, clipboard.ErrImage
		}
		if header == 40 {
			offset += 12
		}
		alpha = bpp == 32 && header >= 56 && le.Uint32(data[52:]) == 0xff000000
	}
	stride := ((w*bpp + 31) / 32) * 4
	if offset < 40 || offset > len(data) || h > (len(data)-offset)/stride {
		return nil, clipboard.ErrImage
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		src := y
		if !topDown {
			src = h - 1 - y
		}
		line := data[offset+src*stride:]
		out := img.Pix[y*img.Stride:]
		for x := 0; x < w; x++ {
			i, j := x*(bpp/8), 4*x
			out[j], out[j+1], out[j+2], out[j+3] = line[i+2], line[i+1], line[i], 255
			if alpha {
				out[j+3] = line[i+3]
			}
		}
	}
	var buf bytes.Buffer
	err := png.Encode(&buf, img)
	return buf.Bytes(), err
}

// Put a 24-bit, white-composited fallback beside the original PNG. Older
// Win32 applications can paste this even if they ignore registered PNGs.
func encodeDIB(data []byte) ([]byte, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || !clipboard.ValidSize(cfg.Width, cfg.Height) {
		return nil, clipboard.ErrImage
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, clipboard.ErrImage
	}
	w, h := cfg.Width, cfg.Height
	stride := (3*w + 3) &^ 3
	data = make([]byte, 40+stride*h)
	le.PutUint32(data, 40)
	le.PutUint32(data[4:], uint32(w))
	le.PutUint32(data[8:], uint32(h))
	le.PutUint16(data[12:], 1)
	le.PutUint16(data[14:], 24)
	le.PutUint32(data[20:], uint32(stride*h))
	row := image.NewRGBA(image.Rect(0, 0, w, 1))
	for y := 0; y < h; y++ {
		draw.Draw(row, row.Bounds(), image.White, image.Point{}, draw.Src)
		draw.Draw(row, row.Bounds(), img, image.Pt(0, y), draw.Over)
		line := data[40+(h-y-1)*stride:]
		for x := 0; x < w; x++ {
			i, j := 4*x, 3*x
			line[j], line[j+1], line[j+2] = row.Pix[i+2], row.Pix[i+1], row.Pix[i]
		}
	}
	return data, nil
}
