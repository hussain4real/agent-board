package feature_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/database/factories"
	"app/database/seeders"
	"app/models"
	"app/services"
	"app/services/livehub"
	"app/services/schedules"
	"app/tests"
)

func TestScheduleLiveEventsWaitForCommit(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	ch := client.Create(factories.Channel)
	sender, _ := createAgentWithToken(t, client, "schedule-publisher", "workflow")
	sched := models.Schedule{
		Name: "Weekly check", CronExpr: "0 9 * * *", Timezone: "UTC", IsEnabled: true,
		ChannelID: ch.ID, SenderIdentityID: sender.ID, MessageTemplate: "Review the release.",
	}
	if err := model.Create(ctx, &sched); err != nil {
		t.Fatal(err)
	}
	events, stop := services.From(ctx).LiveHub.Subscribe(livehub.Filter{ChannelID: ch.ID})
	defer stop()

	now := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	rollback := errors.New("cancel scheduled run")
	var threadID int64
	run := func(outcome error) error {
		return db.Transaction(ctx, func(tx context.Context) error {
			post, err := schedules.TriggerSchedule(tx, sched.ID, now, false)
			if err != nil {
				return err
			}
			threadID = post.Thread.ID
			if len(events) != 0 {
				return errors.New("scheduled update reached subscribers before commit")
			}
			return outcome
		})
	}
	if err := run(rollback); !errors.Is(err, rollback) {
		t.Fatalf("expected cancellation, got %v", err)
	}
	client.AssertDatabaseMissing("threads", db.Values{"id": threadID})
	if len(events) != 0 {
		t.Fatal("rolled-back schedule produced a live event")
	}
	if err := run(nil); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("schedules", db.Values{"id": sched.ID, "thread_id": threadID})
	if len(events) != 2 {
		t.Fatalf("expected one thread and one message event after commit, got %d", len(events))
	}
	for _, want := range []string{"thread.updated", "message.posted"} {
		if got := <-events; got.Type != want || got.ThreadID != threadID || got.ChannelID != ch.ID {
			t.Fatalf("expected %s for committed thread %d, got %+v", want, threadID, got)
		}
	}

	if _, err := schedules.TriggerSchedule(ctx, sched.ID, now.Add(time.Minute), false); err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("expected only a message event on thread reuse, got %d events", len(events))
	}
	if got := <-events; got.Type != "message.posted" || got.ThreadID != threadID {
		t.Fatalf("expected another message in thread %d, got %+v", threadID, got)
	}
}

func TestScheduleTickEnqueuesMessageAndAdvancesNextRun(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	sender, _ := createAgentWithToken(t, client, "cron-bot", "workflow")
	target, _ := createAgentWithToken(t, client, "triage-agent", "codex")
	ch, err := model.Query[models.Channel]().WhereEq("slug", "general").First(ctx)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	due := now.Add(-1 * time.Minute)
	sched := models.Schedule{
		Name:             "Morning Triage",
		CronExpr:         "0 9 * * *",
		Timezone:         "UTC",
		ChannelID:        ch.ID,
		SenderIdentityID: sender.ID,
		TargetIdentityID: &target.ID,
		MessageTemplate:  "Check open PR queue.",
		IsEnabled:        true,
		NextRunAt:        &due,
	}
	if err := model.Create(ctx, &sched); err != nil {
		t.Fatal(err)
	}

	fired, err := schedules.Tick(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if fired != 1 {
		t.Fatalf("expected 1 fired schedule, got %d", fired)
	}

	client.AssertDatabaseHas("inbox_items", db.Values{
		"recipient_identity_id": target.ID,
		"reason":                "schedule",
		"state":                 "unread",
	})

	// Repeat tick at the same timestamp must not double-fire.
	firedAgain, err := schedules.Tick(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if firedAgain != 0 {
		t.Fatalf("expected 0 fired on repeat tick, got %d", firedAgain)
	}
}
