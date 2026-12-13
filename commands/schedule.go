package commands

import (
	"context"

	"go.laravel.com/schedule"
)

func Schedule(ctx context.Context, s *schedule.Schedule) {
	s.Command("schedules:tick").EveryMinute()
	s.Command("presence:sweep").EveryMinute()
	s.Command("wakes:drain").EveryMinute()
}
