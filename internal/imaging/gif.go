package imaging

import (
	"bytes"
	"image"
	"image/gif"

	"golang.org/x/image/draw"
)

const (
	maxGIFFrames      = 1000
	maxGIFCanvas      = 4_000_000
	maxGIFTotalPixels = 32_000_000
)

func Frames(b []byte) (first, last Image, same bool, st Status) {
	format, st := checkConfig(b)
	if st != StatusOK {
		return Image{}, Image{}, false, st
	}
	if format != "gif" {
		return Image{}, Image{}, false, StatusDecodeFailed
	}
	if st := scanGIF(b); st != StatusOK {
		return Image{}, Image{}, false, st
	}
	g, err := gif.DecodeAll(bytes.NewReader(b))
	if err != nil || len(g.Image) == 0 {
		return Image{}, Image{}, false, StatusDecodeFailed
	}
	canvas := image.NewRGBA(image.Rect(0, 0, g.Config.Width, g.Config.Height))
	var firstFrame *image.RGBA
	n := len(g.Image)
	for i, f := range g.Image {
		var disposal byte
		if i < len(g.Disposal) {
			disposal = g.Disposal[i]
		}
		var prev *image.RGBA
		if disposal == gif.DisposalPrevious && i < n-1 {
			prev = clone(canvas)
		}
		draw.Draw(canvas, f.Bounds(), f, f.Bounds().Min, draw.Over)
		if i == 0 {
			firstFrame = clone(canvas)
		}
		if i == n-1 {
			break
		}
		switch disposal {
		case gif.DisposalBackground:
			draw.Draw(canvas, f.Bounds(), image.Transparent, image.Point{}, draw.Src)
		case gif.DisposalPrevious:
			canvas = prev
		}
	}
	if first, st = encode(firstFrame); st != StatusOK {
		return Image{}, Image{}, false, st
	}
	if last, st = encode(canvas); st != StatusOK {
		return Image{}, Image{}, false, st
	}
	return first, last, bytes.Equal(first.PNG, last.PNG), StatusOK
}

func clone(m *image.RGBA) *image.RGBA {
	c := *m
	c.Pix = bytes.Clone(m.Pix)
	return &c
}

// 解码前先扫块：gif.DecodeAll 一次展开所有帧，4 MiB 的 GIF 能展开成几十亿像素。
func scanGIF(b []byte) Status {
	if len(b) < 13 || (string(b[:6]) != "GIF87a" && string(b[:6]) != "GIF89a") {
		return StatusDecodeFailed
	}
	w, h := int64(le16(b[6:])), int64(le16(b[8:]))
	if w*h > maxGIFCanvas {
		return StatusTooLarge
	}
	p := 13
	if b[10]&0x80 != 0 {
		p += 3 << (b[10]&7 + 1)
	}
	frames, total := 0, int64(0)
	skipSubBlocks := func() bool {
		for p < len(b) {
			n := int(b[p])
			p += 1 + n
			if n == 0 {
				return p <= len(b)
			}
		}
		return false
	}
	for p < len(b) {
		switch b[p] {
		case 0x21:
			p += 2
			if !skipSubBlocks() {
				return StatusDecodeFailed
			}
		case 0x2C:
			if p+10 > len(b) {
				return StatusDecodeFailed
			}
			frames++
			total += int64(le16(b[p+5:])) * int64(le16(b[p+7:]))
			if frames > maxGIFFrames || total > maxGIFTotalPixels {
				return StatusTooLarge
			}
			packed := b[p+9]
			p += 10
			if packed&0x80 != 0 {
				p += 3 << (packed&7 + 1)
			}
			p++
			if !skipSubBlocks() {
				return StatusDecodeFailed
			}
		case 0x3B:
			return StatusOK
		default:
			return StatusDecodeFailed
		}
	}
	return StatusDecodeFailed
}

func le16(b []byte) uint16 { return uint16(b[0]) | uint16(b[1])<<8 }
