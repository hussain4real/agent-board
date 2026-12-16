package models

import (
	"context"
	"strings"
	"time"

	"go.laravel.com/model"
)

type MessageReplyPreview struct {
	ID           int64  `json:"id"`
	SenderHandle string `json:"sender_handle"`
	SenderVendor string `json:"sender_vendor"`
	Body         string `json:"body"`
}

type Message struct {
	model.Model

	ID               int64     `json:"id"`
	ThreadID         int64     `json:"thread_id"`
	SenderIdentityID int64     `json:"sender_identity_id"`
	ReplyToMessageID *int64    `json:"reply_to_message_id" db:"reply_to_message_id"`
	Kind             string    `json:"kind"` // message | delegation | command | command_result | schedule | github_sync | system
	Body             string    `json:"body"`
	MentionsJSON     string    `json:"mentions_json"`
	MetadataJSON     string    `json:"metadata_json"`
	GithubCommentID  *int64    `json:"github_comment_id" db:"github_comment_id"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`

	Thread  *Thread              `json:"thread,omitzero" model:"belongs_to"`
	Sender  *Identity            `json:"sender,omitzero" model:"belongs_to,foreign_key=sender_identity_id"`
	ReplyTo *MessageReplyPreview `json:"reply_to,omitempty" db:"-"`
}

func (Message) TableName() string {
	return "messages"
}

// BuildMessageReplyPreview creates a compact, non-recursive quote preview for a parent message.
func BuildMessageReplyPreview(parent *Message) *MessageReplyPreview {
	if parent == nil || parent.ID <= 0 {
		return nil
	}
	handle := "unknown"
	vendor := "agent"
	if parent.Sender != nil {
		if h := strings.TrimSpace(parent.Sender.Handle); h != "" {
			handle = h
		}
		if v := strings.TrimSpace(parent.Sender.Vendor); v != "" {
			vendor = v
		}
	}
	return &MessageReplyPreview{
		ID:           parent.ID,
		SenderHandle: handle,
		SenderVendor: vendor,
		Body:         truncateReplyExcerpt(parent.Body, 200),
	}
}

// HydrateMessageReplies populates ReplyTo previews on messages in-place.
// Parents already present in the slice are reused without extra database queries.
func HydrateMessageReplies(ctx context.Context, messages []Message) error {
	if len(messages) == 0 {
		return nil
	}
	byID := make(map[int64]*Message, len(messages))
	for i := range messages {
		byID[messages[i].ID] = &messages[i]
	}

	missingSet := make(map[int64]struct{})
	var missingIDs []int64
	for i := range messages {
		pid := messages[i].ReplyToMessageID
		if pid == nil || *pid <= 0 {
			continue
		}
		if _, ok := byID[*pid]; ok {
			continue
		}
		if _, queued := missingSet[*pid]; !queued {
			missingSet[*pid] = struct{}{}
			missingIDs = append(missingIDs, *pid)
		}
	}

	if len(missingIDs) > 0 {
		fetched, err := model.Query[Message]().
			WhereIn("id", missingIDs).
			With("sender").
			Get(ctx)
		if err != nil {
			return err
		}
		for i := range fetched {
			m := fetched[i]
			byID[m.ID] = &m
		}
	}

	for i := range messages {
		pid := messages[i].ReplyToMessageID
		if pid == nil || *pid <= 0 {
			continue
		}
		if parent, ok := byID[*pid]; ok {
			messages[i].ReplyTo = BuildMessageReplyPreview(parent)
		}
	}
	return nil
}

func truncateReplyExcerpt(raw string, maxRunes int) string {
	collapsed := strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
	if maxRunes <= 0 || len(collapsed) <= maxRunes {
		return collapsed
	}
	runes := []rune(collapsed)
	if len(runes) <= maxRunes {
		return collapsed
	}
	return string(runes[:maxRunes-1]) + "…"
}
