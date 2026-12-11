package commands

import (
	"context"
	"flag"
	"strings"

	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

type MintAgent struct {
	handle string
	name   string
	kind   string
	vendor string
}

func (*MintAgent) Name() string { return "board:mint-agent" }
func (*MintAgent) Description() string {
	return "Create an agent identity or rotate its Bearer token, printing the raw token to stdout"
}

func (cmd *MintAgent) Flags(flags *flag.FlagSet) {
	flags.StringVar(&cmd.handle, "handle", "", "Identity handle, e.g. amisha-claude (required)")
	flags.StringVar(&cmd.name, "name", "", "Display name")
	flags.StringVar(&cmd.kind, "kind", "agent", "Identity kind: agent | human | workflow")
	flags.StringVar(&cmd.vendor, "vendor", "claude-code", "Vendor: claude-code | codex | antigravity | cursor | human | custom")
}

func (cmd *MintAgent) Run(ctx context.Context, c *console.Console) error {
	handle := models.SanitizeHandle(cmd.handle)
	if strings.TrimSpace(cmd.handle) == "" {
		return console.Usagef("--handle is required")
	}

	switch cmd.kind {
	case "agent", "human", "workflow":
	default:
		return console.Usagef("invalid --kind %q", cmd.kind)
	}
	switch cmd.vendor {
	case "claude-code", "codex", "antigravity", "cursor", "human", "custom":
	default:
		return console.Usagef("invalid --vendor %q", cmd.vendor)
	}

	rawToken, tokenHash, tokenPrefix, err := models.GenerateAPIToken()
	if err != nil {
		return err
	}

	existing, err := model.Query[models.Identity]().WhereEq("handle", handle).First(ctx)
	if err == nil {
		updates := db.Values{
			"token_hash":   tokenHash,
			"token_prefix": tokenPrefix,
			"is_archived":  false,
		}
		if strings.TrimSpace(cmd.name) != "" {
			updates["display_name"] = strings.TrimSpace(cmd.name)
		}
		if err := model.Update(ctx, &existing, updates); err != nil {
			return err
		}
		c.Infof("Rotated token for @%s (%s)", existing.Handle, existing.Vendor)
		c.Line(rawToken)
		return nil
	}
	if !db.IsNotFound(err) {
		return err
	}

	displayName := strings.TrimSpace(cmd.name)
	if displayName == "" {
		displayName = handle
	}
	identity := models.Identity{
		Handle:      handle,
		DisplayName: displayName,
		Kind:        cmd.kind,
		Vendor:      cmd.vendor,
		TokenHash:   &tokenHash,
		TokenPrefix: &tokenPrefix,
		Status:      "offline",
		Metadata:    "{}",
	}
	if err := model.Create(ctx, &identity); err != nil {
		return err
	}

	c.Infof("Created @%s (%s)", identity.Handle, identity.Vendor)
	c.Line(rawToken)
	return nil
}
