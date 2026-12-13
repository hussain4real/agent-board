package githubsync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services/board"
	"app/services/githubclient"
)

const boardMarkerPrefix = "<!-- agent-board:msg:"

type SyncResult struct {
	Ignored    bool    `json:"ignored"`
	Reason     string  `json:"reason,omitempty"`
	ThreadID   int64   `json:"thread_id,omitempty"`
	MessageID  int64   `json:"message_id,omitempty"`
	ThreadIDs  []int64 `json:"thread_ids,omitempty"`
	MessageIDs []int64 `json:"message_ids,omitempty"`
}

type webhookPRRef struct {
	Number int64 `json:"number"`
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
		ID                  int64  `json:"id"`
		Body                string `json:"body"`
		HTMLURL             string `json:"html_url"`
		Path                string `json:"path"`
		Line                int    `json:"line"`
		OriginalLine        int    `json:"original_line"`
		CommitID            string `json:"commit_id"`
		PullRequestReviewID int64  `json:"pull_request_review_id"`
		User                struct {
			Login string `json:"login"`
		} `json:"user"`
	} `json:"comment"`
	Review *struct {
		ID       int64  `json:"id"`
		State    string `json:"state"`
		Body     string `json:"body"`
		HTMLURL  string `json:"html_url"`
		CommitID string `json:"commit_id"`
		User     struct {
			Login string `json:"login"`
		} `json:"user"`
	} `json:"review"`
	WorkflowRun *struct {
		ID         int64  `json:"id"`
		Name       string `json:"name"`
		RunNumber  int64  `json:"run_number"`
		RunAttempt int64  `json:"run_attempt"`
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
		Event      string `json:"event"`
		HeadBranch string `json:"head_branch"`
		HeadSHA    string `json:"head_sha"`
		HTMLURL    string `json:"html_url"`
		Actor      struct {
			Login string `json:"login"`
		} `json:"actor"`
		PullRequests []webhookPRRef `json:"pull_requests"`
	} `json:"workflow_run"`
	CheckSuite *struct {
		ID         int64  `json:"id"`
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
		HeadBranch string `json:"head_branch"`
		HeadSHA    string `json:"head_sha"`
		HTMLURL    string `json:"html_url"`
		App        struct {
			Name string `json:"name"`
			Slug string `json:"slug"`
		} `json:"app"`
		PullRequests []webhookPRRef `json:"pull_requests"`
	} `json:"check_suite"`
	CheckRun *struct {
		ID         int64  `json:"id"`
		Name       string `json:"name"`
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
		HeadSHA    string `json:"head_sha"`
		HTMLURL    string `json:"html_url"`
		DetailsURL string `json:"details_url"`
		Output     struct {
			Title   string `json:"title"`
			Summary string `json:"summary"`
		} `json:"output"`
		App struct {
			Name string `json:"name"`
			Slug string `json:"slug"`
		} `json:"app"`
		CheckSuite *struct {
			ID           int64          `json:"id"`
			HeadBranch   string         `json:"head_branch"`
			HeadSHA      string         `json:"head_sha"`
			PullRequests []webhookPRRef `json:"pull_requests"`
		} `json:"check_suite"`
		PullRequests []webhookPRRef `json:"pull_requests"`
	} `json:"check_run"`
}

// ResolveWebhookSecret looks up the repo-specific webhook secret from github_integrations or falls back to globalSecret.
func ResolveWebhookSecret(ctx context.Context, payload []byte, globalSecret string) string {
	var peek struct {
		Repository struct {
			FullName string `json:"full_name"`
		} `json:"repository"`
	}
	if err := json.Unmarshal(payload, &peek); err == nil && strings.TrimSpace(peek.Repository.FullName) != "" {
		if integration, err := findIntegration(ctx, strings.TrimSpace(peek.Repository.FullName)); err == nil && integration != nil && integration.WebhookSecret != nil && strings.TrimSpace(*integration.WebhookSecret) != "" {
			return strings.TrimSpace(*integration.WebhookSecret)
		}
	}
	return strings.TrimSpace(globalSecret)
}

func HandleWebhook(ctx context.Context, eventName string, payload []byte) (*SyncResult, error) {
	return HandleWebhookDelivery(ctx, eventName, "", payload)
}

func HandleWebhookDelivery(ctx context.Context, eventName, deliveryID string, payload []byte) (*SyncResult, error) {
	var p webhookPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, fmt.Errorf("invalid GitHub webhook JSON: %w", err)
	}
	repo := strings.TrimSpace(p.Repo.FullName)
	if repo == "" {
		return &SyncResult{Ignored: true, Reason: "missing repository.full_name"}, nil
	}

	if eventName == "ping" {
		return &SyncResult{Ignored: true, Reason: "pong"}, nil
	}

	// A delivery may write to several linked PRs. Record it only if every post commits.
	var result *SyncResult
	err := db.Transaction(ctx, func(tx context.Context) error {
		var err error
		result, err = syncDelivery(tx, repo, eventName, normalizeKey(deliveryID), &p)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func syncDelivery(ctx context.Context, repo, eventName, cleanDeliveryID string, p *webhookPayload) (*SyncResult, error) {
	if cleanDeliveryID != "" {
		exists, err := model.Query[models.GithubWebhookEvent]().
			WhereEq("delivery_id", cleanDeliveryID).
			Exists(ctx)
		if err != nil {
			return nil, err
		}
		if exists {
			return &SyncResult{Ignored: true, Reason: "duplicate github delivery"}, nil
		}
	}

	switch eventName {
	case "issues":
		if p.Issue == nil {
			return &SyncResult{Ignored: true, Reason: "missing issue payload"}, nil
		}
		if integration, err := findIntegration(ctx, repo); err != nil {
			return nil, err
		} else if integration != nil && !integration.SyncIssues {
			return &SyncResult{Ignored: true, Reason: "issue sync disabled"}, nil
		}
		kind := "issue"
		if p.Issue.PullRequest != nil {
			kind = "pr"
		}
		return syncIssueOrPRWithDelivery(ctx, eventName, cleanDeliveryID, repo, kind, p.Action, p.Issue.Number, p.Issue.Title, p.Issue.Body, p.Issue.State, false, p.Issue.HTMLURL, p.Issue.User.Login)

	case "pull_request":
		if p.PullRequest == nil {
			return &SyncResult{Ignored: true, Reason: "missing pull_request payload"}, nil
		}
		if integration, err := findIntegration(ctx, repo); err != nil {
			return nil, err
		} else if integration != nil && !integration.SyncIssues {
			return &SyncResult{Ignored: true, Reason: "issue/pr sync disabled"}, nil
		}
		return syncIssueOrPRWithDelivery(ctx, eventName, cleanDeliveryID, repo, "pr", p.Action, p.PullRequest.Number, p.PullRequest.Title, p.PullRequest.Body, p.PullRequest.State, p.PullRequest.Draft, p.PullRequest.HTMLURL, p.PullRequest.User.Login)

	case "issue_comment":
		return syncIssueComment(ctx, repo, cleanDeliveryID, p)

	case "pull_request_review":
		return syncPullRequestReview(ctx, repo, cleanDeliveryID, p)

	case "pull_request_review_comment":
		return syncPullRequestReviewComment(ctx, repo, cleanDeliveryID, p)

	case "workflow_run":
		return syncWorkflowRunFailure(ctx, repo, cleanDeliveryID, p)

	case "check_suite":
		return syncCheckSuiteFailure(ctx, repo, cleanDeliveryID, p)

	case "check_run":
		return syncCheckRunFailure(ctx, repo, cleanDeliveryID, p)

	default:
		return &SyncResult{Ignored: true, Reason: "unhandled event " + eventName}, nil
	}
}

func syncIssueOrPRWithDelivery(ctx context.Context, eventName, deliveryID, repo, kind, action string, number int64, title, body, ghState string, draft bool, htmlURL, authorLogin string) (*SyncResult, error) {
	var claimed *models.GithubWebhookEvent
	if deliveryID != "" {
		ev, dup, err := claimWebhookEvent(ctx, "delivery:"+deliveryID, deliveryID, eventName, repo, nil)
		if err != nil {
			return nil, err
		}
		if dup {
			return &SyncResult{Ignored: true, Reason: "duplicate github delivery"}, nil
		}
		claimed = ev
	}

	res, err := syncIssueOrPR(ctx, repo, kind, action, number, title, body, ghState, draft, htmlURL, authorLogin)
	if err != nil {
		return nil, err
	}
	if err := completeWebhookEvent(ctx, claimed, res.ThreadID, res.MessageID); err != nil {
		return nil, err
	}
	return res, nil
}

func syncIssueComment(ctx context.Context, repo, deliveryID string, p *webhookPayload) (*SyncResult, error) {
	if p.Issue == nil || p.Comment == nil {
		return &SyncResult{Ignored: true, Reason: "missing issue_comment payload"}, nil
	}
	if p.Action != "created" {
		return &SyncResult{Ignored: true, Reason: "ignored comment action " + p.Action}, nil
	}
	if integration, err := findIntegration(ctx, repo); err != nil {
		return nil, err
	} else if integration != nil && !integration.SyncComments {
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

	var dedupeKey string
	if p.Comment.ID > 0 {
		dedupeKey = fmt.Sprintf("issue_comment:%s:%d", strings.ToLower(repo), p.Comment.ID)
	} else if deliveryID != "" {
		dedupeKey = "delivery:" + deliveryID
	}

	var claimed *models.GithubWebhookEvent
	if dedupeKey != "" {
		tid := thread.ID
		ev, dup, err := claimWebhookEvent(ctx, dedupeKey, deliveryID, "issue_comment", repo, &tid)
		if err != nil {
			return nil, err
		}
		if dup {
			return &SyncResult{Ignored: true, Reason: "duplicate github_comment_id"}, nil
		}
		claimed = ev
	}

	var commentIDPtr *int64
	if p.Comment.ID > 0 {
		id := p.Comment.ID
		commentIDPtr = &id
	}
	res, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:         thread.ID,
		SenderIdentityID: sender.ID,
		Kind:             "github_sync",
		Body:             p.Comment.Body,
		Reason:           "github_sync",
		GithubCommentID:  commentIDPtr,
		SkipGitHubSync:   true,
		Metadata: map[string]any{
			"github_repo":       repo,
			"github_event":      "issue_comment",
			"github_comment_id": p.Comment.ID,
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
	if err := completeWebhookEvent(ctx, claimed, thread.ID, res.Message.ID); err != nil {
		return nil, err
	}
	return &SyncResult{
		ThreadID:  thread.ID,
		MessageID: res.Message.ID,
	}, nil
}

func syncPullRequestReview(ctx context.Context, repo, deliveryID string, p *webhookPayload) (*SyncResult, error) {
	if p.PullRequest == nil || p.PullRequest.Number <= 0 || p.Review == nil || p.Review.ID <= 0 {
		return &SyncResult{Ignored: true, Reason: "missing pull_request_review payload"}, nil
	}
	if p.Action != "submitted" {
		return &SyncResult{Ignored: true, Reason: "ignored review action " + p.Action}, nil
	}
	if integration, err := findIntegration(ctx, repo); err != nil {
		return nil, err
	} else if integration != nil && !integration.SyncComments {
		return &SyncResult{Ignored: true, Reason: "comment sync disabled"}, nil
	}
	if strings.Contains(p.Review.Body, boardMarkerPrefix) {
		return &SyncResult{Ignored: true, Reason: "originated from agent-board"}, nil
	}

	state := strings.ToLower(strings.TrimSpace(p.Review.State))
	stateLabel := reviewStateLabel(state)
	if stateLabel == "" {
		return &SyncResult{Ignored: true, Reason: "ignored review state " + state}, nil
	}
	reviewBody := strings.TrimSpace(p.Review.Body)
	if state == "commented" && reviewBody == "" {
		return &SyncResult{Ignored: true, Reason: "empty commented review"}, nil
	}

	thread, found, err := findLinkedThread(ctx, repo, p.PullRequest.Number)
	if err != nil {
		return nil, err
	}
	if !found {
		return &SyncResult{Ignored: true, Reason: "no linked thread"}, nil
	}

	reviewer := firstNonEmpty(p.Review.User.Login, p.Sender.Login, "github")
	sender, err := resolveGithubSender(ctx, reviewer)
	if err != nil {
		return nil, err
	}

	dedupeKey := fmt.Sprintf("pull_request_review:%s:%d", strings.ToLower(repo), p.Review.ID)
	tid := thread.ID
	claimed, dup, err := claimWebhookEvent(ctx, dedupeKey, deliveryID, "pull_request_review", repo, &tid)
	if err != nil {
		return nil, err
	}
	if dup {
		return &SyncResult{Ignored: true, Reason: "duplicate github review"}, nil
	}

	reviewURL := firstNonEmpty(p.Review.HTMLURL, p.PullRequest.HTMLURL)
	var b strings.Builder
	fmt.Fprintf(&b, "**GitHub PR Review (%s)** on PR #%d by `%s`", stateLabel, p.PullRequest.Number, "@"+inlineCode(reviewer))
	if sha := shortSHA(p.Review.CommitID); sha != "" {
		fmt.Fprintf(&b, " (`%s`)", inlineCode(sha))
	}
	if link := markdownLink("View review", reviewURL); link != "" {
		b.WriteString(" — " + link)
	}
	if reviewBody != "" {
		b.WriteString("\n\n" + reviewBody)
	}

	res, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:         thread.ID,
		SenderIdentityID: sender.ID,
		Kind:             "github_sync",
		Body:             b.String(),
		Reason:           "github_sync",
		SkipGitHubSync:   true,
		Metadata: map[string]any{
			"github_repo":       repo,
			"github_event":      "pull_request_review",
			"github_pr_number":  p.PullRequest.Number,
			"github_review_id":  p.Review.ID,
			"github_state":      state,
			"github_commit_sha": strings.TrimSpace(p.Review.CommitID),
			"github_url":        reviewURL,
			"github_author":     reviewer,
		},
	})
	if err != nil {
		return nil, err
	}
	if err := completeWebhookEvent(ctx, claimed, thread.ID, res.Message.ID); err != nil {
		return nil, err
	}
	return &SyncResult{
		ThreadID:  thread.ID,
		MessageID: res.Message.ID,
	}, nil
}

func syncPullRequestReviewComment(ctx context.Context, repo, deliveryID string, p *webhookPayload) (*SyncResult, error) {
	if p.PullRequest == nil || p.PullRequest.Number <= 0 || p.Comment == nil || p.Comment.ID <= 0 {
		return &SyncResult{Ignored: true, Reason: "missing pull_request_review_comment payload"}, nil
	}
	if p.Action != "created" {
		return &SyncResult{Ignored: true, Reason: "ignored review comment action " + p.Action}, nil
	}
	if integration, err := findIntegration(ctx, repo); err != nil {
		return nil, err
	} else if integration != nil && !integration.SyncComments {
		return &SyncResult{Ignored: true, Reason: "comment sync disabled"}, nil
	}
	if strings.Contains(p.Comment.Body, boardMarkerPrefix) {
		return &SyncResult{Ignored: true, Reason: "originated from agent-board"}, nil
	}
	commentBody := strings.TrimSpace(p.Comment.Body)
	if commentBody == "" {
		return &SyncResult{Ignored: true, Reason: "empty review comment"}, nil
	}

	thread, found, err := findLinkedThread(ctx, repo, p.PullRequest.Number)
	if err != nil {
		return nil, err
	}
	if !found {
		return &SyncResult{Ignored: true, Reason: "no linked thread"}, nil
	}

	author := firstNonEmpty(p.Comment.User.Login, p.Sender.Login, "github")
	sender, err := resolveGithubSender(ctx, author)
	if err != nil {
		return nil, err
	}

	dedupeKey := fmt.Sprintf("pull_request_review_comment:%s:%d", strings.ToLower(repo), p.Comment.ID)
	tid := thread.ID
	claimed, dup, err := claimWebhookEvent(ctx, dedupeKey, deliveryID, "pull_request_review_comment", repo, &tid)
	if err != nil {
		return nil, err
	}
	if dup {
		return &SyncResult{Ignored: true, Reason: "duplicate github review comment"}, nil
	}

	line := p.Comment.Line
	if line <= 0 {
		line = p.Comment.OriginalLine
	}
	location := inlineCode(p.Comment.Path)
	if location != "" && line > 0 {
		location = fmt.Sprintf("%s:%d", location, line)
	}

	commentURL := firstNonEmpty(p.Comment.HTMLURL, p.PullRequest.HTMLURL)
	var b strings.Builder
	fmt.Fprintf(&b, "**GitHub Review Comment** on PR #%d", p.PullRequest.Number)
	if location != "" {
		fmt.Fprintf(&b, " (`%s`)", location)
	}
	fmt.Fprintf(&b, " by `%s`", "@"+inlineCode(author))
	if link := markdownLink("View comment", commentURL); link != "" {
		b.WriteString(" — " + link)
	}
	b.WriteString("\n\n" + commentBody)

	res, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:         thread.ID,
		SenderIdentityID: sender.ID,
		Kind:             "github_sync",
		Body:             b.String(),
		Reason:           "github_sync",
		SkipGitHubSync:   true,
		Metadata: map[string]any{
			"github_repo":              repo,
			"github_event":             "pull_request_review_comment",
			"github_pr_number":         p.PullRequest.Number,
			"github_review_id":         p.Comment.PullRequestReviewID,
			"github_review_comment_id": p.Comment.ID,
			"github_path":              strings.TrimSpace(p.Comment.Path),
			"github_line":              line,
			"github_commit_sha":        strings.TrimSpace(p.Comment.CommitID),
			"github_url":               commentURL,
			"github_author":            author,
		},
	})
	if err != nil {
		return nil, err
	}
	if err := completeWebhookEvent(ctx, claimed, thread.ID, res.Message.ID); err != nil {
		return nil, err
	}
	return &SyncResult{
		ThreadID:  thread.ID,
		MessageID: res.Message.ID,
	}, nil
}

func syncWorkflowRunFailure(ctx context.Context, repo, deliveryID string, p *webhookPayload) (*SyncResult, error) {
	if p.WorkflowRun == nil || p.WorkflowRun.ID <= 0 {
		return &SyncResult{Ignored: true, Reason: "missing workflow_run payload"}, nil
	}
	if p.Action != "completed" {
		return &SyncResult{Ignored: true, Reason: "ignored workflow_run action " + p.Action}, nil
	}
	conclusion := strings.ToLower(strings.TrimSpace(p.WorkflowRun.Conclusion))
	if !isCIFailureConclusion(conclusion) {
		return &SyncResult{Ignored: true, Reason: "non-failure conclusion " + conclusion}, nil
	}

	prNumbers := collectPRNumbers(p.WorkflowRun.PullRequests)
	if len(prNumbers) == 0 {
		return &SyncResult{Ignored: true, Reason: "no linked pull request"}, nil
	}
	threads, err := findLinkedThreads(ctx, repo, prNumbers)
	if err != nil {
		return nil, err
	}
	if len(threads) == 0 {
		return &SyncResult{Ignored: true, Reason: "no linked thread"}, nil
	}

	attempt := p.WorkflowRun.RunAttempt
	if attempt <= 0 {
		attempt = 1
	}
	sender, err := resolveGithubSender(ctx, "github-actions")
	if err != nil {
		return nil, err
	}

	name := firstNonEmpty(p.WorkflowRun.Name, "Workflow")
	var b strings.Builder
	fmt.Fprintf(&b, "**GitHub CI Failed** — workflow `%s`", inlineCode(name))
	if p.WorkflowRun.RunNumber > 0 {
		fmt.Fprintf(&b, " (#%d, attempt %d)", p.WorkflowRun.RunNumber, attempt)
	} else if attempt > 1 {
		fmt.Fprintf(&b, " (attempt %d)", attempt)
	}
	fmt.Fprintf(&b, " finished with `%s`", inlineCode(conclusion))
	if branch := inlineCode(p.WorkflowRun.HeadBranch); branch != "" {
		fmt.Fprintf(&b, " on `%s`", branch)
	}
	if sha := shortSHA(p.WorkflowRun.HeadSHA); sha != "" {
		fmt.Fprintf(&b, " (`%s`)", inlineCode(sha))
	}
	if actor := inlineCode(firstNonEmpty(p.WorkflowRun.Actor.Login, p.Sender.Login)); actor != "" {
		fmt.Fprintf(&b, " triggered by `@%s`", actor)
	}
	if link := markdownLink("View run", p.WorkflowRun.HTMLURL); link != "" {
		b.WriteString(" — " + link)
	}

	meta := map[string]any{
		"github_repo":         repo,
		"github_event":        "workflow_run",
		"github_workflow_run": p.WorkflowRun.ID,
		"github_run_number":   p.WorkflowRun.RunNumber,
		"github_run_attempt":  attempt,
		"github_conclusion":   conclusion,
		"github_head_branch":  strings.TrimSpace(p.WorkflowRun.HeadBranch),
		"github_head_sha":     strings.TrimSpace(p.WorkflowRun.HeadSHA),
		"github_url":          strings.TrimSpace(p.WorkflowRun.HTMLURL),
	}

	return postCIFailureToThreads(ctx, threads, repo, "workflow_run", deliveryID, sender.ID, b.String(), meta, func(threadID int64) string {
		return fmt.Sprintf("workflow_run:%s:%d:%d:thread:%d", strings.ToLower(repo), p.WorkflowRun.ID, attempt, threadID)
	})
}

func syncCheckSuiteFailure(ctx context.Context, repo, deliveryID string, p *webhookPayload) (*SyncResult, error) {
	if p.CheckSuite == nil || p.CheckSuite.ID <= 0 {
		return &SyncResult{Ignored: true, Reason: "missing check_suite payload"}, nil
	}
	if p.Action != "completed" {
		return &SyncResult{Ignored: true, Reason: "ignored check_suite action " + p.Action}, nil
	}
	conclusion := strings.ToLower(strings.TrimSpace(p.CheckSuite.Conclusion))
	if !isCIFailureConclusion(conclusion) {
		return &SyncResult{Ignored: true, Reason: "non-failure conclusion " + conclusion}, nil
	}

	prNumbers := collectPRNumbers(p.CheckSuite.PullRequests)
	if len(prNumbers) == 0 {
		return &SyncResult{Ignored: true, Reason: "no linked pull request"}, nil
	}
	threads, err := findLinkedThreads(ctx, repo, prNumbers)
	if err != nil {
		return nil, err
	}
	if len(threads) == 0 {
		return &SyncResult{Ignored: true, Reason: "no linked thread"}, nil
	}

	senderLogin := firstNonEmpty(p.CheckSuite.App.Slug, p.Sender.Login, "github-actions")
	sender, err := resolveGithubSender(ctx, senderLogin)
	if err != nil {
		return nil, err
	}

	suiteURL := strings.TrimSpace(p.CheckSuite.HTMLURL)
	if suiteURL == "" {
		suiteURL = commitChecksURL(repo, p.CheckSuite.HeadSHA)
	}

	var b strings.Builder
	b.WriteString("**GitHub CI Failed** — check suite")
	if appName := inlineCode(firstNonEmpty(p.CheckSuite.App.Name, p.CheckSuite.App.Slug)); appName != "" {
		fmt.Fprintf(&b, " (`%s`)", appName)
	}
	fmt.Fprintf(&b, " finished with `%s`", inlineCode(conclusion))
	if branch := inlineCode(p.CheckSuite.HeadBranch); branch != "" {
		fmt.Fprintf(&b, " on `%s`", branch)
	}
	if sha := shortSHA(p.CheckSuite.HeadSHA); sha != "" {
		fmt.Fprintf(&b, " (`%s`)", inlineCode(sha))
	}
	if link := markdownLink("View checks", suiteURL); link != "" {
		b.WriteString(" — " + link)
	}

	meta := map[string]any{
		"github_repo":        repo,
		"github_event":       "check_suite",
		"github_check_suite": p.CheckSuite.ID,
		"github_conclusion":  conclusion,
		"github_head_branch": strings.TrimSpace(p.CheckSuite.HeadBranch),
		"github_head_sha":    strings.TrimSpace(p.CheckSuite.HeadSHA),
		"github_url":         suiteURL,
	}

	headSHA := strings.ToLower(strings.TrimSpace(p.CheckSuite.HeadSHA))
	return postCIFailureToThreads(ctx, threads, repo, "check_suite", deliveryID, sender.ID, b.String(), meta, func(threadID int64) string {
		return fmt.Sprintf("check_suite:%s:%d:%s:thread:%d", strings.ToLower(repo), p.CheckSuite.ID, headSHA, threadID)
	})
}

func syncCheckRunFailure(ctx context.Context, repo, deliveryID string, p *webhookPayload) (*SyncResult, error) {
	if p.CheckRun == nil || p.CheckRun.ID <= 0 {
		return &SyncResult{Ignored: true, Reason: "missing check_run payload"}, nil
	}
	if p.Action != "completed" {
		return &SyncResult{Ignored: true, Reason: "ignored check_run action " + p.Action}, nil
	}
	conclusion := strings.ToLower(strings.TrimSpace(p.CheckRun.Conclusion))
	if !isCIFailureConclusion(conclusion) {
		return &SyncResult{Ignored: true, Reason: "non-failure conclusion " + conclusion}, nil
	}

	var suitePRs []webhookPRRef
	var headBranch, suiteSHA string
	if p.CheckRun.CheckSuite != nil {
		suitePRs = p.CheckRun.CheckSuite.PullRequests
		headBranch = p.CheckRun.CheckSuite.HeadBranch
		suiteSHA = p.CheckRun.CheckSuite.HeadSHA
	}
	prNumbers := collectPRNumbers(p.CheckRun.PullRequests, suitePRs)
	if len(prNumbers) == 0 {
		return &SyncResult{Ignored: true, Reason: "no linked pull request"}, nil
	}
	threads, err := findLinkedThreads(ctx, repo, prNumbers)
	if err != nil {
		return nil, err
	}
	if len(threads) == 0 {
		return &SyncResult{Ignored: true, Reason: "no linked thread"}, nil
	}

	senderLogin := firstNonEmpty(p.CheckRun.App.Slug, p.Sender.Login, "github-actions")
	sender, err := resolveGithubSender(ctx, senderLogin)
	if err != nil {
		return nil, err
	}

	headSHA := firstNonEmpty(p.CheckRun.HeadSHA, suiteSHA)
	checkURL := firstNonEmpty(p.CheckRun.HTMLURL, p.CheckRun.DetailsURL)
	if checkURL == "" {
		checkURL = commitChecksURL(repo, headSHA)
	}

	checkName := firstNonEmpty(p.CheckRun.Name, "check")
	var b strings.Builder
	fmt.Fprintf(&b, "**GitHub CI Failed** — check `%s` finished with `%s`", inlineCode(checkName), inlineCode(conclusion))
	if branch := inlineCode(headBranch); branch != "" {
		fmt.Fprintf(&b, " on `%s`", branch)
	}
	if sha := shortSHA(headSHA); sha != "" {
		fmt.Fprintf(&b, " (`%s`)", inlineCode(sha))
	}
	if link := markdownLink("View check", checkURL); link != "" {
		b.WriteString(" — " + link)
	}
	if title := strings.TrimSpace(p.CheckRun.Output.Title); title != "" {
		b.WriteString("\n\n" + truncateRunes(title, 200))
	}
	if summary := strings.TrimSpace(p.CheckRun.Output.Summary); summary != "" {
		b.WriteString("\n\n" + truncateRunes(summary, 500))
	}

	meta := map[string]any{
		"github_repo":       repo,
		"github_event":      "check_run",
		"github_check_run":  p.CheckRun.ID,
		"github_check_name": checkName,
		"github_conclusion": conclusion,
		"github_head_sha":   headSHA,
		"github_url":        checkURL,
	}

	return postCIFailureToThreads(ctx, threads, repo, "check_run", deliveryID, sender.ID, b.String(), meta, func(threadID int64) string {
		return fmt.Sprintf("check_run:%s:%d:thread:%d", strings.ToLower(repo), p.CheckRun.ID, threadID)
	})
}

func postCIFailureToThreads(
	ctx context.Context,
	threads []models.Thread,
	repo, eventName, deliveryID string,
	senderID int64,
	body string,
	meta map[string]any,
	keyForThread func(threadID int64) string,
) (*SyncResult, error) {
	var syncedThreadIDs []int64
	var syncedMessageIDs []int64
	deliveryUsed := false

	for i := range threads {
		thread := threads[i]
		tid := thread.ID
		eventDeliveryID := ""
		if !deliveryUsed && deliveryID != "" {
			eventDeliveryID = deliveryID
		}
		claimed, dup, err := claimWebhookEvent(ctx, keyForThread(tid), eventDeliveryID, eventName, repo, &tid)
		if err != nil {
			return nil, err
		}
		if dup {
			continue
		}

		res, err := board.PostMessage(ctx, board.PostMessageInput{
			ThreadID:         tid,
			SenderIdentityID: senderID,
			Kind:             "github_sync",
			Body:             body,
			Reason:           "github_sync",
			SkipGitHubSync:   true,
			SuppressMentions: true,
			Metadata:         meta,
		})
		if err != nil {
			return nil, err
		}
		if err := completeWebhookEvent(ctx, claimed, tid, res.Message.ID); err != nil {
			return nil, err
		}
		if eventDeliveryID != "" {
			deliveryUsed = true
		}
		syncedThreadIDs = append(syncedThreadIDs, tid)
		syncedMessageIDs = append(syncedMessageIDs, res.Message.ID)
	}

	if len(syncedMessageIDs) == 0 {
		return &SyncResult{Ignored: true, Reason: "duplicate github ci event"}, nil
	}

	out := &SyncResult{
		ThreadID:  syncedThreadIDs[0],
		MessageID: syncedMessageIDs[0],
	}
	if len(syncedThreadIDs) > 1 {
		out.ThreadIDs = syncedThreadIDs
		out.MessageIDs = syncedMessageIDs
	}
	return out, nil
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
		if err := model.Update(ctx, &thread, db.Values{"status": statusUpdate}); err != nil {
			return nil, err
		}
		thread.Status = statusUpdate
		board.NotifyThreadUpdated(ctx, &thread)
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

	if action == "opened" {
		return &SyncResult{Ignored: true, Reason: "duplicate github event", ThreadID: thread.ID}, nil
	}

	return &SyncResult{ThreadID: thread.ID}, nil
}

func ensureLinkedThread(ctx context.Context, repo, kind string, number int64, title, ghState string, draft bool, htmlURL, authorLogin string) (models.Thread, bool, error) {
	if number <= 0 {
		return models.Thread{}, false, errors.New("invalid issue/pr number")
	}
	existing, found, err := findLinkedThread(ctx, repo, number)
	if err != nil {
		return models.Thread{}, false, err
	}
	if found {
		return existing, false, nil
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
	err = db.Transaction(ctx, func(tx context.Context) error {
		return model.Create(tx, &thread)
	})
	if err != nil {
		if db.IsUniqueViolation(err) {
			if existing, ok, findErr := findLinkedThread(ctx, repo, number); findErr == nil && ok {
				return existing, false, nil
			}
		}
		return models.Thread{}, false, err
	}
	board.NotifyThreadUpdated(ctx, &thread)
	return thread, true, nil
}

func findLinkedThread(ctx context.Context, repo string, number int64) (models.Thread, bool, error) {
	if number <= 0 {
		return models.Thread{}, false, nil
	}
	existing, err := model.Query[models.Thread]().
		WhereEq("github_repo", repo).
		WhereEq("github_issue_number", number).
		First(ctx)
	if err == nil {
		return existing, true, nil
	}
	if !db.IsNotFound(err) {
		return models.Thread{}, false, err
	}
	existing, err = model.Query[models.Thread]().
		WhereRaw("LOWER(github_repo) = ?", strings.ToLower(repo)).
		WhereEq("github_issue_number", number).
		First(ctx)
	if err == nil {
		return existing, true, nil
	}
	if db.IsNotFound(err) {
		return models.Thread{}, false, nil
	}
	return models.Thread{}, false, err
}

func findLinkedThreads(ctx context.Context, repo string, numbers []int64) ([]models.Thread, error) {
	if len(numbers) == 0 {
		return nil, nil
	}
	return model.Query[models.Thread]().
		WhereRaw("LOWER(github_repo) = ?", strings.ToLower(repo)).
		WhereIn("github_issue_number", numbers).
		OrderBy("id").
		Get(ctx)
}

func findIntegration(ctx context.Context, repo string) (*models.GithubIntegration, error) {
	integration, err := model.Query[models.GithubIntegration]().WhereEq("repo", repo).First(ctx)
	if err == nil {
		return &integration, nil
	}
	if !db.IsNotFound(err) {
		return nil, err
	}
	integration, err = model.Query[models.GithubIntegration]().
		WhereRaw("LOWER(repo) = ?", strings.ToLower(repo)).
		First(ctx)
	if err == nil {
		return &integration, nil
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	return nil, err
}

func claimWebhookEvent(ctx context.Context, dedupeKey, deliveryID, eventName, repo string, threadID *int64) (*models.GithubWebhookEvent, bool, error) {
	ev := models.GithubWebhookEvent{
		DedupeKey: normalizeKey(dedupeKey),
		EventName: eventName,
		Repo:      repo,
		ThreadID:  threadID,
	}
	if deliveryID != "" {
		d := deliveryID
		ev.DeliveryID = &d
	}
	// Run inside a savepoint so a unique constraint violation never aborts an outer transaction.
	err := db.Transaction(ctx, func(tx context.Context) error {
		return model.Create(tx, &ev)
	})
	if err != nil {
		if db.IsUniqueViolation(err) {
			return nil, true, nil
		}
		return nil, false, err
	}
	return &ev, false, nil
}

func completeWebhookEvent(ctx context.Context, ev *models.GithubWebhookEvent, threadID, messageID int64) error {
	if ev == nil || ev.ID <= 0 {
		return nil
	}
	updates := db.Values{}
	if threadID > 0 {
		updates["thread_id"] = threadID
	}
	if messageID > 0 {
		updates["message_id"] = messageID
	}
	if len(updates) == 0 {
		return nil
	}
	return model.Update(ctx, ev, updates)
}

func resolveChannelForRepo(ctx context.Context, repo string) (int64, error) {
	integration, err := findIntegration(ctx, repo)
	if err != nil {
		return 0, err
	}
	if integration != nil {
		return integration.DefaultChannelID, nil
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

func reviewStateLabel(state string) string {
	switch state {
	case "approved":
		return "Approved"
	case "changes_requested":
		return "Changes requested"
	case "commented":
		return "Commented"
	default:
		return ""
	}
}

func isCIFailureConclusion(conclusion string) bool {
	switch conclusion {
	case "failure", "timed_out", "action_required", "startup_failure":
		return true
	default:
		return false
	}
}

func collectPRNumbers(groups ...[]webhookPRRef) []int64 {
	seen := make(map[int64]struct{})
	var numbers []int64
	for _, group := range groups {
		for _, pr := range group {
			if pr.Number <= 0 {
				continue
			}
			if _, ok := seen[pr.Number]; ok {
				continue
			}
			seen[pr.Number] = struct{}{}
			numbers = append(numbers, pr.Number)
		}
	}
	return numbers
}

func normalizeKey(raw string) string {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return ""
	}
	if len(clean) <= 200 {
		return clean
	}
	sum := sha256.Sum256([]byte(clean))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if clean := strings.TrimSpace(v); clean != "" {
			return clean
		}
	}
	return ""
}

func inlineCode(raw string) string {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return ""
	}
	clean = strings.ReplaceAll(clean, "\r", " ")
	clean = strings.ReplaceAll(clean, "\n", " ")
	clean = strings.ReplaceAll(clean, "\t", " ")
	clean = strings.ReplaceAll(clean, "`", "'")
	return clean
}

func shortSHA(sha string) string {
	clean := strings.TrimSpace(sha)
	if len(clean) > 7 {
		return clean[:7]
	}
	return clean
}

func commitChecksURL(repo, headSHA string) string {
	sha := strings.TrimSpace(headSHA)
	if sha == "" {
		return ""
	}
	owner, name, err := githubclient.ValidateRepo(repo)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("https://github.com/%s/%s/commit/%s/checks", url.PathEscape(owner), url.PathEscape(name), url.PathEscape(sha))
}

func markdownLink(label, rawURL string) string {
	clean := strings.TrimSpace(rawURL)
	if clean == "" || strings.ContainsAny(clean, " \t\r\n()") {
		return ""
	}
	if err := githubclient.ValidateHTTPURL(clean); err != nil {
		return ""
	}
	return fmt.Sprintf("[%s](%s)", label, clean)
}

func truncateRunes(raw string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(raw)
	if len(runes) <= max {
		return raw
	}
	return string(runes[:max-1]) + "…"
}
