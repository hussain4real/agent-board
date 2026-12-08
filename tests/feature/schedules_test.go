package feature_test

import (
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/database/seeders"
	"app/models"
	"app/services/schedules"
	"app/tests"
)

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
