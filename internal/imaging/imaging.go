package imaging

import (
	"bytes"
	"image"
	_ "image/gif"  // registers the GIF decoder for image.Decode
	_ "image/jpeg" // registers the JPEG decoder for image.Decode
	"image/png"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // registers the WebP decoder for image.Decode
)

type Image struct {
	PNG           []byte
	Width, Height int
}

type Status string

const (
	StatusOK           Status = "ok"
	StatusTooLarge     Status = "too_large"
	StatusDecodeFailed Status = "decode_failed"
)

const (
	maxSide   = 512
	maxEdge   = 16384
	maxPixels = 16_000_000
)

func Normalize(b []byte) (Image, Status) {
	format, st := checkConfig(b)
	if st != StatusOK {
		return Image{}, st
	}
	if format == "gif" {
		if st := scanGIF(b); st != StatusOK {
			return Image{}, st
		}
	}
	src, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return Image{}, StatusDecodeFailed
	}
	return encode(src)
}

func checkConfig(b []byte) (string, Status) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return format, StatusDecodeFailed
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return format, StatusDecodeFailed
	}
	if cfg.Width > maxEdge || cfg.Height > maxEdge || int64(cfg.Width)*int64(cfg.Height) > maxPixels {
		return format, StatusTooLarge
	}
	return format, StatusOK
}

func fit(w, h int) (int, int) {
	m := max(w, h)
	if m <= maxSide {
		return w, h
	}
	return max(1, (w*maxSide+m/2)/m), max(1, (h*maxSide+m/2)/m)
}

func encode(src image.Image) (Image, Status) {
	b := src.Bounds()
	w, h := fit(b.Dx(), b.Dy())
	out := src
	if w != b.Dx() || h != b.Dy() {
		// 用 draw.Src 画到全透明的画布上：参考实现是 draw.Over 画到白底上，照抄会丢掉透明，而需求不要垫底色。
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
		out = dst
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, out); err != nil {
		return Image{}, StatusDecodeFailed
	}
	return Image{PNG: buf.Bytes(), Width: w, Height: h}, StatusOK
}
