package imaging

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"testing"
)

var testPalette = color.Palette{
	color.RGBA{0, 0, 0, 0},
	color.RGBA{255, 0, 0, 255},
	color.RGBA{0, 255, 0, 255},
	color.RGBA{0, 0, 255, 255},
}

func frame(r image.Rectangle, idx uint8) *image.Paletted {
	p := image.NewPaletted(r, testPalette)
	for i := range p.Pix {
		p.Pix[i] = idx
	}
	return p
}

func encodeGIF(t *testing.T, frames []*image.Paletted, disposal []byte) []byte {
	t.Helper()
	g := &gif.GIF{
		Image:    frames,
		Delay:    make([]int, len(frames)),
		Disposal: disposal,
		Config:   image.Config{ColorModel: testPalette, Width: 100, Height: 100},
	}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, g); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func at(t *testing.T, im Image, x, y int) color.NRGBA {
	t.Helper()
	return color.NRGBAModel.Convert(decodeOut(t, im).At(x, y)).(color.NRGBA)
}

var (
	transparent = color.NRGBA{}
	red         = color.NRGBA{255, 0, 0, 255}
	green       = color.NRGBA{0, 255, 0, 255}
	blue        = color.NRGBA{0, 0, 255, 255}
)

func TestFramesDisposal(t *testing.T) {
	in := encodeGIF(t, []*image.Paletted{
		frame(image.Rect(0, 0, 100, 100), 1),
		frame(image.Rect(20, 20, 50, 50), 2),
		frame(image.Rect(60, 60, 90, 90), 3),
	}, []byte{gif.DisposalNone, gif.DisposalBackground, gif.DisposalPrevious})
	first, last, same, st := Frames(in)
	if st != StatusOK {
		t.Fatalf("status %q", st)
	}
	if same {
		t.Fatal("same = true")
	}
	if first.Width != 100 || first.Height != 100 || last.Width != 100 || last.Height != 100 {
		t.Fatalf("sizes %dx%d %dx%d", first.Width, first.Height, last.Width, last.Height)
	}
	want := []struct {
		im   Image
		x, y int
		c    color.NRGBA
	}{
		{first, 30, 30, red},
		{first, 70, 70, red},
		{last, 10, 10, red},
		{last, 30, 30, transparent},
		{last, 70, 70, blue},
	}
	for _, w := range want {
		if got := at(t, w.im, w.x, w.y); got != w.c {
			t.Errorf("(%d,%d) = %v, want %v", w.x, w.y, got, w.c)
		}
	}
}

func TestFramesPreviousRestores(t *testing.T) {
	in := encodeGIF(t, []*image.Paletted{
		frame(image.Rect(0, 0, 100, 100), 1),
		frame(image.Rect(20, 20, 50, 50), 2),
		frame(image.Rect(60, 60, 90, 90), 3),
		frame(image.Rect(0, 0, 1, 1), 1),
	}, []byte{gif.DisposalNone, gif.DisposalBackground, gif.DisposalPrevious, gif.DisposalNone})
	_, last, _, st := Frames(in)
	if st != StatusOK {
		t.Fatalf("status %q", st)
	}
	for _, w := range []struct {
		x, y int
		c    color.NRGBA
	}{{30, 30, transparent}, {70, 70, red}} {
		if got := at(t, last, w.x, w.y); got != w.c {
			t.Errorf("(%d,%d) = %v, want %v", w.x, w.y, got, w.c)
		}
	}
}

func TestFramesSingle(t *testing.T) {
	in := encodeGIF(t, []*image.Paletted{frame(image.Rect(0, 0, 100, 100), 2)}, []byte{gif.DisposalNone})
	first, last, same, st := Frames(in)
	if st != StatusOK || !same {
		t.Fatalf("status %q same %v", st, same)
	}
	if !bytes.Equal(first.PNG, last.PNG) || at(t, first, 50, 50) != green {
		t.Fatal("single frame mismatch")
	}
}

func headerOnlyGIF(w, h uint16, frames int, fw, fh uint16) []byte {
	var b bytes.Buffer
	b.WriteString("GIF89a")
	binary.Write(&b, binary.LittleEndian, [2]uint16{w, h})
	b.Write([]byte{0, 0, 0})
	for range frames {
		b.Write([]byte{0x21, 0xF9, 4, 0, 0, 0, 0, 0})
		b.WriteByte(0x2C)
		binary.Write(&b, binary.LittleEndian, [4]uint16{0, 0, fw, fh})
		b.Write([]byte{0, 2, 0})
	}
	b.WriteByte(0x3B)
	return b.Bytes()
}

func TestFramesLimits(t *testing.T) {
	cases := []struct {
		name string
		in   []byte
		want Status
	}{
		{"frames over", headerOnlyGIF(10, 10, 1001, 1, 1), StatusTooLarge},
		{"frames at", headerOnlyGIF(10, 10, 1000, 1, 1), StatusDecodeFailed},
		{"canvas over", headerOnlyGIF(2000, 2001, 1, 1, 1), StatusTooLarge},
		{"canvas at", headerOnlyGIF(2000, 2000, 1, 1, 1), StatusDecodeFailed},
		{"total over", headerOnlyGIF(2000, 2000, 9, 2000, 2000), StatusTooLarge},
		{"total at", headerOnlyGIF(2000, 2000, 8, 2000, 2000), StatusDecodeFailed},
	}
	for _, c := range cases {
		if _, _, _, st := Frames(c.in); st != c.want {
			t.Errorf("Frames %s: status %q, want %q", c.name, st, c.want)
		}
		if c.want == StatusTooLarge {
			if _, st := Normalize(c.in); st != StatusTooLarge {
				t.Errorf("Normalize %s: status %q", c.name, st)
			}
		}
	}
}

func TestFramesBadData(t *testing.T) {
	png := encodePNG(t, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	for _, in := range [][]byte{nil, []byte("GIF89a"), png} {
		if _, _, _, st := Frames(in); st != StatusDecodeFailed {
			t.Errorf("status %q", st)
		}
	}
}
