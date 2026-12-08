package schedules_test

import (
	"testing"
	"time"

	"app/services/schedules"
)

func TestParseCronAndNextRun(t *testing.T) {
	base := time.Date(2026, 12, 8, 8, 32, 15, 0, time.UTC)

	next, err := schedules.NextRun("*/5 * * * *", base, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 12, 8, 8, 35, 0, 0, time.UTC)
	if !next.Equal(want) {
		t.Fatalf("got %s, want %s", next, want)
	}

	// Weekday 09:00 check: Dec 8 2026 is Tuesday; Dec 11 is Friday; Dec 14 is Monday.
	friAfter := time.Date(2026, 12, 11, 9, 5, 0, 0, time.UTC)
	nextMon, err := schedules.NextRun("0 9 * * 1-5", friAfter, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	wantMon := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	if !nextMon.Equal(wantMon) {
		t.Fatalf("got %s, want %s", nextMon, wantMon)
	}

	if _, err := schedules.ParseCron("bad expr"); err == nil {
		t.Fatal("expected error for invalid cron expression")
	}
	if _, err := schedules.ParseCron("99 * * * *"); err == nil {
		t.Fatal("expected error for out-of-range minute")
	}
}
