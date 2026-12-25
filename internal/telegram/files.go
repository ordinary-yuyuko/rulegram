package telegram

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/go-telegram/bot"

	"github.com/madousho-ai/madoumaki/internal/material"
)

type FileStatus string

const (
	FileOK          FileStatus = "ok"
	FileTooLarge    FileStatus = "too_large"
	FileUnavailable FileStatus = "unavailable"
	FileFailed      FileStatus = "failed"
)

// The download client is separate from the bot's: the bot's client has a
// 1-minute timeout for long polling and follows redirects, so a download
// through it could hang that long or be led somewhere else.
var downloadClient = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// Errors returned here never carry the file URL or the library's error text:
// the URL contains the bot token, and *url.Error's text is the whole URL, so
// wrapping it would put the token into logs and traces.
func (c *Client) DownloadFile(ctx context.Context, f material.File, limit int64) ([]byte, FileStatus, error) {
	if f.Bytes > 0 && f.Bytes > limit {
		return nil, FileTooLarge, fmt.Errorf("file %s: snapshot size %d over limit %d", f.FileUniqueID, f.Bytes, limit)
	}
	info, err := c.Bot.GetFile(ctx, &bot.GetFileParams{FileID: f.FileID})
	if err = c.seen(err); err != nil {
		switch {
		case errors.Is(err, bot.ErrorBadRequest) && strings.Contains(err.Error(), "file is too big"):
			return nil, FileTooLarge, fmt.Errorf("file %s: getFile: file is too big", f.FileUniqueID)
		case errors.Is(err, bot.ErrorBadRequest):
			return nil, FileUnavailable, fmt.Errorf("file %s: getFile: bad request", f.FileUniqueID)
		case ctx.Err() != nil:
			return nil, FileFailed, fmt.Errorf("file %s: getFile: %w", f.FileUniqueID, ctx.Err())
		default:
			return nil, FileFailed, fmt.Errorf("file %s: getFile failed", f.FileUniqueID)
		}
	}
	if info.FileUniqueID != f.FileUniqueID {
		return nil, FileFailed, fmt.Errorf("file %s: getFile returned another file", f.FileUniqueID)
	}
	if info.FileSize > limit {
		return nil, FileTooLarge, fmt.Errorf("file %s: size %d over limit %d", f.FileUniqueID, info.FileSize, limit)
	}
	if !safeFilePath(info.FilePath) {
		return nil, FileFailed, fmt.Errorf("file %s: unusable file_path", f.FileUniqueID)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Bot.FileDownloadLink(info), nil)
	if err != nil {
		return nil, FileFailed, fmt.Errorf("file %s: build download request", f.FileUniqueID)
	}
	res, err := downloadClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, FileFailed, fmt.Errorf("file %s: download: %w", f.FileUniqueID, ctx.Err())
		}
		return nil, FileFailed, fmt.Errorf("file %s: download failed", f.FileUniqueID)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, FileFailed, fmt.Errorf("file %s: download status %d", f.FileUniqueID, res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, FileFailed, fmt.Errorf("file %s: read download", f.FileUniqueID)
	}
	if int64(len(data)) > limit {
		return nil, FileTooLarge, fmt.Errorf("file %s: download over limit %d", f.FileUniqueID, limit)
	}
	return data, FileOK, nil
}

func safeFilePath(p string) bool {
	return p != "" && !strings.HasPrefix(p, "/") && !strings.Contains(p, "..") && !strings.ContainsAny(p, "\\?#%:\x00\n\r")
}
