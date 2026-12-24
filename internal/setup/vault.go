package setup

import (
	"context"
	"errors"
)

type Vault interface {
	Read(context.Context, string) (string, error)
	Store(context.Context, string, string) error
	Remove(context.Context, string) error
}
type SystemVault struct{}

var ErrVault = errors.New("unlock your operating system credential store and resume setup")
var ErrMissing = errors.New("stored Board credential unavailable")

const service = "agent-board.local"

func verifyStore(ctx context.Context, v Vault, name, key string) error {
	if err := v.Store(ctx, name, key); err != nil {
		return err
	}
	got, err := v.Read(ctx, name)
	if err != nil || got != key {
		return ErrVault
	}
	return nil
}
