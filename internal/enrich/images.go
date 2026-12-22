package enrich

import (
	"context"

	"github.com/ordinary-yuyuko/rulegram/internal/imaging"
	"github.com/ordinary-yuyuko/rulegram/internal/material"
	"github.com/ordinary-yuyuko/rulegram/internal/telegram"
)

const StatusImageOK = "ok"

type ImageResult struct {
	Kind         string
	FileID       string
	FileUniqueID string
	Key          string
	Image        *imaging.Image
	Status       string
	Source       string
}

func (x *Session) Image(ctx context.Context, p material.Pick, fb material.Fallback) []ImageResult {
	uid := p.File.FileUniqueID
	if rs, ok := x.seed.Images[uid]; ok {
		out := append([]ImageResult(nil), rs...)
		for i := range out {
			out[i].Source = SourceSample
		}
		return out
	}
	if rs, ok := x.images[uid]; ok {
		out := append([]ImageResult(nil), rs...)
		for i := range out {
			out[i].Source = SourceTask
		}
		return out
	}
	rs := x.fetchImage(ctx, p, fb)
	x.images[uid] = rs
	return append([]ImageResult(nil), rs...)
}

func (x *Session) fetchImage(ctx context.Context, p material.Pick, fb material.Fallback) []ImageResult {
	res := func(pk material.Pick, kind, status string, img *imaging.Image) ImageResult {
		r := ImageResult{Kind: kind, FileID: pk.File.FileID, FileUniqueID: pk.File.FileUniqueID, Image: img, Status: status, Source: SourceFetched}
		if status == StatusImageOK {
			r.Key, _ = material.ImageKey(r.FileUniqueID, kind)
		}
		return r
	}
	b, st := x.download(ctx, p.File)
	if p.Frames {
		if st == string(telegram.FileTooLarge) && fb != nil {
			return x.Image(ctx, *fb, nil)
		}
		if st != StatusImageOK {
			return []ImageResult{res(p, material.KindGIFFirst, st, nil)}
		}
		first, last, same, ist := imaging.Frames(b)
		if ist == imaging.StatusTooLarge && fb != nil {
			return x.Image(ctx, *fb, nil)
		}
		if ist != imaging.StatusOK {
			return []ImageResult{res(p, material.KindGIFFirst, string(ist), nil)}
		}
		out := []ImageResult{res(p, material.KindGIFFirst, StatusImageOK, &first)}
		if !same {
			out = append(out, res(p, material.KindGIFLast, StatusImageOK, &last))
		}
		return out
	}
	if st != StatusImageOK {
		return []ImageResult{res(p, p.Kind, st, nil)}
	}
	img, ist := imaging.Normalize(b)
	if ist != imaging.StatusOK {
		return []ImageResult{res(p, p.Kind, string(ist), nil)}
	}
	return []ImageResult{res(p, p.Kind, StatusImageOK, &img)}
}

func (x *Session) download(ctx context.Context, f material.File) ([]byte, string) {
	left, ok := x.downloads.Take()
	if !ok {
		return nil, StatusOverBudget
	}
	if x.o.Telegram == nil {
		return nil, string(telegram.FileFailed)
	}
	ctx, cancel := context.WithTimeout(ctx, left)
	defer cancel()
	start := x.o.Clock()
	b, st, _ := x.o.Telegram.DownloadFile(ctx, f, x.o.ImageLimit)
	x.downloads.Spend(x.o.Clock().Sub(start))
	return b, string(st)
}
