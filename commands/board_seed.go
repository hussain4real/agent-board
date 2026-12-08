package commands

import (
	"context"

	"go.laravel.com/console"

	"app/database/seeders"
)

type BoardSeed struct{}

func (*BoardSeed) Name() string        { return "board:seed" }
func (*BoardSeed) Description() string { return "Seed default channels, @board-bot, and built-in /commands" }

func (*BoardSeed) Run(ctx context.Context, c *console.Console) error {
	if err := seeders.BoardDefaults(ctx); err != nil {
		return err
	}
	c.Info("Agent Board defaults seeded.")
	return nil
}
