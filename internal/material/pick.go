package material

const (
	MaxImageBytes    = 4 << 20
	photoMinLongSide = 512
)

const (
	KindPhoto         = "photo"
	KindSticker       = "sticker"
	KindThumbnail     = "thumbnail"
	KindGIFFirst      = "gif_first"
	KindGIFLast       = "gif_last"
	KindSenderAvatar  = "sender_avatar"
	KindChannelAvatar = "channel_avatar"
	KindChannelPost   = "channel_post"
)

type Pick struct {
	File   File
	Kind   string
	Frames bool
}

type Fallback = *Pick

func PickMedia(m Media) (Pick, Fallback, bool) {
	orig, hasOrig := fileByRole(m.Files, RoleOriginal)
	th, hasThumb := fileByRole(m.Files, RoleThumbnail)
	thumbPick := func() (Pick, Fallback, bool) {
		if !hasThumb {
			return Pick{}, nil, false
		}
		return Pick{File: th, Kind: KindThumbnail}, nil, true
	}
	switch m.Type {
	case "photo":
		f, ok := PickPhoto(m.Files)
		if !ok {
			return Pick{}, nil, false
		}
		return Pick{File: f, Kind: KindPhoto}, nil, true
	case "sticker":
		if m.Format == "" && hasOrig {
			return Pick{File: orig, Kind: KindSticker}, nil, true
		}
		if m.Format == "" {
			return Pick{}, nil, false
		}
		return thumbPick()
	case "animation":
		return thumbPick()
	case "document":
		if m.MimeType != "image/gif" || !hasOrig {
			return Pick{}, nil, false
		}
		if orig.Bytes > MaxImageBytes {
			return thumbPick()
		}
		var fb Fallback
		if hasThumb {
			fb = &Pick{File: th, Kind: KindThumbnail}
		}
		return Pick{File: orig, Kind: KindGIFFirst, Frames: true}, fb, true
	}
	return Pick{}, nil, false
}

func PickPhoto(sizes []File) (File, bool) {
	var best, largest File
	var haveBest, haveLargest bool
	for _, f := range sizes {
		if f.Role != RoleOriginal || f.Bytes > MaxImageBytes {
			continue
		}
		side := longSide(f)
		if side >= photoMinLongSide && (!haveBest || side < longSide(best)) {
			best, haveBest = f, true
		}
		if !haveLargest || side > longSide(largest) {
			largest, haveLargest = f, true
		}
	}
	if haveBest {
		return best, true
	}
	return largest, haveLargest
}

func longSide(f File) int {
	return max(f.Width, f.Height)
}

func fileByRole(files []File, role string) (File, bool) {
	for _, f := range files {
		if f.Role == role {
			return f, true
		}
	}
	return File{}, false
}

func PickOversized(m Media) (Pick, bool) {
	switch m.Type {
	case "photo":
		f, ok := LargestOversized(m.Files)
		return Pick{File: f, Kind: KindPhoto}, ok
	case "document":
		orig, hasOrig := fileByRole(m.Files, RoleOriginal)
		if _, hasThumb := fileByRole(m.Files, RoleThumbnail); m.MimeType == "image/gif" && hasOrig && !hasThumb && orig.Bytes > MaxImageBytes {
			return Pick{File: orig, Kind: KindGIFFirst}, true
		}
	}
	return Pick{}, false
}

func LargestOversized(sizes []File) (File, bool) {
	var largest File
	found := false
	for _, f := range sizes {
		if f.Role != RoleOriginal {
			continue
		}
		if f.Bytes <= MaxImageBytes {
			return File{}, false
		}
		if !found || longSide(f) > longSide(largest) {
			largest, found = f, true
		}
	}
	return largest, found
}
