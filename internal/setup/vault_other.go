//go:build !linux && !windows && (!darwin || !cgo)

package setup

import "context"

func (SystemVault) Read(context.Context, string) (string, error) { return "", ErrVault }
func (SystemVault) Store(context.Context, string, string) error  { return ErrVault }
func (SystemVault) Remove(context.Context, string) error         { return ErrVault }
