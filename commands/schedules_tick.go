package commands

import (
	"context"
	"fmt"
	"time"

	"go.laravel.com/console"

	"app/services/schedules"
)

type SchedulesTick struct{}

func (*SchedulesTick) Name() string        { return "schedules:tick" }
func (*SchedulesTick) Description() string { return "Dispatch any due agent board cron schedules" }

func (*SchedulesTick) Run(ctx context.Context, c *console.Console) error {
	fired, err := schedules.Tick(ctx, time.Now().UTC())
	if err != nil {
		return err
	}
	c.Info(fmt.Sprintf("Schedules processed: %d fired.", fired))
	return nil
}
