package dryrun

import (
	"context"
	"errors"
	"slices"

	"github.com/madousho-ai/madoumaki/internal/enrich"
	"github.com/madousho-ai/madoumaki/internal/imaging"
	"github.com/madousho-ai/madoumaki/internal/material"
	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/runner"
	"github.com/madousho-ai/madoumaki/internal/store"
)

func (s *Service) sample(ctx context.Context, grp *store.Group, b *store.Blueprint, event string, sm Sample, images [][]byte) (runner.DryRunInput, error) {
	n := 0
	for _, set := range []bool{sm.RecordID != nil, sm.TraceID != nil, sm.Form != nil} {
		if set {
			n++
		}
	}
	if n != 1 {
		return runner.DryRunInput{}, &FormError{Fields: []FieldError{{Field: "sample", Code: "invalid_value"}}}
	}
	if sm.Form == nil && len(images) > 0 {
		return runner.DryRunInput{}, bad("images", "not_allowed")
	}
	if sm.Form != nil {
		if sm.FormEvent != event {
			return runner.DryRunInput{}, &Error{Reason: ReasonSampleEventMismatch}
		}
		chat := material.Chat{ID: grp.ChatID, Type: grp.Type, Title: grp.Title}
		fr, err := FormSnapshot(sm.FormEvent, *sm.Form, images, chat, s.o.Clock().UTC())
		if err != nil {
			return runner.DryRunInput{}, err
		}
		seed := enrich.Seed{Bios: map[int64]string{0: fr.Bio}, Images: map[string][]enrich.ImageResult{}}
		for _, u := range fr.Uploads {
			r := enrich.ImageResult{Kind: material.KindPhoto, FileID: u.FileUniqueID, FileUniqueID: u.FileUniqueID, Status: string(u.Status)}
			if u.Status == imaging.StatusOK {
				img := u.Image
				r.Image = &img
			}
			seed.Images[u.FileUniqueID] = []enrich.ImageResult{r}
		}
		var bot int64
		if s.o.Groups != nil {
			st, err := s.o.Groups.ServiceState(ctx, grp)
			if err != nil {
				return runner.DryRunInput{}, err
			}
			bot = st.BotID
		}
		return runner.DryRunInput{Snapshot: fr.Snapshot, Seed: seed, BotID: bot}, nil
	}

	var tr *records.Trace
	var err error
	if sm.RecordID != nil {
		var rec *store.ExecutionRecord
		rec, tr, err = s.o.Records.GetRecord(ctx, grp.ID, *sm.RecordID)
		if err == nil && rec.BlueprintID != b.ID {
			err = store.ErrNotFound
		}
	} else {
		tr, err = s.o.Records.GetTrace(ctx, b.ID, *sm.TraceID)
		if err == nil && tr.GroupID != grp.ID {
			err = store.ErrNotFound
		}
	}
	if errors.Is(err, store.ErrNotFound) {
		return runner.DryRunInput{}, &Error{Reason: ReasonSampleNotFound}
	}
	if err != nil {
		return runner.DryRunInput{}, err
	}
	if tr.Snapshot.Event != event {
		return runner.DryRunInput{}, &Error{Reason: ReasonSampleEventMismatch}
	}
	bot := s.o.BotID
	if tr.Bot != nil {
		bot = tr.Bot.ID
	}
	return runner.DryRunInput{Snapshot: tr.Snapshot, Seed: s.storedImages(ctx, grp.ID, tr.Images), BotID: bot, RunAt: tr.StartedAt.Unix()}, nil
}

func (s *Service) storedImages(ctx context.Context, groupID int64, entries []records.ImageEntry) enrich.Seed {
	seed := enrich.Seed{Images: map[string][]enrich.ImageResult{}}
	for _, it := range entries {
		if it.Status != enrich.StatusImageOK || !it.Stored || it.Key == nil || it.FileUniqueID == "" || s.o.Images == nil {
			continue
		}
		if slices.ContainsFunc(seed.Images[it.FileUniqueID], func(r enrich.ImageResult) bool { return r.Kind == it.Kind }) {
			continue
		}
		png, err := s.o.Images.Read(ctx, groupID, *it.Key)
		if err != nil {
			continue
		}
		img := imaging.Image{PNG: png}
		if it.Width != nil {
			img.Width = *it.Width
		}
		if it.Height != nil {
			img.Height = *it.Height
		}
		seed.Images[it.FileUniqueID] = append(seed.Images[it.FileUniqueID], enrich.ImageResult{Kind: it.Kind, FileID: it.FileID, FileUniqueID: it.FileUniqueID, Key: *it.Key, Image: &img, Status: enrich.StatusImageOK})
	}
	return seed
}
