package runner

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/madousho-ai/madoumaki/internal/enrich"
	"github.com/madousho-ai/madoumaki/internal/imaging"
	"github.com/madousho-ai/madoumaki/internal/llmclient"
	"github.com/madousho-ai/madoumaki/internal/llmupstreams"
	"github.com/madousho-ai/madoumaki/internal/material"
	"github.com/madousho-ai/madoumaki/internal/nodes"
	"github.com/madousho-ai/madoumaki/internal/profiles"
	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/telegram"
)

func newImageRef() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "img_" + hex.EncodeToString(b[:])
}

type imageUse struct {
	key   string
	owner string
	media *int
	res   []enrich.ImageResult
}

func (e *env) enrichImages(ctx context.Context, snap material.Snapshot, blocks []string, ref llmupstreams.LLMUpstreamRef, ch *enrich.ChannelResult, out *nodes.Enriched) {
	if e.r.o.LLMUpstreams == nil {
		out.NoImages = nodes.ReasonLLMUpstreamDisallowsImages
		return
	}
	if ok, err := e.r.o.LLMUpstreams.AcceptsImages(ctx, e.groupID, ref); err != nil || !ok {
		out.NoImages = nodes.ReasonLLMUpstreamDisallowsImages
		return
	}
	out.Used = map[string]string{}
	s := e.task.session
	if s == nil {
		return
	}
	var uses []imageUse
	if slices.Contains(blocks, material.BlockSender) {
		uses = append(uses, e.senderImages(ctx, snap, s, ch)...)
	}
	if slices.Contains(blocks, material.BlockMessage) && e.snap.Message != nil && snap.Message.ID == e.snap.Message.ID {
		uses = append(uses, messageImages(ctx, snap, s)...)
	}
	if len(uses) == 0 {
		return
	}
	base, _ := material.Render(snap, blocks, out.Extra)
	taken := map[string]bool{}
	newRef := func() string {
		for {
			r := e.r.o.ImageRef()
			if !taken[r] && !strings.Contains(string(base), r) {
				taken[r] = true
				return r
			}
		}
	}
	refs := map[string]material.ImageRefs{}
	for _, u := range uses {
		for _, r := range u.res {
			id := e.imageEntry(u, r)
			if r.Status != enrich.StatusImageOK || r.Image == nil {
				continue
			}
			name := newRef()
			out.Used[name] = id
			out.Images = append(out.Images, llmclient.Image{Ref: name, PNG: r.Image.PNG})
			key := u.key
			if key == "" {
				key = r.FileUniqueID
			}
			ir := refs[key]
			switch r.Kind {
			case material.KindGIFFirst:
				ir.Image, ir.Frames = name, true
			case material.KindGIFLast:
				ir.Last, ir.Frames = name, true
			default:
				ir.Image = name
				ir.Thumbnail = r.Kind == material.KindThumbnail
			}
			refs[key] = ir
		}
	}
	if len(out.Images) == 0 {
		return
	}
	out.Extra.Images = refs
	mat, err := material.Render(snap, blocks, out.Extra)
	if err != nil {
		return
	}
	pos := map[string]int{}
	for _, img := range out.Images {
		pos[img.Ref] = strings.Index(string(mat), `"`+img.Ref+`"`)
	}
	sort.SliceStable(out.Images, func(a, b int) bool { return pos[out.Images[a].Ref] < pos[out.Images[b].Ref] })
}

func (e *env) senderImages(ctx context.Context, snap material.Snapshot, s *enrich.Session, ch *enrich.ChannelResult) []imageUse {
	var uses []imageUse
	if av := e.senderAvatar(ctx, snap); av != nil {
		p := material.Pick{File: material.File{Role: material.RoleOriginal, FileID: av.FileID, FileUniqueID: av.FileUniqueID},
			Kind: material.KindSenderAvatar}
		uses = append(uses, imageUse{key: material.ImageSenderAvatar, owner: records.ImageOwnerSender, res: s.Image(ctx, p, nil)})
	}
	if ch != nil && ch.Avatar != nil && ch.Avatar.FileUniqueID != "" {
		p := material.Pick{File: material.File{Role: material.RoleOriginal, FileID: ch.Avatar.FileID, FileUniqueID: ch.Avatar.FileUniqueID},
			Kind: material.KindChannelAvatar}
		uses = append(uses, imageUse{key: material.ImageChannelAvatar, owner: records.ImageOwnerSender, res: s.Image(ctx, p, nil)})
	}
	if ch != nil && ch.Post != nil && len(ch.Post.Photo) > 0 {
		files := make([]material.File, 0, len(ch.Post.Photo))
		for _, ps := range ch.Post.Photo {
			files = append(files, material.File{Role: material.RoleOriginal, FileID: ps.FileID, FileUniqueID: ps.FileUniqueID,
				Width: ps.Width, Height: ps.Height, Bytes: int64(ps.FileSize)})
		}
		if f, ok := material.PickPhoto(files); ok {
			p := material.Pick{File: f, Kind: material.KindChannelPost}
			uses = append(uses, imageUse{key: material.ImageChannelPost, owner: records.ImageOwnerSender, res: s.Image(ctx, p, nil)})
		} else if f, ok := material.LargestOversized(files); ok {
			uses = append(uses, imageUse{key: material.ImageChannelPost, owner: records.ImageOwnerSender, res: tooLarge(f, material.KindChannelPost)})
		}
	}
	return uses
}

func messageImages(ctx context.Context, snap material.Snapshot, s *enrich.Session) []imageUse {
	var uses []imageUse
	for i, m := range snap.Message.Media {
		p, fb, ok := material.PickMedia(m)
		if !ok {
			if big, ok := material.PickOversized(m); ok {
				uses = append(uses, imageUse{owner: records.ImageOwnerMessage, media: &i, res: tooLarge(big.File, big.Kind)})
			}
			continue
		}
		uses = append(uses, imageUse{owner: records.ImageOwnerMessage, media: &i, res: s.Image(ctx, p, fb)})
	}
	return uses
}

func (e *env) senderAvatar(ctx context.Context, snap material.Snapshot) *profiles.File {
	target := nodes.SenderTarget(snap)
	if target == 0 || e.task.session == nil {
		return nil
	}
	res := e.task.session.Sender(ctx, target)
	e.recordUse(records.ProfileUse{Kind: string(profiles.KindSender), Target: strconv64(target), Source: res.Source,
		FetchedAt: res.FetchedAt.UTC(), Status: res.Status})
	if res.Avatar == nil || res.Avatar.FileUniqueID == "" {
		return nil
	}
	return res.Avatar
}

func (e *env) imageEntry(u imageUse, r enrich.ImageResult) string {
	for _, it := range e.tr.Images {
		if it.FileUniqueID == r.FileUniqueID && it.Kind == r.Kind {
			return it.ID
		}
	}
	it := records.ImageEntry{ID: "i" + strconv64(int64(len(e.tr.Images)+1)), Kind: r.Kind, Owner: u.owner, Media: u.media,
		FileID: r.FileID, FileUniqueID: r.FileUniqueID, Status: r.Status}
	if r.Status == enrich.StatusImageOK && r.Image != nil {
		w, h, n := r.Image.Width, r.Image.Height, int64(len(r.Image.PNG))
		it.Width, it.Height, it.Bytes = &w, &h, &n
		if r.Key != "" {
			it.Key = &r.Key
		}
		if e.pngs == nil {
			e.pngs = map[string]*imaging.Image{}
		}
		e.pngs[it.ID] = r.Image
		if r.Pooled {
			if e.pooled == nil {
				e.pooled = map[string]bool{}
			}
			e.pooled[it.ID] = true
		}
	}
	e.tr.Images = append(e.tr.Images, it)
	return it.ID
}

func tooLarge(f material.File, kind string) []enrich.ImageResult {
	return []enrich.ImageResult{{Kind: kind, FileID: f.FileID, FileUniqueID: f.FileUniqueID, Status: string(telegram.FileTooLarge)}}
}

func strconv64(n int64) string { return strconv.FormatInt(n, 10) }
