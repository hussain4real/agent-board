package board

import (
	"context"
	"errors"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services"
	"app/services/inboxhub"
)

var ErrInboxNotRetryable = errors.New("inbox item is not eligible for retry")
var ErrDeliveryConflict = errors.New("delivery attempt is no longer active")

func lockedInbox(ctx context.Context, identityID, itemID int64) (models.InboxItem, error) {
	var rows []models.InboxItem
	err := db.Table("inbox_items").WhereEq("id", itemID).WhereEq("recipient_identity_id", identityID).
		LockForUpdate().GetInto(ctx, &rows)
	if err != nil {
		return models.InboxItem{}, err
	}
	if len(rows) == 0 {
		return models.InboxItem{}, &db.NotFoundError{Table: "inbox_items"}
	}
	return rows[0], nil
}

func checkInboxAccess(ctx context.Context, item models.InboxItem) error {
	recipient, err := model.Find[models.Identity](ctx, item.RecipientIdentityID)
	if err != nil {
		return err
	}
	thread, err := model.Find[models.Thread](ctx, item.ThreadID)
	if err != nil {
		return err
	}
	allowed, err := models.CanIdentityAccessChannelID(ctx, thread.ChannelID, &recipient)
	if err != nil {
		return err
	}
	if !allowed || recipient.IsArchived {
		return &db.NotFoundError{Table: "inbox_items"}
	}
	return nil
}

func ReportDelivery(ctx context.Context, identityID, itemID int64, worker, stage string) (models.InboxItem, error) {
	var item models.InboxItem
	err := db.Transaction(ctx, func(tx context.Context) error {
		current, err := lockedInbox(tx, identityID, itemID)
		if err != nil {
			return err
		}
		if current.ClaimedBy == nil || *current.ClaimedBy != worker || worker == "" {
			return ErrDeliveryConflict
		}
		now := date.Now(tx).UTC()
		values := db.Values{"delivery_stage": stage}
		switch stage {
		case "dispatching":
			if current.State != "claimed" || current.DeliveryStage != "claimed" || current.LeaseExpiresAt == nil || !current.LeaseExpiresAt.After(now) {
				return ErrDeliveryConflict
			}
		case "queued", "dispatched", "failed", "uncertain":
			if current.DeliveryStage != "dispatching" {
				return ErrDeliveryConflict
			}
			if (stage == "failed" || stage == "uncertain") && current.State != "claimed" {
				return ErrDeliveryConflict
			}
			switch stage {
			case "failed":
				values["state"] = "failed"
				values["last_error"] = "Runner unavailable before handoff"
			case "uncertain":
				values["last_error"] = "Handoff unconfirmed; check runner status"
			default:
				values["dispatched_at"] = now
			}
		default:
			return ErrDeliveryConflict
		}
		if err := model.Update(tx, &current, values); err != nil {
			return err
		}
		item, err = model.Find[models.InboxItem](tx, itemID)
		return err
	})
	if err == nil {
		notifyInboxUpdated(ctx, item)
	}
	return item, err
}

func RetryInbox(ctx context.Context, identityID, itemID int64) (models.InboxItem, error) {
	return RetryInboxAttempt(ctx, identityID, itemID, "")
}

func RetryInboxAttempt(ctx context.Context, identityID, itemID int64, worker string) (models.InboxItem, error) {
	var item models.InboxItem
	err := db.Transaction(ctx, func(tx context.Context) error {
		current, err := lockedInbox(tx, identityID, itemID)
		if err != nil {
			return err
		}
		if !current.CanRetry() {
			return ErrInboxNotRetryable
		}
		if worker != "" && (current.RetryCount >= models.MaxInboxRetries-1 || current.ClaimedBy == nil || *current.ClaimedBy != worker) {
			return ErrInboxNotRetryable
		}
		if err := checkInboxAccess(tx, current); err != nil {
			return err
		}
		replied, _, err := requestProgress(tx, current)
		if err != nil {
			return err
		}
		if replied {
			return ErrInboxNotRetryable
		}
		if err := model.Update(tx, &current, db.Values{
			"state": "unread", "delivery_stage": "pending", "retry_count": current.RetryCount + 1,
			"claimed_by": nil, "claimed_at": nil, "lease_expires_at": nil, "last_error": nil,
		}); err != nil {
			return err
		}
		item, err = model.Find[models.InboxItem](tx, itemID)
		if err != nil {
			return err
		}
		return enqueueCloudWakes(tx, []models.InboxItem{item})
	})
	if err != nil {
		return models.InboxItem{}, err
	}
	if svcs := services.From(ctx); svcs != nil && svcs.InboxHub != nil {
		if push, err := BuildPushEventForInboxItem(ctx, &item); err == nil {
			publishInboxAfterCommit(ctx, svcs.InboxHub, push)
		}
	}
	notifyInboxUpdated(ctx, item)
	return item, nil
}

func publishInboxAfterCommit(ctx context.Context, hub *inboxhub.Hub, push inboxhub.InboxPushEvent) {
	_ = db.AfterCommit(ctx, func(context.Context) error {
		if hub.PublishToMode(push, inboxhub.ModeSession) == 0 {
			hub.PublishToMode(push, inboxhub.ModeSpawner)
		}
		return nil
	})
}
