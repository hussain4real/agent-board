package commands

import (
	"context"

	"go.laravel.com/console"

	"app/services/wake"
)

type DrainWakes struct{}

func (*DrainWakes) Name() string { return "wakes:drain" }
func (*DrainWakes) Description() string {
	return "Recover pending cloud wakes and retry confirmed rejections"
}
func (*DrainWakes) Run(ctx context.Context, _ *console.Console) error {
	return wake.Drain(ctx)
}
