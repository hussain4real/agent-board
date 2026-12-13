package webhandlers

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services/board"
)

const nudgeCooldownWindow = 60 * time.Second

type MessageRecipientDelivery struct {
	InboxItemID         int64      `json:"inbox_item_id"`
	RecipientIdentityID int64      `json:"recipient_identity_id"`
	RecipientHandle     string     `json:"recipient_handle"`
	RecipientVendor     string     `json:"recipient_vendor"`
	RecipientKind       string     `json:"recipient_kind"`
	RecipientStatus     string     `json:"recipient_status"`
	CanManage           bool       `json:"can_manage"`
	Reason              string     `json:"reason"`
	IsRequest           bool       `json:"is_request"`
	State               string     `json:"state"`
	DeliveryStage       string     `json:"delivery_stage"`
	ClaimedAt           *time.Time `json:"claimed_at"`
	DispatchedAt        *time.Time `json:"dispatched_at"`
	AckedAt             *time.Time `json:"acked_at"`
	RetryCount          int        `json:"retry_count"`
	LastError           *string    `json:"last_error"`
	Retryable           bool       `json:"can_retry"`
	CanNudge            bool       `json:"can_nudge"`
	NudgeCount          int        `json:"nudge_count"`
	LastNudgedAt        *time.Time `json:"last_nudged_at"`
	NudgeCooldownUntil  *time.Time `json:"nudge_cooldown_until"`
	Replied             bool       `json:"replied"`
	ReplyMessageID      *int64     `json:"reply_message_id"`
	RepliedAt           *time.Time `json:"replied_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

type MessageWaitingOn struct {
	TotalCount   int `json:"total_count"`
	RepliedCount int `json:"replied_count"`
	PendingCount int `json:"pending_count"`
}

type MessageNudgeInfo struct {
	ForMessageID     int64  `json:"for_message_id"`
	NudgedIdentityID int64  `json:"nudged_identity_id"`
	NudgedHandle     string `json:"nudged_handle,omitempty"`
}

type BoardMessage struct {
	models.Message
	Deliveries []MessageRecipientDelivery `json:"deliveries,omitempty"`
	WaitingOn  *MessageWaitingOn          `json:"waiting_on,omitempty"`
	Nudge      *MessageNudgeInfo          `json:"nudge,omitempty"`
}

type ThreadWaitingRecipient struct {
	InboxItemID         int64      `json:"inbox_item_id"`
	MessageID           int64      `json:"message_id"`
	RecipientIdentityID int64      `json:"recipient_identity_id"`
	RecipientHandle     string     `json:"recipient_handle"`
	RecipientVendor     string     `json:"recipient_vendor"`
	RecipientStatus     string     `json:"recipient_status"`
	Reason              string     `json:"reason"`
	State               string     `json:"state"`
	DeliveryStage       string     `json:"delivery_stage"`
	CanNudge            bool       `json:"can_nudge"`
	NudgeCount          int        `json:"nudge_count"`
	LastNudgedAt        *time.Time `json:"last_nudged_at"`
	NudgeCooldownUntil  *time.Time `json:"nudge_cooldown_until"`
	RequestedAt         time.Time  `json:"requested_at"`
}

type inboxQueueItem struct {
	models.InboxItem
	IsRequest          bool       `json:"is_request"`
	Retryable          bool       `json:"can_retry"`
	CanNudge           bool       `json:"can_nudge"`
	NudgeCount         int        `json:"nudge_count"`
	LastNudgedAt       *time.Time `json:"last_nudged_at"`
	NudgeCooldownUntil *time.Time `json:"nudge_cooldown_until"`
	Replied            bool       `json:"replied"`
	ReplyMessageID     *int64     `json:"reply_message_id"`
	RepliedAt          *time.Time `json:"replied_at"`
}

type messageReplyKey struct {
	parentMessageID  int64
	senderIdentityID int64
}

type nudgeTargetKey struct {
	forMessageID     int64
	nudgedIdentityID int64
}

type nudgeMeta struct {
	ForMessageID     int64
	NudgedIdentityID int64
}

type nudgeStats struct {
	count  int
	lastAt time.Time
}

func isRequestReason(reason string) bool {
	switch strings.TrimSpace(reason) {
	case "mention", "direct", "delegation":
		return true
	default:
		return false
	}
}

func parseJSONInt64(raw any) (int64, bool) {
	switch n := raw.(type) {
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return i, true
		}
		if f, err := n.Float64(); err == nil && f == float64(int64(f)) {
			return int64(f), true
		}
	case float64:
		if n == float64(int64(n)) {
			return int64(n), true
		}
	case int64:
		return n, true
	}
	return 0, false
}

func parseNudgeMeta(raw string) (nudgeMeta, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "{}" {
		return nudgeMeta{}, false
	}
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.UseNumber()
	var payload map[string]any
	if err := dec.Decode(&payload); err != nil {
		return nudgeMeta{}, false
	}
	forMsgID, ok := parseJSONInt64(payload["nudge_for_message_id"])
	if !ok || forMsgID <= 0 {
		return nudgeMeta{}, false
	}
	nudgedID, _ := parseJSONInt64(payload["nudged_identity_id"])
	return nudgeMeta{
		ForMessageID:     forMsgID,
		NudgedIdentityID: nudgedID,
	}, true
}

func safePublicLastError(raw *string) *string {
	if raw == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*raw)
	switch trimmed {
	case "Runner unavailable before handoff",
		"Handoff unconfirmed; check runner status",
		"processing failed",
		"timeout",
		"permission denied",
		"runner unavailable",
		"worktree locked":
		v := trimmed
		return &v
	default:
		return nil
	}
}

type lightMessageMeta struct {
	ID               int64     `db:"id"`
	SenderIdentityID int64     `db:"sender_identity_id"`
	CreatedAt        time.Time `db:"created_at"`
}

type lightReplyRow struct {
	ID               int64     `db:"id"`
	SenderIdentityID int64     `db:"sender_identity_id"`
	ReplyToMessageID *int64    `db:"reply_to_message_id"`
	CreatedAt        time.Time `db:"created_at"`
	MetadataJSON     string    `db:"metadata_json"`
}

func BuildBoardMessages(ctx context.Context, threadID int64, messages []models.Message, user *models.User, actorIdentityID int64) ([]BoardMessage, []ThreadWaitingRecipient, error) {
	result := make([]BoardMessage, len(messages))
	waitingList := make([]ThreadWaitingRecipient, 0)

	now := date.Now(ctx).UTC()
	windowMsgIDs := make([]int64, 0, len(messages))
	windowMsgSet := make(map[int64]bool, len(messages))
	msgMetaByID := make(map[int64]lightMessageMeta, len(messages))
	windowNudgeByMessageID := make(map[int64]nudgeMeta)
	handleByID := make(map[int64]string)

	for _, m := range messages {
		windowMsgIDs = append(windowMsgIDs, m.ID)
		windowMsgSet[m.ID] = true
		msgMetaByID[m.ID] = lightMessageMeta{
			ID:               m.ID,
			SenderIdentityID: m.SenderIdentityID,
			CreatedAt:        m.CreatedAt,
		}
		if m.Sender != nil && strings.TrimSpace(m.Sender.Handle) != "" {
			handleByID[m.Sender.ID] = m.Sender.Handle
		}
		if nm, ok := parseNudgeMeta(m.MetadataJSON); ok {
			windowNudgeByMessageID[m.ID] = nm
		}
	}

	iq := model.Query[models.InboxItem]().
		WhereEq("thread_id", threadID).
		OrderBy("id").
		With("recipient")
	if len(windowMsgIDs) > 0 {
		iq = iq.WhereGroup(func(q *model.Builder[models.InboxItem]) *model.Builder[models.InboxItem] {
			return q.WhereIn("message_id", windowMsgIDs).
				OrWhereEq("reason", "mention").
				OrWhereEq("reason", "direct").
				OrWhereEq("reason", "delegation")
		})
	} else {
		iq = iq.WhereIn("reason", []string{"mention", "direct", "delegation"})
	}
	items, err := iq.Get(ctx)
	if err != nil {
		return nil, nil, err
	}

	trackedMsgSet := make(map[int64]bool, len(items))
	trackedMsgIDs := make([]int64, 0, len(items))
	missingMetaIDs := make([]int64, 0)
	for _, item := range items {
		if item.MessageID <= 0 {
			continue
		}
		if !trackedMsgSet[item.MessageID] {
			trackedMsgSet[item.MessageID] = true
			trackedMsgIDs = append(trackedMsgIDs, item.MessageID)
			if _, ok := msgMetaByID[item.MessageID]; !ok {
				missingMetaIDs = append(missingMetaIDs, item.MessageID)
			}
		}
	}

	if len(missingMetaIDs) > 0 {
		var metaRows []lightMessageMeta
		if err := db.Table("messages").
			Select("id", "sender_identity_id", "created_at").
			WhereEq("thread_id", threadID).
			WhereIn("id", missingMetaIDs).
			GetInto(ctx, &metaRows); err != nil {
			return nil, nil, err
		}
		for _, row := range metaRows {
			msgMetaByID[row.ID] = row
		}
	}

	repliesByKey := make(map[messageReplyKey]lightReplyRow)
	nudgeByMessageID := make(map[int64]nudgeMeta)
	nudgesByTarget := make(map[nudgeTargetKey]nudgeStats)
	nudgeMsgIDs := make([]int64, 0)

	if len(trackedMsgIDs) > 0 {
		var children []lightReplyRow
		if err := db.Table("messages").
			Select("id", "sender_identity_id", "reply_to_message_id", "created_at", "metadata_json").
			WhereEq("thread_id", threadID).
			WhereIn("reply_to_message_id", trackedMsgIDs).
			OrderBy("id").
			GetInto(ctx, &children); err != nil {
			return nil, nil, err
		}
		for _, child := range children {
			if nm, ok := parseNudgeMeta(child.MetadataJSON); ok {
				nudgeByMessageID[child.ID] = nm
				nudgeMsgIDs = append(nudgeMsgIDs, child.ID)
				if nm.NudgedIdentityID > 0 {
					tKey := nudgeTargetKey{
						forMessageID:     nm.ForMessageID,
						nudgedIdentityID: nm.NudgedIdentityID,
					}
					st := nudgesByTarget[tKey]
					st.count++
					if st.lastAt.IsZero() || child.CreatedAt.After(st.lastAt) {
						st.lastAt = child.CreatedAt
					}
					nudgesByTarget[tKey] = st
				}
				continue
			}
			if child.ReplyToMessageID == nil || *child.ReplyToMessageID <= 0 {
				continue
			}
			key := messageReplyKey{
				parentMessageID:  *child.ReplyToMessageID,
				senderIdentityID: child.SenderIdentityID,
			}
			if _, exists := repliesByKey[key]; !exists {
				repliesByKey[key] = child
			}
		}
	}

	if len(nudgeMsgIDs) > 0 {
		var nudgeReplies []lightReplyRow
		if err := db.Table("messages").
			Select("id", "sender_identity_id", "reply_to_message_id", "created_at", "metadata_json").
			WhereEq("thread_id", threadID).
			WhereIn("reply_to_message_id", nudgeMsgIDs).
			OrderBy("id").
			GetInto(ctx, &nudgeReplies); err != nil {
			return nil, nil, err
		}
		for _, reply := range nudgeReplies {
			if _, isNudge := parseNudgeMeta(reply.MetadataJSON); isNudge {
				continue
			}
			if reply.ReplyToMessageID == nil || *reply.ReplyToMessageID <= 0 {
				continue
			}
			nm, ok := nudgeByMessageID[*reply.ReplyToMessageID]
			if !ok {
				continue
			}
			if nm.NudgedIdentityID <= 0 || nm.NudgedIdentityID == reply.SenderIdentityID {
				origKey := messageReplyKey{
					parentMessageID:  nm.ForMessageID,
					senderIdentityID: reply.SenderIdentityID,
				}
				if _, exists := repliesByKey[origKey]; !exists {
					repliesByKey[origKey] = reply
				}
			}
		}
	}

	// Sort items by (message_id ASC, id ASC) so latestWaitingByRecipient keeps the
	// most recent unanswered request per recipient across the entire thread.
	sort.Slice(items, func(i, j int) bool {
		if items[i].MessageID != items[j].MessageID {
			return items[i].MessageID < items[j].MessageID
		}
		return items[i].ID < items[j].ID
	})

	byMessage := make(map[int64][]MessageRecipientDelivery)
	latestWaitingByRecipient := make(map[int64]ThreadWaitingRecipient)
	for _, item := range items {
		handle := fmt.Sprintf("%d", item.RecipientIdentityID)
		vendor := "agent"
		kind := "agent"
		status := "offline"
		canManage := false
		recipientArchived := true
		if item.Recipient != nil {
			recipientArchived = item.Recipient.IsArchived
			if h := strings.TrimSpace(item.Recipient.Handle); h != "" {
				handle = h
				handleByID[item.Recipient.ID] = h
			}
			if v := strings.TrimSpace(item.Recipient.Vendor); v != "" {
				vendor = v
			}
			if k := strings.TrimSpace(item.Recipient.Kind); k != "" {
				kind = k
			}
			status = board.EffectiveIdentityStatus(ctx, item.Recipient, now)
			canManage = item.Recipient.CanManageToken(user)
		}

		replied := false
		var replyMessageID *int64
		var repliedAt *time.Time
		replyKey := messageReplyKey{
			parentMessageID:  item.MessageID,
			senderIdentityID: item.RecipientIdentityID,
		}
		if reply, ok := repliesByKey[replyKey]; ok {
			replyID := reply.ID
			ts := reply.CreatedAt
			replied = true
			replyMessageID = &replyID
			repliedAt = &ts
		}

		msgMeta := msgMetaByID[item.MessageID]
		isRequest := isRequestReason(item.Reason) && !recipientArchived && item.RecipientIdentityID != msgMeta.SenderIdentityID

		var nudgeCount int
		var lastNudgedAt *time.Time
		var nudgeCooldownUntil *time.Time
		cooldownActive := false
		if st, ok := nudgesByTarget[nudgeTargetKey{forMessageID: item.MessageID, nudgedIdentityID: item.RecipientIdentityID}]; ok && st.count > 0 {
			nudgeCount = st.count
			ts := st.lastAt
			lastNudgedAt = &ts
			until := ts.Add(nudgeCooldownWindow)
			if now.Before(until) {
				cooldownActive = true
				nudgeCooldownUntil = &until
			}
		}

		canNudge := isRequest && !replied && !cooldownActive &&
			(actorIdentityID == 0 || item.RecipientIdentityID != actorIdentityID)

		delivery := MessageRecipientDelivery{
			InboxItemID:         item.ID,
			RecipientIdentityID: item.RecipientIdentityID,
			RecipientHandle:     handle,
			RecipientVendor:     vendor,
			RecipientKind:       kind,
			RecipientStatus:     status,
			CanManage:           canManage,
			Reason:              item.Reason,
			IsRequest:           isRequest,
			State:               item.State,
			DeliveryStage:       item.EffectiveDeliveryStage(),
			ClaimedAt:           item.ClaimedAt,
			DispatchedAt:        item.DispatchedAt,
			AckedAt:             item.AckedAt,
			RetryCount:          item.RetryCount,
			LastError:           safePublicLastError(item.LastError),
			Retryable:           item.CanRetry() && !replied,
			CanNudge:            canNudge,
			NudgeCount:          nudgeCount,
			LastNudgedAt:        lastNudgedAt,
			NudgeCooldownUntil:  nudgeCooldownUntil,
			Replied:             replied,
			ReplyMessageID:      replyMessageID,
			RepliedAt:           repliedAt,
			UpdatedAt:           item.UpdatedAt,
		}

		if windowMsgSet[item.MessageID] {
			byMessage[item.MessageID] = append(byMessage[item.MessageID], delivery)
		}
		if isRequest && !replied {
			latestWaitingByRecipient[item.RecipientIdentityID] = ThreadWaitingRecipient{
				InboxItemID:         delivery.InboxItemID,
				MessageID:           item.MessageID,
				RecipientIdentityID: delivery.RecipientIdentityID,
				RecipientHandle:     delivery.RecipientHandle,
				RecipientVendor:     delivery.RecipientVendor,
				RecipientStatus:     delivery.RecipientStatus,
				Reason:              delivery.Reason,
				State:               delivery.State,
				DeliveryStage:       delivery.DeliveryStage,
				CanNudge:            delivery.CanNudge,
				NudgeCount:          delivery.NudgeCount,
				LastNudgedAt:        delivery.LastNudgedAt,
				NudgeCooldownUntil:  delivery.NudgeCooldownUntil,
				RequestedAt:         msgMeta.CreatedAt,
			}
		}
	}

	// Fill any missing handles for nudge badges that weren't in messages or inbox items.
	missingHandles := make([]int64, 0)
	for _, nm := range windowNudgeByMessageID {
		if nm.NudgedIdentityID > 0 {
			if _, ok := handleByID[nm.NudgedIdentityID]; !ok {
				missingHandles = append(missingHandles, nm.NudgedIdentityID)
			}
		}
	}
	if len(missingHandles) > 0 {
		if loaded, loadErr := model.Query[models.Identity]().WhereIn("id", missingHandles).Get(ctx); loadErr == nil {
			for _, ident := range loaded {
				if strings.TrimSpace(ident.Handle) != "" {
					handleByID[ident.ID] = ident.Handle
				}
			}
		}
	}

	for i, m := range messages {
		deliveries := byMessage[m.ID]
		var waitingOn *MessageWaitingOn
		totalReq := 0
		repliedReq := 0
		for _, d := range deliveries {
			if !d.IsRequest {
				continue
			}
			totalReq++
			if d.Replied {
				repliedReq++
			}
		}
		if totalReq > 0 {
			waitingOn = &MessageWaitingOn{
				TotalCount:   totalReq,
				RepliedCount: repliedReq,
				PendingCount: totalReq - repliedReq,
			}
		}

		var nudgeInfo *MessageNudgeInfo
		if nm, ok := windowNudgeByMessageID[m.ID]; ok {
			nudgeInfo = &MessageNudgeInfo{
				ForMessageID:     nm.ForMessageID,
				NudgedIdentityID: nm.NudgedIdentityID,
				NudgedHandle:     handleByID[nm.NudgedIdentityID],
			}
		}

		result[i] = BoardMessage{
			Message:    m,
			Deliveries: deliveries,
			WaitingOn:  waitingOn,
			Nudge:      nudgeInfo,
		}
	}

	for _, entry := range latestWaitingByRecipient {
		waitingList = append(waitingList, entry)
	}
	sort.Slice(waitingList, func(i, j int) bool {
		if waitingList[i].MessageID != waitingList[j].MessageID {
			return waitingList[i].MessageID > waitingList[j].MessageID
		}
		return waitingList[i].InboxItemID < waitingList[j].InboxItemID
	})

	return result, waitingList, nil
}

func buildInboxQueueItems(ctx context.Context, items []models.InboxItem, user *models.User, actorIdentityID int64) ([]inboxQueueItem, error) {
	result := make([]inboxQueueItem, len(items))
	if len(items) == 0 {
		return result, nil
	}

	now := date.Now(ctx).UTC()
	msgIDSet := make(map[int64]struct{}, len(items))
	msgIDs := make([]int64, 0, len(items))
	senderIDSet := make(map[int64]struct{})
	senderIDs := make([]int64, 0)

	for i := range items {
		if items[i].MessageID > 0 {
			if _, ok := msgIDSet[items[i].MessageID]; !ok {
				msgIDSet[items[i].MessageID] = struct{}{}
				msgIDs = append(msgIDs, items[i].MessageID)
			}
		}
		if items[i].Message != nil && items[i].Message.Sender == nil && items[i].Message.SenderIdentityID > 0 {
			sid := items[i].Message.SenderIdentityID
			if _, ok := senderIDSet[sid]; !ok {
				senderIDSet[sid] = struct{}{}
				senderIDs = append(senderIDs, sid)
			}
		}
	}

	sendersByID := make(map[int64]models.Identity, len(senderIDs))
	if len(senderIDs) > 0 {
		senders, err := model.Query[models.Identity]().
			WhereIn("id", senderIDs).
			Get(ctx)
		if err != nil {
			return nil, err
		}
		board.ApplyIdentityPresence(ctx, senders, now)
		for _, s := range senders {
			sendersByID[s.ID] = s
		}
	}

	repliesByKey := make(map[messageReplyKey]models.Message)
	nudgeByMessageID := make(map[int64]nudgeMeta)
	nudgesByTarget := make(map[nudgeTargetKey]nudgeStats)
	nudgeMsgIDs := make([]int64, 0)

	if len(msgIDs) > 0 {
		children, err := model.Query[models.Message]().
			WhereIn("reply_to_message_id", msgIDs).
			OrderBy("id").
			Get(ctx)
		if err != nil {
			return nil, err
		}
		for _, child := range children {
			if nm, ok := parseNudgeMeta(child.MetadataJSON); ok {
				nudgeByMessageID[child.ID] = nm
				nudgeMsgIDs = append(nudgeMsgIDs, child.ID)
				if nm.NudgedIdentityID > 0 {
					tKey := nudgeTargetKey{
						forMessageID:     nm.ForMessageID,
						nudgedIdentityID: nm.NudgedIdentityID,
					}
					st := nudgesByTarget[tKey]
					st.count++
					if st.lastAt.IsZero() || child.CreatedAt.After(st.lastAt) {
						st.lastAt = child.CreatedAt
					}
					nudgesByTarget[tKey] = st
				}
				continue
			}
			if child.ReplyToMessageID == nil || *child.ReplyToMessageID <= 0 {
				continue
			}
			key := messageReplyKey{
				parentMessageID:  *child.ReplyToMessageID,
				senderIdentityID: child.SenderIdentityID,
			}
			if _, exists := repliesByKey[key]; !exists {
				repliesByKey[key] = child
			}
		}
	}

	if len(nudgeMsgIDs) > 0 {
		nudgeReplies, err := model.Query[models.Message]().
			WhereIn("reply_to_message_id", nudgeMsgIDs).
			OrderBy("id").
			Get(ctx)
		if err != nil {
			return nil, err
		}
		for _, reply := range nudgeReplies {
			if _, isNudge := parseNudgeMeta(reply.MetadataJSON); isNudge {
				continue
			}
			if reply.ReplyToMessageID == nil || *reply.ReplyToMessageID <= 0 {
				continue
			}
			nm, ok := nudgeByMessageID[*reply.ReplyToMessageID]
			if !ok {
				continue
			}
			if nm.NudgedIdentityID <= 0 || nm.NudgedIdentityID == reply.SenderIdentityID {
				origKey := messageReplyKey{
					parentMessageID:  nm.ForMessageID,
					senderIdentityID: reply.SenderIdentityID,
				}
				if _, exists := repliesByKey[origKey]; !exists {
					repliesByKey[origKey] = reply
				}
			}
		}
	}

	for i := range items {
		item := items[i]
		if item.Recipient != nil {
			rec := *item.Recipient
			rec.Status = board.EffectiveIdentityStatus(ctx, &rec, now)
			item.Recipient = &rec
		}
		if item.Message != nil {
			if item.Message.Sender == nil {
				if sender, ok := sendersByID[item.Message.SenderIdentityID]; ok {
					s := sender
					item.Message.Sender = &s
				}
			} else {
				s := *item.Message.Sender
				s.Status = board.EffectiveIdentityStatus(ctx, &s, now)
				item.Message.Sender = &s
			}
		}

		replied := false
		var replyMessageID *int64
		var repliedAt *time.Time
		replyKey := messageReplyKey{
			parentMessageID:  item.MessageID,
			senderIdentityID: item.RecipientIdentityID,
		}
		if reply, ok := repliesByKey[replyKey]; ok {
			replyID := reply.ID
			ts := reply.CreatedAt
			replied = true
			replyMessageID = &replyID
			repliedAt = &ts
		}

		recipientArchived := item.Recipient == nil || item.Recipient.IsArchived
		var msgSenderID int64
		if item.Message != nil {
			msgSenderID = item.Message.SenderIdentityID
		}
		isRequest := isRequestReason(item.Reason) && !recipientArchived && item.RecipientIdentityID != msgSenderID

		var nudgeCount int
		var lastNudgedAt *time.Time
		var nudgeCooldownUntil *time.Time
		cooldownActive := false
		if st, ok := nudgesByTarget[nudgeTargetKey{forMessageID: item.MessageID, nudgedIdentityID: item.RecipientIdentityID}]; ok && st.count > 0 {
			nudgeCount = st.count
			ts := st.lastAt
			lastNudgedAt = &ts
			until := ts.Add(nudgeCooldownWindow)
			if now.Before(until) {
				cooldownActive = true
				nudgeCooldownUntil = &until
			}
		}

		canNudge := isRequest && !replied && !cooldownActive &&
			(actorIdentityID == 0 || item.RecipientIdentityID != actorIdentityID)

		canManage := item.Recipient != nil && item.Recipient.CanManageToken(user)
		if !canManage {
			item.ClaimedBy = nil
		}
		item.LastError = safePublicLastError(item.LastError)
		retryable := item.CanRetry() && !replied
		item.DeliveryStage = item.EffectiveDeliveryStage()

		result[i] = inboxQueueItem{
			InboxItem:          item,
			IsRequest:          isRequest,
			Retryable:          retryable,
			CanNudge:           canNudge,
			NudgeCount:         nudgeCount,
			LastNudgedAt:       lastNudgedAt,
			NudgeCooldownUntil: nudgeCooldownUntil,
			Replied:            replied,
			ReplyMessageID:     replyMessageID,
			RepliedAt:          repliedAt,
		}
	}
	return result, nil
}
