package app

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/config"
	"github.com/ordinary-yuyuko/rulegram/internal/secrets"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

var errSecretsMismatch = errors.New(`secrets.key (RULEGRAM_SECRETS_KEY) does not match the keys stored in the database; restore the original key, or run "rulegram secrets reset" to clear all stored keys`)

func checkSecrets(ctx context.Context, db *gorm.DB, key secrets.Key) error {
	s, err := store.GetSetting(ctx, db, store.SettingSecretsCheck)
	if err != nil {
		return err
	}
	if s == nil {
		platform, group, err := store.CountStoredSecrets(ctx, db)
		if err != nil {
			return err
		}
		if platform+group > 0 {
			return errSecretsMismatch
		}
		value := base64.StdEncoding.EncodeToString(key.Seal(secrets.CheckOwner, secrets.CheckPlaintext))
		err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			_, err := store.InsertSettingIfAbsent(ctx, tx, store.SettingSecretsCheck, value)
			return err
		})
		if err != nil {
			return err
		}
		if s, err = store.GetSetting(ctx, db, store.SettingSecretsCheck); err != nil {
			return err
		}
		if s == nil {
			return errSecretsMismatch
		}
	}
	ct, err := base64.StdEncoding.DecodeString(s.Value)
	if err != nil {
		return errSecretsMismatch
	}
	if _, err := key.Open(secrets.CheckOwner, ct); err != nil {
		return errSecretsMismatch
	}
	return nil
}

func ResetSecrets(ctx context.Context, cfg *config.Config, yes bool, o Options) error {
	if o.Stdout == nil {
		o.Stdout = os.Stdout
	}
	if o.Stderr == nil {
		o.Stderr = os.Stderr
	}
	if err := config.ValidateDatabase(cfg); err != nil {
		fmt.Fprintln(o.Stderr, err)
		return &ExitError{Code: 2, Err: err}
	}
	db := o.DB
	if db == nil {
		var err error
		db, err = store.Open(cfg.Database)
		if err != nil {
			return fmt.Errorf("cannot open %s database: %w", cfg.Database.Driver, err)
		}
		if sqlDB, err := db.DB(); err == nil {
			defer sqlDB.Close()
		}
	}
	if !yes {
		platform, group, err := store.CountStoredSecrets(ctx, db)
		if err != nil {
			return err
		}
		fmt.Fprintf(o.Stdout, "would clear %d platform LLM upstream keys and delete %d group LLM upstreams with their keys\n", platform, group)
		fmt.Fprintln(o.Stdout, "nothing changed; run again with --yes to proceed")
		return nil
	}
	cleared, deleted, err := store.ResetSecrets(ctx, db)
	if err != nil {
		return err
	}
	fmt.Fprintf(o.Stdout, "cleared %d platform LLM upstream keys and deleted %d group LLM upstreams with their keys\n", cleared, deleted)
	return nil
}
