package material

import "testing"

func orig(id string, w, h int, b int64) File {
	return File{Role: RoleOriginal, FileID: id, FileUniqueID: "u" + id, Width: w, Height: h, Bytes: b}
}

func thumb(id string) File {
	return File{Role: RoleThumbnail, FileID: id, FileUniqueID: "u" + id, Width: 320, Height: 320}
}

func TestPickPhoto(t *testing.T) {
	for _, tc := range []struct {
		name  string
		sizes []File
		want  string
		ok    bool
	}{
		{"smallest not under 512", []File{orig("s", 90, 60, 1), orig("m", 320, 640, 1), orig("l", 1280, 960, 1)}, "m", true},
		{"exactly 512", []File{orig("a", 512, 300, 1), orig("b", 800, 600, 1)}, "a", true},
		{"all under 512 takes largest", []File{orig("s", 90, 60, 1), orig("m", 320, 240, 1)}, "m", true},
		{"over 4 MiB skipped", []File{orig("s", 90, 60, 1), orig("m", 640, 480, 4<<20+1), orig("l", 1280, 960, 5<<20)}, "s", true},
		{"exactly 4 MiB allowed", []File{orig("m", 640, 480, 4<<20)}, "m", true},
		{"zero bytes is not over", []File{orig("m", 640, 480, 0), orig("l", 1280, 960, 0)}, "m", true},
		{"all over 4 MiB", []File{orig("l", 1280, 960, 5<<20)}, "", false},
		{"none", nil, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, ok := PickPhoto(tc.sizes)
			if ok != tc.ok || (ok && f.FileID != tc.want) {
				t.Fatalf("got %+v %v, want %q %v", f, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestPickMedia(t *testing.T) {
	gif := orig("g", 400, 300, 1000)
	bigGIF := orig("g", 400, 300, 4<<20+1)
	for _, tc := range []struct {
		name     string
		m        Media
		file     string
		kind     string
		frames   bool
		fallback string
		ok       bool
	}{
		{"photo", Media{Type: "photo", Files: []File{orig("s", 90, 60, 1), orig("l", 1280, 960, 1)}}, "l", KindPhoto, false, "", true},
		{"static sticker", Media{Type: "sticker", Files: []File{orig("o", 512, 512, 1), thumb("t")}}, "o", KindSticker, false, "", true},
		{"animated sticker", Media{Type: "sticker", Format: StickerAnimated, Files: []File{orig("o", 512, 512, 1), thumb("t")}}, "t", KindThumbnail, false, "", true},
		{"video sticker", Media{Type: "sticker", Format: StickerVideo, Files: []File{orig("o", 512, 512, 1), thumb("t")}}, "t", KindThumbnail, false, "", true},
		{"animated sticker without thumbnail", Media{Type: "sticker", Format: StickerAnimated, Files: []File{orig("o", 512, 512, 1)}}, "", "", false, "", false},
		{"mp4 animation", Media{Type: "animation", MimeType: "video/mp4", Files: []File{orig("o", 400, 300, 1), thumb("t")}}, "t", KindThumbnail, false, "", true},
		{"mp4 animation without thumbnail", Media{Type: "animation", Files: []File{orig("o", 400, 300, 1)}}, "", "", false, "", false},
		{"gif document", Media{Type: "document", MimeType: "image/gif", Files: []File{gif, thumb("t")}}, "g", KindGIFFirst, true, "t", true},
		{"gif document without thumbnail", Media{Type: "document", MimeType: "image/gif", Files: []File{gif}}, "g", KindGIFFirst, true, "", true},
		{"gif over 4 MiB falls back", Media{Type: "document", MimeType: "image/gif", Files: []File{bigGIF, thumb("t")}}, "t", KindThumbnail, false, "", true},
		{"gif over 4 MiB without thumbnail", Media{Type: "document", MimeType: "image/gif", Files: []File{bigGIF}}, "", "", false, "", false},
		{"document without files", Media{Type: "document", MimeType: "image/gif"}, "", "", false, "", false},
		{"video", Media{Type: "video"}, "", "", false, "", false},
		{"old snapshot photo", Media{Type: "photo"}, "", "", false, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, fb, ok := PickMedia(tc.m)
			if ok != tc.ok {
				t.Fatalf("ok = %v", ok)
			}
			if !ok {
				return
			}
			if p.File.FileID != tc.file || p.Kind != tc.kind || p.Frames != tc.frames {
				t.Fatalf("pick = %+v", p)
			}
			switch {
			case tc.fallback == "" && fb != nil:
				t.Fatalf("fallback = %+v", fb)
			case tc.fallback != "" && (fb == nil || fb.File.FileID != tc.fallback || fb.Kind != KindThumbnail || fb.Frames):
				t.Fatalf("fallback = %+v", fb)
			}
		})
	}
}

func TestPickOversized(t *testing.T) {
	big := orig("l", 1280, 960, 5<<20)
	for _, tc := range []struct {
		name string
		m    Media
		want string
		kind string
		ok   bool
	}{
		{"photo all over", Media{Type: "photo", Files: []File{orig("m", 640, 480, 4<<20+1), big}}, "l", KindPhoto, true},
		{"photo fits", Media{Type: "photo", Files: []File{orig("s", 90, 60, 1), big}}, "", "", false},
		{"photo none", Media{Type: "photo"}, "", "", false},
		{"gif big no thumb", Media{Type: "document", MimeType: "image/gif", Files: []File{orig("g", 400, 300, 4<<20+1)}}, "g", KindGIFFirst, true},
		{"gif big with thumb", Media{Type: "document", MimeType: "image/gif", Files: []File{orig("g", 400, 300, 4<<20+1), thumb("t")}}, "", "", false},
		{"gif small", Media{Type: "document", MimeType: "image/gif", Files: []File{orig("g", 400, 300, 1)}}, "", "", false},
		{"pdf big", Media{Type: "document", MimeType: "application/pdf", Files: []File{big}}, "", "", false},
		{"video", Media{Type: "video", Files: []File{big}}, "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, ok := PickOversized(tc.m)
			if ok != tc.ok || (ok && (p.File.FileID != tc.want || p.Kind != tc.kind)) {
				t.Fatalf("got %+v %v", p, ok)
			}
		})
	}
	if f, ok := LargestOversized([]File{orig("m", 640, 480, 4<<20+1), big}); !ok || f.FileID != "l" {
		t.Fatalf("largest %+v %v", f, ok)
	}
	if _, ok := LargestOversized([]File{orig("s", 90, 60, 1), big}); ok {
		t.Fatal("fits")
	}
}
