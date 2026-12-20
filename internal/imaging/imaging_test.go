package imaging

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"testing"
)

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func decodeOut(t *testing.T, im Image) image.Image {
	t.Helper()
	got, err := png.Decode(bytes.NewReader(im.PNG))
	if err != nil {
		t.Fatalf("output is not PNG: %v", err)
	}
	if got.Bounds().Dx() != im.Width || got.Bounds().Dy() != im.Height {
		t.Fatalf("PNG %v, Image says %dx%d", got.Bounds(), im.Width, im.Height)
	}
	sum := sha256.Sum256(im.PNG)
	if im.Hash != hex.EncodeToString(sum[:]) {
		t.Fatalf("hash %q is not the SHA-256 of the PNG", im.Hash)
	}
	return got
}

func forgedPNG(w, h uint32) []byte {
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	ihdr := make([]byte, 17)
	copy(ihdr, "IHDR")
	binary.BigEndian.PutUint32(ihdr[4:], w)
	binary.BigEndian.PutUint32(ihdr[8:], h)
	ihdr[12], ihdr[13] = 8, 6
	binary.Write(&b, binary.BigEndian, uint32(13))
	b.Write(ihdr)
	binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(ihdr))
	return b.Bytes()
}

func TestNormalizeFormats(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 40, 30))
	for i := range src.Pix {
		src.Pix[i] = 200
	}
	var jb bytes.Buffer
	if err := jpeg.Encode(&jb, src, nil); err != nil {
		t.Fatal(err)
	}
	var gb bytes.Buffer
	if err := gif.Encode(&gb, src, nil); err != nil {
		t.Fatal(err)
	}
	// 来自 golang.org/x/image v0.48.0 的 testdata/blue-purple-pink.lossy.webp（150×100 有损 WebP）。
	webp, err := os.ReadFile("testdata/blue-purple-pink.lossy.webp")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		in   []byte
		w, h int
	}{
		{"jpeg", jb.Bytes(), 40, 30},
		{"png", encodePNG(t, src), 40, 30},
		{"gif", gb.Bytes(), 40, 30},
		{"webp", webp, 150, 100},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			im, st := Normalize(c.in)
			if st != StatusOK {
				t.Fatalf("status %q", st)
			}
			decodeOut(t, im)
			if im.Width != c.w || im.Height != c.h {
				t.Fatalf("got %dx%d, want %dx%d", im.Width, im.Height, c.w, c.h)
			}
		})
	}
}

func TestNormalizeResize(t *testing.T) {
	cases := []struct{ w, h, ww, wh int }{
		{1000, 600, 512, 307},
		{600, 1000, 307, 512},
		{1024, 1024, 512, 512},
		{5000, 3, 512, 1},
		{300, 200, 300, 200},
		{512, 100, 512, 100},
	}
	for _, c := range cases {
		im, st := Normalize(encodePNG(t, image.NewRGBA(image.Rect(0, 0, c.w, c.h))))
		if st != StatusOK {
			t.Fatalf("%dx%d: status %q", c.w, c.h, st)
		}
		decodeOut(t, im)
		if im.Width != c.ww || im.Height != c.wh {
			t.Errorf("%dx%d -> %dx%d, want %dx%d", c.w, c.h, im.Width, im.Height, c.ww, c.wh)
		}
	}
}

func TestNormalizeKeepsTransparency(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 1000, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 1000; x++ {
			if x < 500 {
				src.SetNRGBA(x, y, color.NRGBA{255, 0, 0, 0})
			} else {
				src.SetNRGBA(x, y, color.NRGBA{0, 0, 255, 255})
			}
		}
	}
	im, st := Normalize(encodePNG(t, src))
	if st != StatusOK {
		t.Fatalf("status %q", st)
	}
	out := decodeOut(t, im)
	for _, x := range []int{0, 10, 200} {
		if c := color.NRGBAModel.Convert(out.At(x, 10)).(color.NRGBA); c.A != 0 {
			t.Errorf("pixel (%d,10) = %v, want transparent", x, c)
		}
	}
	if c := color.NRGBAModel.Convert(out.At(500, 10)).(color.NRGBA); c != (color.NRGBA{0, 0, 255, 255}) {
		t.Errorf("pixel (500,10) = %v, want opaque blue", c)
	}
	for x := 0; x < im.Width; x++ {
		c := color.NRGBAModel.Convert(out.At(x, 10)).(color.NRGBA)
		if c.A != 0 && c.R != 0 {
			t.Fatalf("red bled into (%d,10): %v", x, c)
		}
	}
}

func TestNormalizeSizeLimits(t *testing.T) {
	cases := []struct {
		name string
		w, h uint32
		want Status
	}{
		{"huge", 20000, 20000, StatusTooLarge},
		{"edge 16385", 16385, 1, StatusTooLarge},
		{"edge 16384", 16384, 1, StatusDecodeFailed},
		{"pixels over", 4000, 4001, StatusTooLarge},
		{"pixels at", 4000, 4000, StatusDecodeFailed},
	}
	for _, c := range cases {
		if _, st := Normalize(forgedPNG(c.w, c.h)); st != c.want {
			t.Errorf("%s: status %q, want %q", c.name, st, c.want)
		}
	}
}

func TestNormalizeBadData(t *testing.T) {
	good := encodePNG(t, image.NewRGBA(image.Rect(0, 0, 10, 10)))
	for _, in := range [][]byte{nil, []byte("not an image"), good[:len(good)/2], []byte("BM\x00\x00")} {
		if _, st := Normalize(in); st != StatusDecodeFailed {
			t.Errorf("%q...: status %q", in[:min(len(in), 8)], st)
		}
	}
}

func TestNormalizeStable(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 700, 300))
	for i := range src.Pix {
		src.Pix[i] = byte(i * 7)
	}
	in := encodePNG(t, src)
	a, _ := Normalize(in)
	b, _ := Normalize(in)
	if !bytes.Equal(a.PNG, b.PNG) || a.Hash != b.Hash || a.Hash == "" {
		t.Fatal("same input gave different output")
	}
}
