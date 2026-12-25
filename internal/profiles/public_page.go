package profiles

import (
	"context"
	"encoding/json"

	"github.com/madousho-ai/madoumaki/internal/tmepage"
)

type PageFetcher interface {
	Fetch(ctx context.Context, url string) (tmepage.Page, tmepage.Status)
}

type PublicPage struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Extra       string `json:"extra"`
	Kind        string `json:"kind"`
}

type PublicPageFetcher struct{ Pages PageFetcher }

func (f PublicPageFetcher) Fetch(ctx context.Context, _ int64, target string) (json.RawMessage, string) {
	p, status := f.Pages.Fetch(ctx, target)
	if status != tmepage.StatusOK {
		return nil, string(status)
	}
	b, err := json.Marshal(PublicPage{Title: p.Title, Description: p.Description, Extra: p.Extra, Kind: p.Kind})
	if err != nil {
		return nil, StatusFailed
	}
	return b, StatusOK
}
