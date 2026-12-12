package webhandlers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/services/board"
)

const maxInboxRetries = 3

type messageRecipientDelivery struct {
	InboxItemID         int64      `json:"inbox_item_id"`
	RecipientIdentityID int64      `json:"recipient_identity_id"`
	RecipientHandle     string     `json:"recipient_handle"`
	RecipientVendor     string     `json:"recipient_vendor"`
	RecipientKind       string     `json:"recipient_kind"`
	CanManage           bool       `json:"can_manage"`
	Reason              string     `json:"reason"`
	State               string     `json:"state"`
	DeliveryStage       string     `json:"delivery_stage"`
	ClaimedAt           *time.Time `json:"claimed_at"`
	DispatchedAt        *time.Time `json:"dispatched_at"`
	AckedAt             *time.Time `json:"acked_at"`
	RetryCount          int        `json:"retry_count"`
	LastError           *string    `json:"last_error"`
	Retryable           bool       `json:"can_retry"`
	Replied             bool       `json:"replied"`
	ReplyMessageID      *int64     `json:"reply_message_id"`
	RepliedAt           *time.Time `json:"replied_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

type boardMessage struct {
	models.Message
	Deliveries []messageRecipientDelivery `json:"deliveries,omitempty"`
}

type inboxQueueItem struct {
	models.InboxItem
	Retryable      bool       `json:"can_retry"`
	Replied        bool       `json:"replied"`
	ReplyMessageID *int64     `json:"reply_message_id"`
	RepliedAt      *time.Time `json:"replied_at"`
}

type messageReplyKey struct {
	parentMessageID  int64
	senderIdentityID int64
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

func effectiveDeliveryStage(item models.InboxItem) string {
	if stage := strings.TrimSpace(item.DeliveryStage); stage != "" {
		return stage
	}
	switch item.State {
	case "failed":
		return "failed"
	case "claimed":
		return "claimed"
	default:
		return "pending"
	}
}

func buildBoardMessages(ctx context.Context, threadID int64, messages []models.Message, user *models.User) ([]boardMessage, error) {
	result := make([]boardMessage, len(messages))
	if len(messages) == 0 {
		return result, nil
	}

	repliesByKey := make(map[messageReplyKey]models.Message)
	for _, m := range messages {
		if m.ReplyToMessageID == nil || *m.ReplyToMessageID <= 0 {
			continue
		}
		key := messageReplyKey{
			parentMessageID:  *m.ReplyToMessageID,
			senderIdentityID: m.SenderIdentityID,
		}
		if _, exists := repliesByKey[key]; !exists {
			repliesByKey[key] = m
		}
	}

	items, err := model.Query[models.InboxItem]().
		WhereEq("thread_id", threadID).
		OrderBy("id").
		With("recipient").
		Get(ctx)
	if err != nil {
		return nil, err
	}

	byMessage := make(map[int64][]messageRecipientDelivery)
	for _, item := range items {
		handle := fmt.Sprintf("%d", item.RecipientIdentityID)
		vendor := "agent"
		kind := "agent"
		canManage := false
		if item.Recipient != nil {
			if h := strings.TrimSpace(item.Recipient.Handle); h != "" {
				handle = h
			}
			if v := strings.TrimSpace(item.Recipient.Vendor); v != "" {
				vendor = v
			}
			if k := strings.TrimSpace(item.Recipient.Kind); k != "" {
				kind = k
			}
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

		delivery := messageRecipientDelivery{
			InboxItemID:         item.ID,
			RecipientIdentityID: item.RecipientIdentityID,
			RecipientHandle:     handle,
			RecipientVendor:     vendor,
			RecipientKind:       kind,
			CanManage:           canManage,
			Reason:              item.Reason,
			State:               item.State,
			DeliveryStage:       effectiveDeliveryStage(item),
			ClaimedAt:           item.ClaimedAt,
			DispatchedAt:        item.DispatchedAt,
			AckedAt:             item.AckedAt,
			RetryCount:          item.RetryCount,
			LastError:           safePublicLastError(item.LastError),
			Retryable:           item.CanRetry() && !replied,
			Replied:             replied,
			ReplyMessageID:      replyMessageID,
			RepliedAt:           repliedAt,
			UpdatedAt:           item.UpdatedAt,
		}

		byMessage[item.MessageID] = append(byMessage[item.MessageID], delivery)
	}

	for i, m := range messages {
		result[i] = boardMessage{
			Message:    m,
			Deliveries: byMessage[m.ID],
		}
	}
	return result, nil
}

func buildInboxQueueItems(ctx context.Context, items []models.InboxItem, user *models.User) ([]inboxQueueItem, error) {
	result := make([]inboxQueueItem, len(items))
	if len(items) == 0 {
		return result, nil
	}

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
		for _, s := range senders {
			sendersByID[s.ID] = s
		}
	}

	repliesByKey := make(map[messageReplyKey]models.Message)
	if len(msgIDs) > 0 {
		replies, err := model.Query[models.Message]().
			WhereIn("reply_to_message_id", msgIDs).
			OrderBy("id").
			Get(ctx)
		if err != nil {
			return nil, err
		}
		for _, reply := range replies {
			if reply.ReplyToMessageID == nil || *reply.ReplyToMessageID <= 0 {
				continue
			}
			key := messageReplyKey{
				parentMessageID:  *reply.ReplyToMessageID,
				senderIdentityID: reply.SenderIdentityID,
			}
			if _, exists := repliesByKey[key]; !exists {
				repliesByKey[key] = reply
			}
		}
	}

	for i := range items {
		item := items[i]
		if item.Message != nil && item.Message.Sender == nil {
			if sender, ok := sendersByID[item.Message.SenderIdentityID]; ok {
				s := sender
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

		canManage := item.Recipient != nil && item.Recipient.CanManageToken(user)
		if !canManage {
			item.ClaimedBy = nil
		}
		item.LastError = safePublicLastError(item.LastError)
		retryable := item.CanRetry() && !replied
		item.DeliveryStage = effectiveDeliveryStage(item)

		entry := inboxQueueItem{
			InboxItem:      item,
			Retryable:      retryable,
			Replied:        replied,
			ReplyMessageID: replyMessageID,
			RepliedAt:      repliedAt,
		}
		result[i] = entry
	}
	return result, nil
}

func safeDeliveryReturnRedirect(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "//") || strings.ContainsAny(trimmed, "\r\n") {
		return "/inbox"
	}
	if strings.HasPrefix(trimmed, "/inbox") ||
		strings.HasPrefix(trimmed, "/threads/") ||
		strings.HasPrefix(trimmed, "/channels/") {
		return trimmed
	}
	return "/inbox"
}

func retryConflictMessage(item models.InboxItem, handle string, replied bool) string {
	stage := effectiveDeliveryStage(item)
	switch {
	case replied:
		return fmt.Sprintf("Cannot retry @%s because a reply already exists", handle)
	case item.State == "failed" && stage == "failed" && item.RetryCount >= maxInboxRetries:
		return fmt.Sprintf("Retry limit reached (%d/%d) for @%s", item.RetryCount, maxInboxRetries, handle)
	case stage == "queued" || stage == "dispatching" || stage == "uncertain":
		return fmt.Sprintf("Cannot retry @%s while delivery stage is %s — check status instead", handle, stage)
	default:
		return fmt.Sprintf("Inbox item for @%s cannot be retried in its current state (%s / %s)", handle, item.State, stage)
	}
}

func RetryInboxItem(r *web.Request) *web.Response {
	item, err := model.FromRoute[models.InboxItem](r, "item")
	if err != nil {
		return web.Fail(err)
	}
	thread, err := model.Find[models.Thread](r, item.ThreadID)
	if err != nil {
		return web.Fail(err)
	}
	if err := ensureChannelAccess(r, thread.ChannelID); err != nil {
		return web.Fail(err)
	}
	recipient, err := model.Find[models.Identity](r, item.RecipientIdentityID)
	if err != nil {
		return web.Fail(err)
	}
	if !recipient.CanManageToken(models.CurrentUser(r)) {
		return web.Abort(http.StatusForbidden)
	}
	if recipient.IsArchived {
		return web.Abort(http.StatusNotFound)
	}

	type retryItemForm struct {
		ReturnTo string `json:"return_to"`
	}
	form, _ := r.Bind[retryItemForm]()
	redirectTo := safeDeliveryReturnRedirect(form.ReturnTo)

	updated, err := board.RetryInbox(r, item.RecipientIdentityID, item.ID)
	if err != nil {
		if errors.Is(err, board.ErrInboxNotRetryable) {
			replied, _ := model.Query[models.Message]().
				WhereEq("thread_id", item.ThreadID).
				WhereEq("sender_identity_id", item.RecipientIdentityID).
				WhereEq("reply_to_message_id", item.MessageID).
				Exists(r)
			inertia.Flash(r, "error", retryConflictMessage(item, recipient.Handle, replied))
			return web.Redirect(redirectTo)
		}
		return web.Fail(err)
	}

	inertia.Flash(r, "success", fmt.Sprintf("Requeued @%s inbox item (retry %d/%d)", recipient.Handle, updated.RetryCount, maxInboxRetries))
	return web.Redirect(redirectTo)
}
