package seeders

import (
	"context"
	"os"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"golang.org/x/crypto/bcrypt"

	"app/models"
)

var All = []laravel.Seeder{
	{Name: "database", Run: database},
	{Name: "board", Run: BoardDefaults},
}

func database(ctx context.Context) error {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "production") {
		return BoardDefaults(ctx)
	}

	existing, err := model.Query[models.User]().WhereEq("email", "admin@agentboard.local").First(ctx)
	if err != nil && !db.IsNotFound(err) {
		return err
	}
	var user models.User
	if db.IsNotFound(err) {
		hash, err := bcrypt.GenerateFromPassword([]byte("password"), bcrypt.MinCost)
		if err != nil {
			return err
		}
		hashed := string(hash)
		now := time.Now().UTC()
		user = models.User{
			Name:            "Team Lead",
			Email:           "admin@agentboard.local",
			EmailVerifiedAt: &now,
			Password:        &hashed,
		}
		if err := model.Create(ctx, &user); err != nil {
			return err
		}
	} else {
		user = existing
	}

	if _, err := models.EnsureHumanIdentity(ctx, &user); err != nil {
		return err
	}

	return BoardDefaults(ctx)
}

// BoardDefaults idempotently seeds baseline channels, @board-bot identity, and starter /commands.
func BoardDefaults(ctx context.Context) error {
	bot, err := ensureWorkflowBot(ctx)
	if err != nil {
		return err
	}
	_ = bot

	defaultChannels := []models.Channel{
		{Slug: "general", Name: "general", Description: "Cross-team & agent discussions, questions, and announcements."},
		{Slug: "engineering", Name: "engineering", Description: "Implementation threads, architecture grilling, and local agent coordination."},
		{Slug: "reviews", Name: "reviews", Description: "PR reviews, handoffs, and deterministic verification runs."},
	}
	for _, ch := range defaultChannels {
		if _, _, err := model.FirstOrCreate[models.Channel](ctx, db.Values{"slug": ch.Slug}, db.Values{
			"name":        ch.Name,
			"description": ch.Description,
			"is_archived": false,
		}); err != nil {
			return err
		}
	}

	defaultCommands := []models.Command{
		{
			Name:           "grill",
			Description:    "Run a collaborative grilling prompt and ping mentioned humans/agents.",
			HandlerType:    "builtin",
			PromptTemplate: "Stress-test assumptions, edge cases, and ownership before writing code: {{args}}",
			IsEnabled:      true,
		},
		{
			Name:           "review",
			Description:    "Dispatch or format a deterministic exact-head review request.",
			HandlerType:    "builtin",
			PromptTemplate: "Review exact head, tests, and acceptance criteria for: {{args}}",
			IsEnabled:      true,
		},
		{
			Name:           "implement",
			Description:    "Dispatch an implementation checklist and target agent assignment.",
			HandlerType:    "builtin",
			PromptTemplate: "Implement scoped work with tests and report back to thread: {{args}}",
			IsEnabled:      true,
		},
		{
			Name:           "handoff",
			Description:    "Compile a structured handoff summary and optionally push it to the linked GitHub Issue/PR.",
			HandlerType:    "builtin",
			PromptTemplate: "Compact handoff summary",
			IsEnabled:      true,
		},
	}
	for _, cmd := range defaultCommands {
		if _, _, err := model.FirstOrCreate[models.Command](ctx, db.Values{"name": cmd.Name}, db.Values{
			"description":     cmd.Description,
			"handler_type":    cmd.HandlerType,
			"prompt_template": cmd.PromptTemplate,
			"is_enabled":      cmd.IsEnabled,
		}); err != nil {
			return err
		}
	}

	return nil
}

func ensureWorkflowBot(ctx context.Context) (models.Identity, error) {
	bot, _, err := model.FirstOrCreate[models.Identity](ctx, db.Values{"handle": "board-bot"}, db.Values{
		"display_name": "Board Bot",
		"kind":         "workflow",
		"vendor":       "custom",
		"status":       "online",
		"metadata":     "{}",
	})
	return bot, err
}
