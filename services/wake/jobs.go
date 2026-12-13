package wake

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

const maxAttempts = 3

// Drain recovers work missed by the immediate listener and runs due retries.
func Drain(ctx context.Context) error {
	now := date.Now(ctx).UTC()
	// A worker that died during the HTTP request may already have started a remote agent.
	if _, err := db.Table("cloud_wakes").WhereEq("state", "dispatching").
		Where("started_at", "<", now.Add(-2*time.Minute)).
		Update(ctx, db.Values{"state": "uncertain", "last_error": "Check runner status before retrying"}); err != nil {
		return err
	}
	var jobs []models.CloudWake
	if err := db.Table("cloud_wakes").WhereEq("state", "pending").Where("available_at", "<=", now).
		OrderBy("available_at").OrderBy("id").Limit(100).GetInto(ctx, &jobs); err != nil {
		return err
	}
	var failures []error
	for _, job := range jobs {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := deliverJob(ctx, job); err != nil {
			failures = append(failures, fmt.Errorf("cloud wake %d: %w", job.ID, err))
		}
	}
	return errors.Join(failures...)
}

// Deliver uses the same durable job and dispatch guard as scheduled recovery.
func Deliver(ctx context.Context, inboxID int64) error {
	var jobs []models.CloudWake
	if err := db.Table("cloud_wakes").WhereEq("inbox_id", inboxID).WhereEq("state", "pending").
		Where("available_at", "<=", date.Now(ctx).UTC()).GetInto(ctx, &jobs); err != nil {
		return err
	}
	for _, job := range jobs {
		if err := deliverJob(ctx, job); err != nil {
			return err
		}
	}
	return nil
}

func deliverJob(ctx context.Context, job models.CloudWake) error {
	item, err := model.Find[models.InboxItem](ctx, job.InboxID)
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if item.State != "unread" || item.RetryCount != job.RetryCount {
		return skipJob(ctx, job)
	}
	recipient, err := model.Find[models.Identity](ctx, item.RecipientIdentityID)
	if err != nil {
		return err
	}
	target, err := resolveWakeTarget(ctx, &recipient, item.ProjectID)
	if err != nil {
		return err
	}
	if recipient.IsArchived || target == nil || models.WakeTargetHash(target.format, target.url) != job.TargetHash {
		return skipJob(ctx, job)
	}
	payload, err := buildPayload(ctx, &item, &recipient)
	if err != nil {
		return err
	}
	allowed, err := models.CanIdentityAccessChannelID(ctx, payload.Thread.ChannelID, &recipient)
	if err != nil {
		return err
	}
	if !allowed {
		return skipJob(ctx, job)
	}

	claimed, err := startAttempt(ctx, job)
	if err != nil || !claimed {
		return err
	}
	sendErr := send(ctx, target, payload, job.ID)
	return recordAttempt(ctx, job, &recipient, target, sendErr)
}

func startAttempt(ctx context.Context, job models.CloudWake) (bool, error) {
	// Commit the attempt before network I/O. Only one listener or scheduler can win.
	var claimed bool
	err := db.Transaction(ctx, func(tx context.Context) error {
		var unread []models.InboxItem
		if err := db.Table("inbox_items").WhereEq("id", job.InboxID).WhereEq("state", "unread").
			WhereEq("retry_count", job.RetryCount).LockForUpdate().GetInto(tx, &unread); err != nil {
			return err
		}
		if len(unread) == 0 {
			return skipJob(tx, job)
		}
		n, err := pendingJob(job).Update(tx, db.Values{
			"state": "dispatching", "started_at": date.Now(tx).UTC(), "attempts": job.Attempts + 1,
		})
		claimed = n == 1
		return err
	})
	return claimed, err
}

func recordAttempt(ctx context.Context, job models.CloudWake, recipient *models.Identity, target *wakeTarget, sendErr error) error {
	now := date.Now(ctx).UTC()
	values := db.Values{"state": "sent", "last_error": nil}
	if sendErr != nil {
		values["last_error"] = truncate(sendErr.Error(), maxErrorChars)
		values["state"] = "failed"
		var failure *deliveryError
		if errors.As(sendErr, &failure) {
			switch {
			case failure.uncertain:
				values["state"] = "uncertain"
			case failure.retryable && job.Attempts+1 < maxAttempts:
				values["state"] = "pending"
				values["available_at"] = now.Add(time.Minute << job.Attempts)
			}
		}
	}
	_, err := db.Table("cloud_wakes").WhereEq("id", job.ID).WhereEq("state", "dispatching").
		WhereEq("attempts", job.Attempts+1).Update(ctx, values)
	if err != nil {
		return errors.Join(sendErr, err)
	}
	updates := db.Values{"wake_last_fired_at": now, "wake_last_error": values["last_error"]}
	if target.binding != nil {
		err = model.Update(ctx, target.binding, updates)
	} else {
		err = model.Update(ctx, recipient, updates)
	}
	return errors.Join(sendErr, err)
}

func pendingJob(job models.CloudWake) *db.Query {
	return db.Table("cloud_wakes").WhereEq("id", job.ID).WhereEq("state", "pending").WhereEq("attempts", job.Attempts)
}

func skipJob(ctx context.Context, job models.CloudWake) error {
	_, err := pendingJob(job).Update(ctx, db.Values{"state": "skipped"})
	return err
}
