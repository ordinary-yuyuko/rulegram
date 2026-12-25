package enrich

import (
	"context"

	"github.com/madousho-ai/madoumaki/internal/imaging"
	"github.com/madousho-ai/madoumaki/internal/material"
	"github.com/madousho-ai/madoumaki/internal/telegram"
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
	Pooled       bool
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
	rs, oversize := x.poolImage(ctx, p)
	if len(rs) == 0 {
		rs = x.fetchImage(ctx, p, fb, oversize)
	}
	x.images[uid] = rs
	return append([]ImageResult(nil), rs...)
}

func (x *Session) poolImage(ctx context.Context, p material.Pick) ([]ImageResult, bool) {
	if x.o.Pool == nil {
		return nil, false
	}
	imgs, oversize := x.o.Pool.Lookup(ctx, p.File.FileUniqueID, p.Frames, !x.readOnly)
	var out []ImageResult
	for i := range imgs {
		kind := p.Kind
		if p.Frames {
			kind = material.KindGIFFirst
			if i > 0 {
				kind = material.KindGIFLast
			}
		}
		r := ImageResult{Kind: kind, FileID: p.File.FileID, FileUniqueID: p.File.FileUniqueID, Image: &imgs[i], Status: StatusImageOK, Source: SourcePool, Pooled: true}
		r.Key, _ = material.ImageKey(r.FileUniqueID, kind)
		out = append(out, r)
	}
	return out, oversize
}

func (x *Session) markOversize(ctx context.Context, f material.File) {
	if x.o.Pool != nil && !x.readOnly {
		_ = x.o.Pool.MarkOversize(ctx, f.FileUniqueID)
	}
}

func (x *Session) fetchImage(ctx context.Context, p material.Pick, fb material.Fallback, oversize bool) []ImageResult {
	res := func(pk material.Pick, kind, status string, img *imaging.Image) ImageResult {
		r := ImageResult{Kind: kind, FileID: pk.File.FileID, FileUniqueID: pk.File.FileUniqueID, Image: img, Status: status, Source: SourceFetched}
		if status == StatusImageOK {
			r.Key, _ = material.ImageKey(r.FileUniqueID, kind)
		}
		return r
	}
	var b []byte
	st := string(telegram.FileTooLarge)
	if !oversize {
		if b, st = x.download(ctx, p.File); st == string(telegram.FileTooLarge) {
			x.markOversize(ctx, p.File)
		}
	}
	if p.Frames {
		if st == string(telegram.FileTooLarge) && fb != nil {
			return x.Image(ctx, *fb, nil)
		}
		if st != StatusImageOK {
			return []ImageResult{res(p, material.KindGIFFirst, st, nil)}
		}
		first, last, same, ist := imaging.Frames(b)
		if ist == imaging.StatusTooLarge {
			x.markOversize(ctx, p.File)
		}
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
	if ist == imaging.StatusTooLarge {
		x.markOversize(ctx, p.File)
	}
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
	if x.o.Bots == nil {
		return nil, string(telegram.FileFailed)
	}
	tg, err := x.o.Bots.ForBot(ctx, x.botID)
	if err != nil {
		return nil, string(telegram.FileFailed)
	}
	ctx, cancel := context.WithTimeout(ctx, left)
	defer cancel()
	start := x.o.Clock()
	b, st, _ := tg.DownloadFile(ctx, f, x.o.ImageLimit)
	x.downloads.Spend(x.o.Clock().Sub(start))
	return b, string(st)
}
