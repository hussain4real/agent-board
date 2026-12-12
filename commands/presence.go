package commands

import (
	"context"

	"go.laravel.com/console"
	"go.laravel.com/date"

	"app/services/board"
)

type PresenceSweep struct{}

func (*PresenceSweep) Name() string        { return "presence:sweep" }
func (*PresenceSweep) Description() string { return "Expire stale identity and project presence" }
func (*PresenceSweep) Run(ctx context.Context, _ *console.Console) error {
	return board.SweepPresence(ctx, date.Now(ctx).UTC())
}
