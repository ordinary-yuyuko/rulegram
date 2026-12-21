package records

import (
	"context"
	"strings"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

const (
	ReasonInvalidInput = "invalid_input"

	maxDeleteIDs = 100
	deleteBatch  = 500
)

type FieldError struct {
	Field string
	Code  string
}

type OpError struct {
	Reason string
	Fields []FieldError
}

func (e *OpError) Error() string {
	var b strings.Builder
	b.WriteString(e.Reason)
	for _, f := range e.Fields {
		b.WriteString(" [")
		b.WriteString(f.Field)
		b.WriteString(" ")
		b.WriteString(f.Code)
		b.WriteString("]")
	}
	return b.String()
}

type DeleteQuery struct {
	IDs    []int64
	Filter *store.RecordFilter
	// Deleting by filter takes many requests; without this bound, records written meanwhile would be
	// deleted too and the total would not match the count shown in the confirmation.
	MaxID int64
}

func checkDelete(q DeleteQuery) error {
	var fs []FieldError
	add := func(field, code string) { fs = append(fs, FieldError{Field: field, Code: code}) }
	switch {
	case q.IDs != nil && q.Filter != nil:
		add("filter", "not_applicable")
	case q.IDs == nil && q.Filter == nil:
		add("ids", "required")
	case q.IDs != nil:
		switch {
		case len(q.IDs) == 0:
			add("ids", "required")
		case len(q.IDs) > maxDeleteIDs:
			add("ids", "too_many")
		default:
			for _, id := range q.IDs {
				if id <= 0 {
					add("ids", "out_of_range")
					break
				}
			}
		}
		if q.MaxID != 0 {
			add("max_id", "not_applicable")
		}
	default:
		if q.MaxID == 0 {
			add("max_id", "required")
		} else if q.MaxID < 0 {
			add("max_id", "out_of_range")
		}
	}
	if len(fs) > 0 {
		return &OpError{Reason: ReasonInvalidInput, Fields: fs}
	}
	return nil
}

func (s *Service) Delete(ctx context.Context, groupID int64, q DeleteQuery) (int, int64, error) {
	if err := checkDelete(q); err != nil {
		return 0, 0, err
	}
	var n int
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		if q.Filter == nil {
			n, err = store.DeleteRecordsByIDs(ctx, tx, groupID, q.IDs)
		} else {
			n, err = store.DeleteRecordsByFilter(ctx, tx, groupID, *q.Filter, q.MaxID, deleteBatch)
		}
		return err
	})
	if err != nil || q.Filter == nil {
		return n, 0, err
	}
	remaining, err := store.CountRecordsUpTo(ctx, s.o.DB, groupID, *q.Filter, q.MaxID)
	return n, remaining, err
}
