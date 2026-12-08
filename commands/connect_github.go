package commands

import (
	"context"
	"flag"
	"strings"

	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/database/seeders"
	"app/models"
)

type ConnectGithub struct {
	repo             string
	channel          string
	syncIssues       bool
	syncComments     bool
	pushHandoffsOnly bool
}

func (*ConnectGithub) Name() string { return "board:connect-github" }
func (*ConnectGithub) Description() string {
	return "Connect or update a GitHub repository integration for inbound/outbound sync"
}

func (cmd *ConnectGithub) Flags(flags *flag.FlagSet) {
	flags.StringVar(&cmd.repo, "repo", "", "GitHub repository in owner/repo format (required)")
	flags.StringVar(&cmd.channel, "channel", "engineering", "Default channel slug")
	flags.BoolVar(&cmd.syncIssues, "sync-issues", true, "Sync GitHub issues and PRs")
	flags.BoolVar(&cmd.syncComments, "sync-comments", true, "Sync GitHub issue/PR comments")
	flags.BoolVar(&cmd.pushHandoffsOnly, "push-handoffs-only", true, "Only push /handoff or explicit sync messages back to GitHub")
}

func (cmd *ConnectGithub) Run(ctx context.Context, c *console.Console) error {
	repo := strings.TrimSpace(cmd.repo)
	parts := strings.Split(repo, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return console.Usagef("--repo must be in owner/repo format")
	}

	if err := seeders.BoardDefaults(ctx); err != nil {
		return err
	}

	channelSlug := models.SanitizeHandle(cmd.channel)
	ch, err := model.Query[models.Channel]().WhereEq("slug", channelSlug).First(ctx)
	if err != nil {
		return err
	}

	existing, err := model.Query[models.GithubIntegration]().WhereEq("repo", repo).First(ctx)
	if err == nil {
		if err := model.Update(ctx, &existing, db.Values{
			"default_channel_id": ch.ID,
			"sync_issues":        cmd.syncIssues,
			"sync_comments":      cmd.syncComments,
			"push_handoffs_only": cmd.pushHandoffsOnly,
		}); err != nil {
			return err
		}
		c.Successf("Updated GitHub integration %s -> #%s", repo, ch.Slug)
		return nil
	}
	if !db.IsNotFound(err) {
		return err
	}

	integration := models.GithubIntegration{
		Repo:             repo,
		DefaultChannelID: ch.ID,
		SyncIssues:       cmd.syncIssues,
		SyncComments:     cmd.syncComments,
		PushHandoffsOnly: cmd.pushHandoffsOnly,
	}
	if err := model.Create(ctx, &integration); err != nil {
		return err
	}

	c.Successf("Connected GitHub repository %s -> #%s", repo, ch.Slug)
	return nil
}
