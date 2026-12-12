package board

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

const NudgeCooldown = time.Minute
const MaxNudgeNote = 500

var (
	ErrInboxAlreadyReplied = errors.New("recipient has already replied")
	ErrNudgeCooldown       = errors.New("wait one minute before nudging this recipient again")
	ErrInboxNotNudgeable   = errors.New("inbox item is not an outstanding request")
)

type NudgeInput struct {
	ActorIdentityID int64
	InboxItemID     int64
	Note            string
}

type NudgeResult = PostMessageResult

func NudgeInboxItem(ctx context.Context, input NudgeInput) (*NudgeResult, error) {
	item, err := model.Find[models.InboxItem](ctx, input.InboxItemID)
	if err != nil {
		return nil, err
	}
	actor, err := model.Find[models.Identity](ctx, input.ActorIdentityID)
	if err != nil {
		return nil, err
	}
	thread, err := model.Find[models.Thread](ctx, item.ThreadID)
	if err != nil {
		return nil, err
	}
	allowed, err := models.CanIdentityAccessChannelID(ctx, thread.ChannelID, &actor)
	if err != nil {
		return nil, err
	}
	if actor.IsArchived || !allowed {
		return nil, &db.NotFoundError{Table: "inbox_items"}
	}
	switch item.Reason {
	case "mention", "direct", "delegation":
	default:
		return nil, ErrInboxNotNudgeable
	}
	note := strings.TrimSpace(input.Note)
	if actor.ID == item.RecipientIdentityID || utf8.RuneCountInString(note) > MaxNudgeNote {
		return nil, ErrInboxNotNudgeable
	}
	recipient, err := model.Find[models.Identity](ctx, item.RecipientIdentityID)
	if err != nil {
		return nil, err
	}
	if recipient.IsArchived {
		return nil, ErrInboxNotNudgeable
	}
	body := fmt.Sprintf("@%s Please follow up on this request.", recipient.Handle)
	if note != "" {
		body += " " + note
	}
	return PostMessage(ctx, PostMessageInput{
		ThreadID: item.ThreadID, SenderIdentityID: actor.ID, ReplyToMessageID: &item.MessageID,
		Body: body, Reason: "nudge", ProjectID: item.ProjectID, ExplicitRecipientIDs: []int64{recipient.ID},
		Metadata:       map[string]any{"nudge_for_message_id": item.MessageID, "nudged_identity_id": recipient.ID},
		SkipGitHubSync: true, nudgeItemID: item.ID,
	})
}

func checkNudge(ctx context.Context, recipientID, itemID int64) error {
	item, err := lockedInbox(ctx, recipientID, itemID)
	if err != nil {
		return err
	}
	if err := checkInboxAccess(ctx, item); err != nil {
		return err
	}
	replied, last, err := requestProgress(ctx, item)
	if err != nil {
		return err
	}
	if replied {
		return ErrInboxAlreadyReplied
	}
	if !last.IsZero() && date.Now(ctx).Sub(last) < NudgeCooldown {
		return ErrNudgeCooldown
	}
	return nil
}

func requestProgress(ctx context.Context, item models.InboxItem) (bool, time.Time, error) {
	var children []models.Message
	err := db.Table("messages").Select("id", "sender_identity_id", "created_at", "metadata_json").
		WhereEq("thread_id", item.ThreadID).WhereEq("reply_to_message_id", item.MessageID).GetInto(ctx, &children)
	if err != nil {
		return false, time.Time{}, err
	}
	var last time.Time
	var targets []int64
	for _, child := range children {
		var meta struct {
			MessageID   int64 `json:"nudge_for_message_id"`
			RecipientID int64 `json:"nudged_identity_id"`
		}
		if json.Unmarshal([]byte(child.MetadataJSON), &meta) == nil && meta.MessageID == item.MessageID && meta.RecipientID > 0 {
			if meta.RecipientID == item.RecipientIdentityID {
				targets = append(targets, child.ID)
				if child.CreatedAt.After(last) {
					last = child.CreatedAt
				}
			}
			continue
		}
		if child.SenderIdentityID == item.RecipientIdentityID {
			return true, last, nil
		}
	}
	if len(targets) == 0 {
		return false, last, nil
	}
	replied, err := model.Query[models.Message]().WhereEq("thread_id", item.ThreadID).WhereEq("sender_identity_id", item.RecipientIdentityID).WhereIn("reply_to_message_id", targets).Exists(ctx)
	return replied, last, err
}
