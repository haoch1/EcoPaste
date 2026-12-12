package native

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestDIBRoundtrip(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	img.Set(2, 1, color.RGBA{B: 255, A: 255})
	var p bytes.Buffer
	if err := png.Encode(&p, img); err != nil {
		t.Fatal(err)
	}
	dib, err := encodeDIB(p.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	data, err := decodeDIB(dib)
	if err != nil {
		t.Fatal(err)
	}
	got, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if got.At(0, 0) != img.At(0, 0) || got.At(2, 1) != img.At(2, 1) || got.At(0, 1) != (color.RGBA{255, 255, 255, 255}) {
		t.Fatal("row order, alpha or channel mismatch")
	}
	for i := range dib {
		if _, err := decodeDIB(dib[:i]); err == nil {
			t.Fatal("truncated bitmap accepted")
		}
	}
	le.PutUint32(dib[4:], 0x7fffffff)
	if _, err := decodeDIB(dib); err == nil {
		t.Fatal("oversized bitmap accepted")
	}
}
