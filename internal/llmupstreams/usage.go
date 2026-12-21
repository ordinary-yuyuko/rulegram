package llmupstreams

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/llmclient"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

const usageWriteTimeout = 5 * time.Second

func (s *Service) recordUsage(groupID int64, ref LLMUpstreamRef, keyType, requestedModel, taskRef, source string, recs []llmclient.RequestRecord) {
	if len(recs) == 0 {
		return
	}
	if source == "" {
		source = SourceBlueprint
	}
	// Not the caller's context: the request has already been sent, so it is recorded even if the
	// caller has cancelled by now.
	ctx, cancel := context.WithTimeout(context.Background(), usageWriteTimeout)
	defer cancel()
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, rec := range recs {
			row := store.UsageRecord{
				At:              rec.At.UTC(),
				GroupID:         groupID,
				LLMUpstreamKind: ref.Kind,
				LLMUpstreamID:   ref.ID,
				RequestedModel:  requestedModel,
				ResponseModel:   optString(rec.ResponseModel),
				KeyType:         keyType,
				InputTokens:     rec.InputTokens,
				OutputTokens:    rec.OutputTokens,
				CacheTokens:     rec.CacheTokens,
				DurationMS:      rec.Duration.Milliseconds(),
				Outcome:         rec.Outcome,
				TaskRef:         optString(taskRef),
				Source:          source,
			}
			if rec.Status != 0 {
				st := rec.Status
				row.UpstreamStatus = &st
			}
			if err := store.InsertUsageRecord(ctx, tx, &row); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		s.o.Log.Error("write usage records", "group", groupID, "llm_upstream_kind", ref.Kind, "llm_upstream", ref.ID, "err", err)
	}
}

func optString(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}
