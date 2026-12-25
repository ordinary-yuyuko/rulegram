package groupkv

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/store"
)

type Dump struct {
	Items int64
	Keys  []DumpKey
}

type DumpKey struct {
	Name      []byte
	Type      string
	Value     []byte
	Items     int64
	ExpiresAt *time.Time
	Members   []DumpMember
}

type DumpMember struct {
	Field []byte
	Value []byte
}

func (s *Service) Dump(ctx context.Context, groupID int64) (Dump, error) {
	var d Dump
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var stats store.GroupKVStats
		err := tx.Take(&stats, "group_id = ?", groupID).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		d.Items = stats.Items
		keys, err := store.ListAllGroupKVKeys(ctx, tx, groupID)
		if err != nil {
			return err
		}
		items, err := store.ListAllGroupKVItems(ctx, tx, groupID)
		if err != nil {
			return err
		}
		d.Keys = make([]DumpKey, len(keys))
		j := 0
		for i, k := range keys {
			dk := DumpKey{Name: k.Name, Type: k.Type, Value: k.Value, Items: k.Items}
			if k.ExpiresAt != nil {
				at := k.ExpiresAt.UTC()
				dk.ExpiresAt = &at
			}
			for j < len(items) && bytes.Compare(items[j].Name, k.Name) < 0 {
				j++
			}
			for ; j < len(items) && bytes.Equal(items[j].Name, k.Name); j++ {
				dk.Members = append(dk.Members, DumpMember{Field: items[j].Field, Value: items[j].Value})
			}
			d.Keys[i] = dk
		}
		return nil
	}, &sql.TxOptions{ReadOnly: true})
	return d, err
}

func (s *Service) Restore(ctx context.Context, groupID int64, d Dump) error {
	return s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := store.TouchGroupKV(ctx, tx, groupID); err != nil {
			return err
		}
		if err := store.DeleteAllGroupKV(ctx, tx, groupID); err != nil {
			return err
		}
		var total int64
		for _, k := range d.Keys {
			row := store.GroupKVKey{Name: k.Name, Type: k.Type, Value: k.Value, Items: k.Items, ExpiresAt: k.ExpiresAt}
			if k.Type == string(typeString) {
				row.Value = nonNil(k.Value)
			}
			if err := store.PutGroupKVKey(ctx, tx, groupID, &row); err != nil {
				return err
			}
			for _, m := range k.Members {
				if err := store.PutGroupKVItem(ctx, tx, groupID, &store.GroupKVItem{Name: k.Name, Field: m.Field, Value: m.Value}); err != nil {
					return err
				}
			}
			total += k.Items
		}
		return store.SetGroupKVItems(ctx, tx, groupID, total)
	})
}
