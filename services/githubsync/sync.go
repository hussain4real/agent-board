package githubsync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services/board"
)

const boardMarkerPrefix = "<!-- agent-board:msg:"

type SyncResult struct {
	Ignored   bool   `json:"ignored"`
	Reason    string `json:"reason,omitempty"`
	ThreadID  int64  `json:"thread_id,omitempty"`
	MessageID int64  `json:"message_id,omitempty"`
}

type webhookPayload struct {
	Action string `json:"action"`
	Repo   struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
	Sender struct {
		Login string `json:"login"`
	} `json:"sender"`
	Issue *struct {
		Number  int64  `json:"number"`
		Title   string `json:"title"`
		Body    string `json:"body"`
		State   string `json:"state"`
		HTMLURL string `json:"html_url"`
		User    struct {
			Login string `json:"login"`
		} `json:"user"`
		PullRequest *json.RawMessage `json:"pull_request"`
	} `json:"issue"`
	PullRequest *struct {
		Number  int64  `json:"number"`
		Title   string `json:"title"`
		Body    string `json:"body"`
		State   string `json:"state"`
		Draft   bool   `json:"draft"`
		HTMLURL string `json:"html_url"`
		User    struct {
			Login string `json:"login"`
		} `json:"user"`
	} `json:"pull_request"`
	Comment *struct {
		ID      int64  `json:"id"`
		Body    string `json:"body"`
		HTMLURL string `json:"html_url"`
		User    struct {
			Login string `json:"login"`
		} `json:"user"`
	} `json:"comment"`
}

// ResolveWebhookSecret looks up the repo-specific webhook secret from github_integrations or falls back to globalSecret.
func ResolveWebhookSecret(ctx context.Context, payload []byte, globalSecret string) string {
	var peek struct {
		Repository struct {
			FullName string `json:"full_name"`
		} `json:"repository"`
	}
	if err := json.Unmarshal(payload, &peek); err == nil && strings.TrimSpace(peek.Repository.FullName) != "" {
		integration, err := model.Query[models.GithubIntegration]().WhereEq("repo", peek.Repository.FullName).First(ctx)
		if err == nil && integration.WebhookSecret != nil && strings.TrimSpace(*integration.WebhookSecret) != "" {
			return strings.TrimSpace(*integration.WebhookSecret)
		}
	}
	return strings.TrimSpace(globalSecret)
}

func HandleWebhook(ctx context.Context, eventName string, payload []byte) (*SyncResult, error) {
	var p webhookPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, fmt.Errorf("invalid GitHub webhook JSON: %w", err)
	}
	repo := strings.TrimSpace(p.Repo.FullName)
	if repo == "" {
		return &SyncResult{Ignored: true, Reason: "missing repository.full_name"}, nil
	}

	switch eventName {
	case "ping":
		return &SyncResult{Ignored: true, Reason: "pong"}, nil

	case "issues":
		if p.Issue == nil {
			return &SyncResult{Ignored: true, Reason: "missing issue payload"}, nil
		}
		if integration, err := model.Query[models.GithubIntegration]().WhereEq("repo", repo).First(ctx); err == nil && !integration.SyncIssues {
			return &SyncResult{Ignored: true, Reason: "issue sync disabled"}, nil
		}
		kind := "issue"
		if p.Issue.PullRequest != nil {
			kind = "pr"
		}
		return syncIssueOrPR(ctx, repo, kind, p.Action, p.Issue.Number, p.Issue.Title, p.Issue.Body, p.Issue.State, false, p.Issue.HTMLURL, p.Issue.User.Login)

	case "pull_request":
		if p.PullRequest == nil {
			return &SyncResult{Ignored: true, Reason: "missing pull_request payload"}, nil
		}
		if integration, err := model.Query[models.GithubIntegration]().WhereEq("repo", repo).First(ctx); err == nil && !integration.SyncIssues {
			return &SyncResult{Ignored: true, Reason: "issue/pr sync disabled"}, nil
		}
		return syncIssueOrPR(ctx, repo, "pr", p.Action, p.PullRequest.Number, p.PullRequest.Title, p.PullRequest.Body, p.PullRequest.State, p.PullRequest.Draft, p.PullRequest.HTMLURL, p.PullRequest.User.Login)

	case "issue_comment":
		if p.Issue == nil || p.Comment == nil {
			return &SyncResult{Ignored: true, Reason: "missing issue_comment payload"}, nil
		}
		if p.Action != "created" {
			return &SyncResult{Ignored: true, Reason: "ignored comment action " + p.Action}, nil
		}
		if integration, err := model.Query[models.GithubIntegration]().WhereEq("repo", repo).First(ctx); err == nil && !integration.SyncComments {
			return &SyncResult{Ignored: true, Reason: "comment sync disabled"}, nil
		}
		if strings.Contains(p.Comment.Body, boardMarkerPrefix) {
			return &SyncResult{Ignored: true, Reason: "originated from agent-board"}, nil
		}
		if p.Comment.ID > 0 {
			exists, err := model.Query[models.Message]().WhereEq("github_comment_id", p.Comment.ID).Exists(ctx)
			if err != nil {
				return nil, err
			}
			if exists {
				return &SyncResult{Ignored: true, Reason: "duplicate github_comment_id"}, nil
			}
		}
		kind := "issue"
		if p.Issue.PullRequest != nil {
			kind = "pr"
		}
		thread, _, err := ensureLinkedThread(ctx, repo, kind, p.Issue.Number, p.Issue.Title, p.Issue.State, false, p.Issue.HTMLURL, p.Issue.User.Login)
		if err != nil {
			return nil, err
		}
		sender, err := resolveGithubSender(ctx, p.Comment.User.Login)
		if err != nil {
			return nil, err
		}
		commentID := p.Comment.ID
		res, err := board.PostMessage(ctx, board.PostMessageInput{
			ThreadID:         thread.ID,
			SenderIdentityID: sender.ID,
			Kind:             "github_sync",
			Body:             p.Comment.Body,
			Reason:           "github_sync",
			GithubCommentID:  &commentID,
			SkipGitHubSync:   true,
			Metadata: map[string]any{
				"github_repo":       repo,
				"github_comment_id": commentID,
				"github_url":        p.Comment.HTMLURL,
				"github_author":     p.Comment.User.Login,
			},
		})
		if err != nil {
			if db.IsUniqueViolation(err) {
				return &SyncResult{Ignored: true, Reason: "duplicate github_comment_id"}, nil
			}
			return nil, err
		}
		return &SyncResult{
			ThreadID:  thread.ID,
			MessageID: res.Message.ID,
		}, nil

	default:
		return &SyncResult{Ignored: true, Reason: "unhandled event " + eventName}, nil
	}
}

func syncIssueOrPR(ctx context.Context, repo, kind, action string, number int64, title, body, ghState string, draft bool, htmlURL, authorLogin string) (*SyncResult, error) {
	thread, created, err := ensureLinkedThread(ctx, repo, kind, number, title, ghState, draft, htmlURL, authorLogin)
	if err != nil {
		return nil, err
	}

	var statusUpdate string
	switch action {
	case "closed":
		statusUpdate = "done"
	case "reopened":
		statusUpdate = "open"
	case "ready_for_review":
		statusUpdate = "review"
	}
	if statusUpdate != "" && thread.Status != statusUpdate {
		if err := model.Update(ctx, &thread, db.Values{"status": statusUpdate}); err == nil {
			thread.Status = statusUpdate
			board.NotifyThreadUpdated(ctx, &thread)
		}
	}

	if created {
		sender, err := resolveGithubSender(ctx, authorLogin)
		if err != nil {
			return nil, err
		}
		msgBody := strings.TrimSpace(body)
		if msgBody == "" {
			msgBody = fmt.Sprintf("Linked GitHub %s #%d: %s", strings.ToUpper(kind), number, title)
		}
		res, err := board.PostMessage(ctx, board.PostMessageInput{
			ThreadID:         thread.ID,
			SenderIdentityID: sender.ID,
			Kind:             "github_sync",
			Body:             msgBody,
			Reason:           "github_sync",
			SkipGitHubSync:   true,
			Metadata: map[string]any{
				"github_repo":         repo,
				"github_issue_number": number,
				"github_url":          htmlURL,
			},
		})
		if err != nil {
			return nil, err
		}
		return &SyncResult{ThreadID: thread.ID, MessageID: res.Message.ID}, nil
	}

	return &SyncResult{ThreadID: thread.ID}, nil
}

func ensureLinkedThread(ctx context.Context, repo, kind string, number int64, title, ghState string, draft bool, htmlURL, authorLogin string) (models.Thread, bool, error) {
	if number <= 0 {
		return models.Thread{}, false, errors.New("invalid issue/pr number")
	}
	existing, err := model.Query[models.Thread]().
		WhereEq("github_repo", repo).
		WhereEq("github_issue_number", number).
		First(ctx)
	if err == nil {
		return existing, false, nil
	}
	if !db.IsNotFound(err) {
		return models.Thread{}, false, err
	}

	channelID, err := resolveChannelForRepo(ctx, repo)
	if err != nil {
		return models.Thread{}, false, err
	}
	creator, err := resolveGithubSender(ctx, authorLogin)
	if err != nil {
		return models.Thread{}, false, err
	}

	status := "open"
	if ghState == "closed" {
		status = "done"
	} else if kind == "pr" && !draft {
		status = "review"
	}

	var projectID *int64
	if proj, pErr := models.FindProjectByRepo(ctx, repo); pErr == nil && proj != nil {
		projectID = &proj.ID
	}

	fullTitle := fmt.Sprintf("[%s#%d] %s", repo, number, strings.TrimSpace(title))
	thread := models.Thread{
		ChannelID:           channelID,
		ProjectID:           projectID,
		Title:               fullTitle,
		Status:              status,
		CreatedByIdentityID: creator.ID,
		GithubRepo:          &repo,
		GithubIssueNumber:   &number,
		GithubKind:          &kind,
		GithubURL:           &htmlURL,
		GithubSyncEnabled:   true,
		LastActivityAt:      time.Now().UTC(),
	}
	if err := model.Create(ctx, &thread); err != nil {
		if db.IsUniqueViolation(err) {
			if existing, findErr := model.Query[models.Thread]().
				WhereEq("github_repo", repo).
				WhereEq("github_issue_number", number).
				First(ctx); findErr == nil {
				return existing, false, nil
			}
		}
		return models.Thread{}, false, err
	}
	board.NotifyThreadUpdated(ctx, &thread)
	return thread, true, nil
}

func resolveChannelForRepo(ctx context.Context, repo string) (int64, error) {
	integration, err := model.Query[models.GithubIntegration]().WhereEq("repo", repo).First(ctx)
	if err == nil {
		return integration.DefaultChannelID, nil
	}
	if !db.IsNotFound(err) {
		return 0, err
	}

	if ch, err := model.Query[models.Channel]().WhereEq("github_repo", repo).First(ctx); err == nil {
		return ch.ID, nil
	}

	slug := "gh-" + models.SanitizeHandle(strings.ReplaceAll(repo, "/", "-"))
	ch, _, err := model.FirstOrCreate[models.Channel](ctx, db.Values{"slug": slug}, db.Values{
		"name":        slug,
		"description": "Auto-linked threads for " + repo,
		"github_repo": repo,
		"is_archived": false,
	})
	if err != nil {
		return 0, err
	}
	return ch.ID, nil
}

func resolveGithubSender(ctx context.Context, login string) (models.Identity, error) {
	trimmed := strings.TrimSpace(login)
	clean := "github"
	if trimmed != "" {
		clean = models.SanitizeHandle(trimmed)
	}
	ghHandle := models.SanitizeHandle("gh-" + clean)
	id, _, err := model.FirstOrCreate[models.Identity](ctx, db.Values{"handle": ghHandle}, db.Values{
		"display_name": "@" + clean + " (GitHub)",
		"kind":         "human",
		"vendor":       "human",
		"status":       "offline",
		"metadata":     `{"source":"github"}`,
	})
	return id, err
}
