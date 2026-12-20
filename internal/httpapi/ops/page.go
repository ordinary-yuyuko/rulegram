package ops

import (
	"encoding/base64"
	"encoding/json"

	"github.com/danielgtaylor/huma/v2"
)

type PageInput struct {
	Cursor string `query:"cursor" doc:"Opaque cursor from next_cursor of the previous page"`
	Limit  int    `query:"limit" default:"50" minimum:"1" maximum:"100"`
}

type PageNumberInput struct {
	Page  int `query:"page" default:"1" minimum:"1" maximum:"1000000" doc:"1-based page number"`
	Limit int `query:"limit" default:"50" minimum:"1" maximum:"100"`
}

func (in PageNumberInput) Offset() int { return (in.Page - 1) * in.Limit }

type NumberedPage[T any] struct {
	Items []T   `json:"items"`
	Total int64 `json:"total" doc:"Number of items matching the filters across all pages"`
}

type Page[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor" nullable:"true"`
}

// EncodeCursor turns a sort key into an opaque cursor.
func EncodeCursor(key any) (*string, error) {
	b, err := json.Marshal(key)
	if err != nil {
		return nil, err
	}
	s := base64.RawURLEncoding.EncodeToString(b)
	return &s, nil
}

// DecodeCursor fills key from cursor; an empty cursor leaves key untouched and reports false.
func DecodeCursor(cursor string, key any) (bool, error) {
	if cursor == "" {
		return false, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil || json.Unmarshal(b, key) != nil {
		return false, huma.Error400BadRequest("invalid cursor")
	}
	return true, nil
}
