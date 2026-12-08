package commands

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"golang.org/x/crypto/bcrypt"

	"app/database/seeders"
	"app/models"
)

type CreateUser struct {
	email    string
	name     string
	password string
	handle   string
}

func (*CreateUser) Name() string { return "board:create-user" }
func (*CreateUser) Description() string {
	return "Provision or update a human user and linked @handle identity (for invite-only production)"
}

func (cmd *CreateUser) Flags(flags *flag.FlagSet) {
	flags.StringVar(&cmd.email, "email", "", "User email address (required)")
	flags.StringVar(&cmd.name, "name", "", "Display name")
	flags.StringVar(&cmd.password, "password", "", "Password (required for new user)")
	flags.StringVar(&cmd.handle, "handle", "", "Optional preferred @handle")
}

func (cmd *CreateUser) Run(ctx context.Context, c *console.Console) error {
	email := strings.ToLower(strings.TrimSpace(cmd.email))
	if email == "" {
		return console.Usagef("--email is required")
	}

	if err := seeders.BoardDefaults(ctx); err != nil {
		return err
	}

	var hashedPtr *string
	if strings.TrimSpace(cmd.password) != "" {
		if len(cmd.password) < 8 {
			return errors.New("password must be at least 8 characters")
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(cmd.password), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		h := string(hash)
		hashedPtr = &h
	}

	existing, err := model.Query[models.User]().WhereEq("email", email).First(ctx)
	var user models.User
	if err == nil {
		updates := db.Values{}
		if strings.TrimSpace(cmd.name) != "" {
			updates["name"] = strings.TrimSpace(cmd.name)
		}
		if hashedPtr != nil {
			updates["password"] = *hashedPtr
		}
		if len(updates) > 0 {
			if err := model.Update(ctx, &existing, updates); err != nil {
				return err
			}
		}
		user, err = model.Find[models.User](ctx, existing.ID)
		if err != nil {
			return err
		}
	} else if db.IsNotFound(err) {
		if hashedPtr == nil {
			return console.Usagef("--password is required when creating a new user")
		}
		name := strings.TrimSpace(cmd.name)
		if name == "" {
			name = strings.Split(email, "@")[0]
		}
		now := time.Now().UTC()
		user = models.User{
			Name:            name,
			Email:           email,
			EmailVerifiedAt: &now,
			Password:        hashedPtr,
		}
		if err := model.Create(ctx, &user); err != nil {
			return err
		}
	} else {
		return err
	}

	identity, err := models.EnsureHumanIdentityWithPreferredHandle(ctx, &user, cmd.handle)
	if err != nil {
		return err
	}

	c.Successf("Provisioned user %s (@%s)", user.Email, identity.Handle)
	c.Line(fmt.Sprintf("email=%s handle=@%s user_id=%d identity_id=%d", user.Email, identity.Handle, user.ID, identity.ID))
	return nil
}
