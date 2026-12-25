package exportpack

const (
	hKeep        = "留"
	hDrop        = "去"
	hText        = "文"
	hGroup       = "group"
	hUserIDs     = "user_ids"
	hNames       = "names"
	hLinks       = "links"
	hProfiles    = "profiles"
	hRedactDrop  = "脱敏时去"
	hReason      = "原因码"
	hStruct      = "见下"
	hSenderChat  = "本群时 group，否则 user_ids、names"
	hRecompute   = "正文换过后重算"
	hProfileUse  = "数字时 user_ids，否则文"
	hClassified  = "按归类"
	hMaterial    = "按材料的结构"
	hMentionKeep = "只留 source 是 event 的"
)

var handlings = []string{hKeep, hDrop, hText, hGroup, hUserIDs, hNames, hLinks, hProfiles, hRedactDrop, hReason, hStruct,
	hSenderChat, hRecompute, hProfileUse, hClassified, hMaterial, hMentionKeep}

var fieldTable = map[string]string{
	"records.Trace.v":              hDrop,
	"records.Trace.id":             hKeep,
	"records.Trace.task_id":        hKeep,
	"records.Trace.group_id":       hGroup,
	"records.Trace.blueprint_id":   hKeep,
	"records.Trace.blueprint_name": hText,
	"records.Trace.version_id":     hKeep,
	"records.Trace.version":        hKeep,
	"records.Trace.event":          hKeep,
	"records.Trace.trigger":        hKeep,
	"records.Trace.edited":         hKeep,
	"records.Trace.edit_date":      hKeep,
	"records.Trace.started_at":     hKeep,
	"records.Trace.duration_ms":    hKeep,
	"records.Trace.outcome":        hKeep,
	"records.Trace.stopped_folder": hKeep,
	"records.Trace.recorded":       hKeep,
	"records.Trace.labels":         hText,
	"records.Trace.enrichment":     hKeep,
	"records.Trace.image_storage":  hKeep,
	"records.Trace.error":          hStruct,
	"records.Trace.snapshot":       hStruct,
	"records.Trace.facts":          hKeep,
	"records.Trace.profiles":       hProfiles,
	"records.Trace.images":         hStruct,
	"records.Trace.steps":          hStruct,
	"records.Trace.kept_for":       hDrop,
	"records.Trace.queued_ms":      hKeep,

	"records.Enrichment.references":       hKeep,
	"records.Enrichment.public_pages":     hKeep,
	"records.Enrichment.images":           hKeep,
	"records.Enrichment.personal_channel": hKeep,

	"records.ImageStorage.wanted":     hKeep,
	"records.ImageStorage.actual":     hKeep,
	"records.ImageStorage.downgraded": hKeep,

	"records.Facts.sender_is_admin":   hKeep,
	"records.Facts.sender_is_bot":     hKeep,
	"records.Facts.automatic_forward": hKeep,
	"records.Facts.member_is_bot":     hKeep,
	"records.Facts.added_by_admin":    hKeep,

	"records.ProfileUse.kind":       hKeep,
	"records.ProfileUse.target":     hProfileUse,
	"records.ProfileUse.source":     hKeep,
	"records.ProfileUse.fetched_at": hKeep,
	"records.ProfileUse.status":     hKeep,

	"records.StepError.category": hKeep,
	"records.StepError.reason":   hReason,

	"material.Snapshot.v":            hKeep,
	"material.Snapshot.event":        hKeep,
	"material.Snapshot.chat":         hGroup,
	"material.Snapshot.message":      hStruct,
	"material.Snapshot.join":         hStruct,
	"material.Snapshot.join_request": hStruct,

	"material.Chat.id":       hSenderChat,
	"material.Chat.type":     hKeep,
	"material.Chat.title":    hSenderChat,
	"material.Chat.username": hSenderChat,

	"material.Person.id":         hUserIDs,
	"material.Person.name":       hNames,
	"material.Person.username":   hNames,
	"material.Person.is_bot":     hKeep,
	"material.Person.is_premium": hKeep,

	"material.Message.id":                   hGroup,
	"material.Message.date":                 hKeep,
	"material.Message.edit_date":            hKeep,
	"material.Message.from":                 hStruct,
	"material.Message.sender_chat":          hSenderChat,
	"material.Message.is_automatic_forward": hKeep,
	"material.Message.text":                 hText,
	"material.Message.entities":             hStruct,
	"material.Message.caption":              hText,
	"material.Message.caption_entities":     hStruct,
	"material.Message.media":                hStruct,
	"material.Message.buttons":              hStruct,
	"material.Message.forward_origin":       hStruct,
	"material.Message.via_bot":              hStruct,
	"material.Message.quote":                hText,
	"material.Message.reply":                hStruct,

	"material.Entity.type":   hKeep,
	"material.Entity.offset": hRecompute,
	"material.Entity.length": hRecompute,
	"material.Entity.url":    hLinks,
	"material.Entity.user":   hStruct,

	"material.Entity.custom_emoji_id": hKeep,

	"material.Media.type":      hKeep,
	"material.Media.file_name": hText,
	"material.Media.title":     hText,
	"material.Media.performer": hText,
	"material.Media.mime_type": hKeep,
	"material.Media.emoji":     hKeep,
	"material.Media.set_name":  hText,
	"material.Media.duration":  hKeep,
	"material.Media.question":  hText,
	"material.Media.format":    hKeep,
	"material.Media.files":     hStruct,

	"material.File.role":           hKeep,
	"material.File.file_id":        hRedactDrop,
	"material.File.file_unique_id": hRedactDrop,
	"material.File.width":          hKeep,
	"material.File.height":         hKeep,
	"material.File.bytes":          hKeep,

	"material.Button.text": hText,
	"material.Button.url":  hLinks,

	"material.Origin.type":     hKeep,
	"material.Origin.name":     hNames,
	"material.Origin.username": hNames,

	"material.Join.date":                        hKeep,
	"material.Join.member":                      hStruct,
	"material.Join.actor":                       hStruct,
	"material.Join.invite_link":                 hStruct,
	"material.Join.via_join_request":            hKeep,
	"material.Join.via_chat_folder_invite_link": hKeep,

	"material.JoinRequest.date":        hKeep,
	"material.JoinRequest.applicant":   hStruct,
	"material.JoinRequest.bio":         hProfiles,
	"material.JoinRequest.invite_link": hStruct,

	"material.InviteLink.name":    hGroup,
	"material.InviteLink.creator": hGroup,

	"records.ImageEntry.id":             hKeep,
	"records.ImageEntry.kind":           hKeep,
	"records.ImageEntry.owner":          hKeep,
	"records.ImageEntry.media":          hKeep,
	"records.ImageEntry.file_id":        hRedactDrop,
	"records.ImageEntry.file_unique_id": hRedactDrop,
	"records.ImageEntry.width":          hKeep,
	"records.ImageEntry.height":         hKeep,
	"records.ImageEntry.bytes":          hKeep,
	"records.ImageEntry.key":            hRedactDrop,
	"records.ImageEntry.status":         hKeep,
	"records.ImageEntry.stored":         hDrop,

	"records.Step.node_id":     hKeep,
	"records.Step.kind":        hKeep,
	"records.Step.name":        hText,
	"records.Step.started_at":  hKeep,
	"records.Step.duration_ms": hKeep,
	"records.Step.status":      hKeep,
	"records.Step.port":        hKeep,
	"records.Step.error":       hStruct,
	"records.Step.decision":    hStruct,
	"records.Step.condition":   hStruct,
	"records.Step.action":      hStruct,
	"records.Step.labels":      hStruct,
	"records.Step.record":      hStruct,
	"records.Step.kv":          hStruct,
	"records.Step.stop":        hKeep,
	"records.Step.held":        hKeep,

	"records.Trace.bot":            hStruct,
	"records.TraceBot.id":          hKeep,
	"records.TraceBot.owner_tg_id": hUserIDs,

	"records.DecisionStep.llm_upstream":       hDrop,
	"records.DecisionStep.model":              hDrop,
	"records.DecisionStep.key_type":           hDrop,
	"records.DecisionStep.requests":           hKeep,
	"records.DecisionStep.input_tokens":       hDrop,
	"records.DecisionStep.output_tokens":      hDrop,
	"records.DecisionStep.material":           hMaterial,
	"records.DecisionStep.response":           hDrop,
	"records.DecisionStep.response_truncated": hDrop,
	"records.DecisionStep.answers":            hKeep,
	"records.DecisionStep.missing":            hKeep,
	"records.DecisionStep.images":             hStruct,
	"records.DecisionStep.attempts":           hStruct,
	"records.DecisionStep.quota_reset_at":     hDrop,

	"records.LLMUpstreamRef.kind": hDrop,
	"records.LLMUpstreamRef.id":   hDrop,
	"records.LLMUpstreamRef.name": hDrop,

	"records.Answer.yes":           hKeep,
	"records.Answer.choice":        hKeep,
	"records.Answer.uncertain":     hKeep,
	"records.Answer.probability":   hKeep,
	"records.Answer.probabilities": hKeep,
	"records.Answer.confidence":    hKeep,

	"records.Missing.kind":   hKeep,
	"records.Missing.status": hKeep,

	"records.DecisionImages.sent":   hKeep,
	"records.DecisionImages.reason": hKeep,

	"records.SentImage.ref":   hKeep,
	"records.SentImage.image": hKeep,

	"records.Attempt.started_at":     hKeep,
	"records.Attempt.duration_ms":    hKeep,
	"records.Attempt.waited_ms":      hKeep,
	"records.Attempt.outcome":        hReason,
	"records.Attempt.requests":       hKeep,
	"records.Attempt.retry_after_ms": hKeep,
	"records.Attempt.stop":           hKeep,

	"records.ConditionStep.expr":   hText,
	"records.ConditionStep.result": hKeep,
	"records.ConditionStep.reads":  hStruct,
	"records.ConditionStep.error":  hStruct,

	"records.Read.path":   hKeep,
	"records.Read.nil":    hKeep,
	"records.Read.value":  hClassified,
	"records.Read.nil_at": hKeep,

	"records.ExprIssue.code":   hKeep,
	"records.ExprIssue.from":   hKeep,
	"records.ExprIssue.to":     hKeep,
	"records.ExprIssue.param":  hKeep,
	"records.ExprIssue.detail": hDrop,
	"records.ExprIssue.field":  hKeep,

	"records.ActionStep.action":       hKeep,
	"records.ActionStep.result":       hKeep,
	"records.ActionStep.reason":       hReason,
	"records.ActionStep.raw":          hDrop,
	"records.ActionStep.effective":    hKeep,
	"records.ActionStep.target":       hStruct,
	"records.ActionStep.message_id":   hGroup,
	"records.ActionStep.seconds":      hKeep,
	"records.ActionStep.text":         hText,
	"records.ActionStep.truncated":    hKeep,
	"records.ActionStep.reads":        hStruct,
	"records.ActionStep.error":        hStruct,
	"records.ActionStep.mentions":     hMentionKeep,
	"records.ActionStep.reply_to":     hGroup,
	"records.ActionStep.delete_after": hKeep,
	"records.ActionStep.recipients":   hDrop,
	"records.ActionStep.attempts":     hStruct,

	"records.ActionTarget.id":      hUserIDs,
	"records.ActionTarget.name":    hNames,
	"records.ActionTarget.channel": hKeep,

	"records.ActionMention.id":       hUserIDs,
	"records.ActionMention.name":     hNames,
	"records.ActionMention.username": hNames,
	"records.ActionMention.channel":  hKeep,
	"records.ActionMention.source":   hDrop,

	"records.ActionRecipient.id":       hDrop,
	"records.ActionRecipient.name":     hDrop,
	"records.ActionRecipient.result":   hDrop,
	"records.ActionRecipient.reason":   hDrop,
	"records.ActionRecipient.merged":   hDrop,
	"records.ActionRecipient.text":     hDrop,
	"records.ActionRecipient.attempts": hDrop,

	"records.StepLabels.added":   hText,
	"records.StepLabels.dropped": hText,

	"records.KVStep.op":        hKeep,
	"records.KVStep.args":      hText,
	"records.KVStep.write":     hKeep,
	"records.KVStep.dry_run":   hKeep,
	"records.KVStep.waited_ms": hKeep,
	"records.KVStep.result":    hStruct,
	"records.KVStep.error":     hStruct,

	"records.KVResult.exists": hKeep,
	"records.KVResult.value":  hClassified,
	"records.KVResult.number": hDrop,
	"records.KVResult.bool":   hDrop,
	"records.KVResult.ok":     hKeep,
	"records.KVResult.full":   hKeep,

	"records.StepRecord.would_record":  hKeep,
	"records.StepRecord.labels":        hText,
	"records.StepRecord.image_storage": hKeep,
	"records.StepRecord.downgraded":    hKeep,
}
