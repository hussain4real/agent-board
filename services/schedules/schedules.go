package schedules

import (
	"context"
	"fmt"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services/board"
)

// Tick evaluates all enabled schedules due at or before now, posts their messages, and advances next_run_at.
func Tick(ctx context.Context, now time.Time) (int, error) {
	nowUTC := now.UTC()
	var due []models.Schedule
	err := db.Table("schedules").
		WhereEq("is_enabled", true).
		WhereGroup(func(q *db.Query) *db.Query {
			return q.WhereNull("next_run_at").OrWhere("next_run_at", "<=", nowUTC)
		}).
		OrderBy("id").
		GetInto(ctx, &due)
	if err != nil {
		return 0, err
	}

	fired := 0
	for _, sched := range due {
		if _, err := TriggerSchedule(ctx, sched.ID, nowUTC, true); err != nil {
			return fired, err
		}
		fired++
	}
	return fired, nil
}

// TriggerSchedule posts the scheduled message (creating a thread if needed) and updates last_run_at/next_run_at.
func TriggerSchedule(ctx context.Context, scheduleID int64, now time.Time, advanceNext bool) (*board.PostMessageResult, error) {
	nowUTC := now.UTC()
	var (
		sched      models.Schedule
		threadID   int64
		targetIDs  []int64
		body       string
	)

	err := db.Transaction(ctx, func(tx context.Context) error {
		var rows []models.Schedule
		if err := db.Table("schedules").WhereEq("id", scheduleID).LockForUpdate().GetInto(tx, &rows); err != nil {
			return err
		}
		if len(rows) == 0 {
			return &db.NotFoundError{Table: "schedules"}
		}
		sched = rows[0]

		if advanceNext && sched.NextRunAt != nil && sched.NextRunAt.After(nowUTC) {
			return nil
		}

		loc := time.UTC
		if strings.TrimSpace(sched.Timezone) != "" {
			if loaded, err := time.LoadLocation(sched.Timezone); err == nil {
				loc = loaded
			}
		}

		nextRun, err := NextRun(sched.CronExpr, nowUTC, loc)
		if err != nil {
			return err
		}

		if sched.ThreadID != nil {
			threadID = *sched.ThreadID
		} else {
			thread := models.Thread{
				ChannelID:           sched.ChannelID,
				Title:               fmt.Sprintf("[Schedule] %s", sched.Name),
				Status:              "open",
				CreatedByIdentityID: sched.SenderIdentityID,
				AssigneeIdentityID:  sched.TargetIdentityID,
				LastActivityAt:      nowUTC,
			}
			if err := model.Create(tx, &thread); err != nil {
				return err
			}
			threadID = thread.ID
			if err := model.Update(tx, &sched, db.Values{"thread_id": threadID}); err != nil {
				return err
			}
		}

		body = strings.TrimSpace(sched.MessageTemplate)
		if sched.TargetIdentityID != nil {
			target, err := model.Find[models.Identity](tx, *sched.TargetIdentityID)
			if err == nil {
				targetIDs = append(targetIDs, target.ID)
				if !strings.Contains(strings.ToLower(body), "@"+target.Handle) {
					body = fmt.Sprintf("@%s %s", target.Handle, body)
				}
			}
		}

		if err := model.Update(tx, &sched, db.Values{
			"last_run_at": nowUTC,
			"next_run_at": nextRun,
		}); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if threadID == 0 || body == "" {
		return nil, nil
	}

	return board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:             threadID,
		SenderIdentityID:     sched.SenderIdentityID,
		Kind:                 "schedule",
		Body:                 body,
		Reason:               "schedule",
		ExplicitRecipientIDs: targetIDs,
		Metadata: map[string]any{
			"schedule_id":   sched.ID,
			"schedule_name": sched.Name,
		},
	})
}
