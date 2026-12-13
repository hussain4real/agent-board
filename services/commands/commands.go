package commands

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services"
	"app/services/board"
)

type ExecuteInput struct {
	CommandName           string
	ThreadID              int64
	TriggeredByIdentityID int64
	TriggerMessageID      *int64
	Args                  string
}

type PostAndCommandResult struct {
	Post       *board.PostMessageResult `json:"post"`
	CommandRun *models.CommandRun       `json:"command_run,omitempty"`
}

// PostMessageAndRun posts a message and, if the first line starts with a registered enabled /command, executes it.
func PostMessageAndRun(ctx context.Context, input board.PostMessageInput) (*PostAndCommandResult, error) {
	postRes, err := board.PostMessage(ctx, input)
	if err != nil {
		return nil, err
	}

	out := &PostAndCommandResult{Post: postRes}
	cmdName, cmdArgs, ok := board.ParseLeadingCommand(postRes.Message.Body)
	if !ok {
		return out, nil
	}

	cmd, err := model.Query[models.Command]().WhereEq("name", cmdName).First(ctx)
	if err != nil {
		if db.IsNotFound(err) {
			return out, nil
		}
		return out, err
	}
	if !cmd.IsEnabled {
		return out, nil
	}

	msgID := postRes.Message.ID
	run, err := Execute(ctx, ExecuteInput{
		CommandName:           cmdName,
		ThreadID:              postRes.Thread.ID,
		TriggeredByIdentityID: input.SenderIdentityID,
		TriggerMessageID:      &msgID,
		Args:                  cmdArgs,
	})
	if err != nil {
		return out, err
	}
	out.CommandRun = run
	return out, nil
}

// Execute runs a named deterministic /command inside a thread and posts the result back to the thread.
func Execute(ctx context.Context, input ExecuteInput) (*models.CommandRun, error) {
	name := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(input.CommandName), "/"))
	if name == "" {
		return nil, errors.New("command name is required")
	}

	cmd, err := model.Query[models.Command]().WhereEq("name", name).First(ctx)
	if err != nil {
		return nil, err
	}
	if !cmd.IsEnabled {
		return nil, fmt.Errorf("command /%s is disabled", cmd.Name)
	}

	thread, err := model.Find[models.Thread](ctx, input.ThreadID)
	if err != nil {
		return nil, err
	}
	triggeredBy, err := model.Find[models.Identity](ctx, input.TriggeredByIdentityID)
	if err != nil {
		return nil, err
	}
	bot, err := ensureBoardBot(ctx)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	run := models.CommandRun{
		CommandID:             cmd.ID,
		ThreadID:              thread.ID,
		TriggerMessageID:      input.TriggerMessageID,
		TriggeredByIdentityID: triggeredBy.ID,
		Args:                  strings.TrimSpace(input.Args),
		Status:                "running",
		StartedAt:             &now,
	}
	if err := model.Create(ctx, &run); err != nil {
		return nil, err
	}

	var (
		output          string
		explicitTargets []int64
		forceGitHubSync bool
		execErr         error
	)

	switch cmd.HandlerType {
	case "agent_dispatch":
		output, explicitTargets, execErr = runAgentDispatch(ctx, &cmd, &thread, &triggeredBy, run.Args)
	case "builtin":
		output, explicitTargets, forceGitHubSync, execErr = runBuiltin(ctx, &cmd, &thread, &triggeredBy, run.Args)
	case "webhook":
		output, execErr = runWebhook(ctx, &cmd, &thread, &triggeredBy, run.Args)
	case "github_dispatch":
		output, execErr = runGithubDispatch(ctx, &cmd, &thread, &triggeredBy, run.Args)
	default:
		execErr = fmt.Errorf("unsupported handler_type %q", cmd.HandlerType)
	}

	finished := time.Now().UTC()
	if execErr != nil {
		errText := execErr.Error()
		_ = model.Update(ctx, &run, db.Values{
			"status":        "failed",
			"error_message": errText,
			"finished_at":   finished,
		})
		run.Status = "failed"
		run.ErrorMessage = &errText
		run.FinishedAt = &finished

		failPost, _ := board.PostMessage(ctx, board.PostMessageInput{
			ThreadID:         thread.ID,
			SenderIdentityID: bot.ID,
			Kind:             "command_result",
			SuppressMentions: cmd.HandlerType == "github_dispatch",
			Body:             fmt.Sprintf("Command `/%s` failed: %s", cmd.Name, errText),
			Metadata: map[string]any{
				"command":        cmd.Name,
				"command_run_id": run.ID,
				"status":         "failed",
			},
			SkipGitHubSync: true,
		})
		if failPost != nil {
			resID := failPost.Message.ID
			_ = model.Update(ctx, &run, db.Values{"result_message_id": resID})
			run.ResultMessageID = &resID
		}
		return &run, execErr
	}

	postRes, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:             thread.ID,
		SenderIdentityID:     bot.ID,
		Kind:                 "command_result",
		SuppressMentions:     cmd.HandlerType == "github_dispatch",
		Body:                 output,
		Reason:               "command",
		ExplicitRecipientIDs: explicitTargets,
		ForceGitHubSync:      forceGitHubSync,
		Metadata: map[string]any{
			"command":        cmd.Name,
			"command_run_id": run.ID,
			"status":         "succeeded",
		},
	})
	if err != nil {
		errText := err.Error()
		_ = model.Update(ctx, &run, db.Values{
			"status":        "failed",
			"error_message": errText,
			"finished_at":   finished,
		})
		run.Status = "failed"
		run.ErrorMessage = &errText
		run.FinishedAt = &finished
		return &run, err
	}

	resID := postRes.Message.ID
	if err := model.Update(ctx, &run, db.Values{
		"status":            "succeeded",
		"result_message_id": resID,
		"output":            output,
		"finished_at":       finished,
	}); err != nil {
		return &run, err
	}
	run.Status = "succeeded"
	run.ResultMessageID = &resID
	run.Output = output
	run.FinishedAt = &finished
	return &run, nil
}

func renderTemplate(tpl string, thread *models.Thread, triggeredBy *models.Identity, args string) string {
	ghURL := ""
	if thread.GithubURL != nil {
		ghURL = *thread.GithubURL
	}
	r := strings.NewReplacer(
		"{{args}}", args,
		"{{thread_title}}", thread.Title,
		"{{github_url}}", ghURL,
		"{{triggered_by}}", "@"+triggeredBy.Handle,
	)
	out := strings.TrimSpace(r.Replace(tpl))
	if out == "" {
		out = args
	}
	return out
}

func runAgentDispatch(ctx context.Context, cmd *models.Command, thread *models.Thread, triggeredBy *models.Identity, args string) (string, []int64, error) {
	rendered := renderTemplate(cmd.PromptTemplate, thread, triggeredBy, args)
	var targets []int64
	if cmd.TargetIdentityID != nil {
		target, err := model.Find[models.Identity](ctx, *cmd.TargetIdentityID)
		if err != nil {
			return "", nil, err
		}
		targets = append(targets, target.ID)
		if !strings.Contains(strings.ToLower(rendered), "@"+target.Handle) {
			rendered = fmt.Sprintf("@%s %s", target.Handle, rendered)
		}
	}
	body := fmt.Sprintf("[/%s by @%s]\n%s", cmd.Name, triggeredBy.Handle, rendered)
	return body, targets, nil
}

func runBuiltin(ctx context.Context, cmd *models.Command, thread *models.Thread, triggeredBy *models.Identity, args string) (string, []int64, bool, error) {
	var targets []int64
	if cmd.TargetIdentityID != nil {
		targets = append(targets, *cmd.TargetIdentityID)
	}

	switch cmd.Name {
	case "handoff":
		recent, err := model.Query[models.Message]().
			WhereEq("thread_id", thread.ID).
			OrderByDesc("id").
			Limit(6).
			With("sender").
			Get(ctx)
		if err != nil {
			return "", nil, false, err
		}
		var b strings.Builder
		b.WriteString(fmt.Sprintf("### Handoff Summary (`%s`)\n", thread.Title))
		b.WriteString(fmt.Sprintf("- **Status:** `%s`\n", thread.Status))
		b.WriteString(fmt.Sprintf("- **Prepared by:** @%s\n", triggeredBy.Handle))
		if thread.GithubURL != nil {
			b.WriteString(fmt.Sprintf("- **GitHub:** %s\n", *thread.GithubURL))
		}
		if args != "" {
			b.WriteString(fmt.Sprintf("- **Scope / Notes:** %s\n", args))
		}
		if len(recent) > 0 {
			b.WriteString("\n**Recent context:**\n")
			for i := len(recent) - 1; i >= 0; i-- {
				m := recent[i]
				senderHandle := "unknown"
				if m.Sender != nil {
					senderHandle = m.Sender.Handle
				}
				snippet := strings.ReplaceAll(strings.TrimSpace(m.Body), "\n", " ")
				if len(snippet) > 160 {
					snippet = snippet[:157] + "..."
				}
				b.WriteString(fmt.Sprintf("- @%s: %s\n", senderHandle, snippet))
			}
		}
		return strings.TrimSpace(b.String()), targets, true, nil

	case "grill":
		topic := args
		if topic == "" {
			topic = thread.Title
		}
		prefix := ""
		if cmd.TargetIdentityID != nil {
			if target, err := model.Find[models.Identity](ctx, *cmd.TargetIdentityID); err == nil {
				prefix = "@" + target.Handle + " "
			}
		}
		body := fmt.Sprintf("%s**Collaborative Grilling (`/grill`)** requested by @%s\n- Topic: %s\n- Checklist: verify assumptions, failure modes, ownership boundaries, and test plan.", prefix, triggeredBy.Handle, topic)
		return body, targets, false, nil

	default:
		rendered := renderTemplate(cmd.PromptTemplate, thread, triggeredBy, args)
		prefix := ""
		if cmd.TargetIdentityID != nil {
			if target, err := model.Find[models.Identity](ctx, *cmd.TargetIdentityID); err == nil && !strings.Contains(strings.ToLower(rendered), "@"+target.Handle) {
				prefix = "@" + target.Handle + " "
			}
		}
		body := fmt.Sprintf("[/%s by @%s]\n%s%s", cmd.Name, triggeredBy.Handle, prefix, rendered)
		return body, targets, false, nil
	}
}

func isDisallowedWebhookIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	return ip.IsLoopback() ||
		ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() ||
		ip.IsMulticast()
}

// ValidateWebhookURL rejects non-HTTP(S) URLs and, unless allowPrivate is true, loopback/private/link-local targets.
func ValidateWebhookURL(rawURL string, allowPrivate bool) error {
	clean := strings.TrimSpace(rawURL)
	if clean == "" {
		return errors.New("webhook URL is required")
	}
	parsed, err := url.Parse(clean)
	if err != nil {
		return fmt.Errorf("invalid webhook URL: %w", err)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return errors.New("webhook URL must use http or https")
	}
	host := strings.TrimSpace(parsed.Hostname())
	if host == "" {
		return errors.New("webhook URL must include a host")
	}
	if allowPrivate {
		return nil
	}

	lowerHost := strings.ToLower(host)
	if lowerHost == "localhost" || strings.HasSuffix(lowerHost, ".localhost") {
		return errors.New("localhost webhook URLs are not allowed")
	}
	if ip := net.ParseIP(host); ip != nil {
		if isDisallowedWebhookIP(ip) {
			return errors.New("private or loopback webhook IP addresses are not allowed")
		}
		return nil
	}
	addrs, err := net.DefaultResolver.LookupIPAddr(context.Background(), host)
	if err == nil {
		for _, addr := range addrs {
			if isDisallowedWebhookIP(addr.IP) {
				return errors.New("webhook host resolves to a private or loopback IP address")
			}
		}
	}
	return nil
}

// hardenedWebhookClient is shared so its transport reuses connections instead of leaving a new
// pool of idle sockets behind on every webhook call.
var hardenedWebhookClient = sync.OnceValue(newHardenedWebhookClient)

func newHardenedWebhookClient() *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			for _, ipAddr := range ips {
				if isDisallowedWebhookIP(ipAddr.IP) {
					return nil, fmt.Errorf("blocked webhook connection to private IP %s", ipAddr.IP.String())
				}
			}
			if len(ips) == 0 {
				return nil, errors.New("webhook host resolved to no addresses")
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
		},
	}
	return &http.Client{
		Timeout:   15 * time.Second,
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// WebhookClient returns the HTTP client for user-configured webhook URLs: the SSRF-hardened
// client, or the plain services client when private targets are allowed (tests only).
func WebhookClient(ctx context.Context) *http.Client {
	if svcs := services.From(ctx); svcs != nil && svcs.AllowPrivateWebhooks && svcs.Webhook != nil {
		return svcs.Webhook
	}
	return hardenedWebhookClient()
}

// AllowPrivateWebhooks reports whether webhook URLs may target private or loopback hosts.
func AllowPrivateWebhooks(ctx context.Context) bool {
	svcs := services.From(ctx)
	return svcs != nil && svcs.AllowPrivateWebhooks
}

func runWebhook(ctx context.Context, cmd *models.Command, thread *models.Thread, triggeredBy *models.Identity, args string) (string, error) {
	if cmd.WebhookURL == nil || strings.TrimSpace(*cmd.WebhookURL) == "" {
		return "", errors.New("webhook_url is not configured")
	}
	if err := ValidateWebhookURL(*cmd.WebhookURL, AllowPrivateWebhooks(ctx)); err != nil {
		return "", err
	}

	payloadMap := map[string]any{
		"command":             cmd.Name,
		"args":                args,
		"thread_id":           thread.ID,
		"thread_title":        thread.Title,
		"triggered_by":        triggeredBy.Handle,
		"github_repo":         thread.GithubRepo,
		"github_issue_number": thread.GithubIssueNumber,
	}
	payloadBytes, err := json.Marshal(payloadMap)
	if err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSpace(*cmd.WebhookURL), bytes.NewReader(payloadBytes))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if cmd.WebhookSecret != nil && strings.TrimSpace(*cmd.WebhookSecret) != "" {
		mac := hmac.New(sha256.New, []byte(*cmd.WebhookSecret))
		mac.Write(payloadBytes)
		req.Header.Set("X-Agent-Board-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}

	resp, err := WebhookClient(ctx).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("webhook returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}

	var parsed struct {
		Output  string `json:"output"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err == nil {
		if strings.TrimSpace(parsed.Output) != "" {
			return fmt.Sprintf("[/%s webhook]\n%s", cmd.Name, strings.TrimSpace(parsed.Output)), nil
		}
		if strings.TrimSpace(parsed.Message) != "" {
			return fmt.Sprintf("[/%s webhook]\n%s", cmd.Name, strings.TrimSpace(parsed.Message)), nil
		}
	}
	text := strings.TrimSpace(string(respBytes))
	if text == "" {
		text = "Webhook completed with empty response."
	}
	return fmt.Sprintf("[/%s webhook]\n%s", cmd.Name, text), nil
}

func runGithubDispatch(ctx context.Context, cmd *models.Command, thread *models.Thread, triggeredBy *models.Identity, args string) (string, error) {
	repo, ref, err := resolveGithubDispatchTarget(ctx, cmd, thread)
	if err != nil {
		return "", err
	}
	workflow := trimmedString(cmd.GithubWorkflow)
	if workflow == "" {
		return "", errors.New("github_workflow is required for github_dispatch command")
	}
	ghClient, err := board.ResolveGitHubClient(ctx, repo)
	if err != nil {
		return "", err
	}

	inputs := map[string]any{
		"thread_id":    fmt.Sprintf("%d", thread.ID),
		"triggered_by": triggeredBy.Handle,
		"args":         args,
	}
	if err := ghClient.DispatchWorkflow(ctx, repo, workflow, ref, inputs); err != nil {
		return "", err
	}
	return fmt.Sprintf("[/%s] Dispatched GitHub Actions workflow `%s` on `%s` (branch `%s`, requested by @%s).", cmd.Name, workflow, repo, ref, triggeredBy.Handle), nil
}

func resolveGithubDispatchTarget(ctx context.Context, cmd *models.Command, thread *models.Thread) (string, string, error) {
	channel, err := model.Find[models.Channel](ctx, thread.ChannelID)
	if err != nil {
		return "", "", err
	}
	threadProject, err := dispatchProject(ctx, thread.ProjectID)
	if err != nil {
		return "", "", err
	}
	channelProject := threadProject
	if channel.DefaultProjectID == nil || threadProject == nil || threadProject.ID != *channel.DefaultProjectID {
		channelProject, err = dispatchProject(ctx, channel.DefaultProjectID)
		if err != nil {
			return "", "", err
		}
	}

	repo := trimmedString(thread.GithubRepo)
	if repo == "" && threadProject != nil {
		repo = trimmedString(threadProject.GithubRepo)
	}
	if repo == "" && channelProject != nil {
		repo = trimmedString(channelProject.GithubRepo)
	}
	if repo == "" {
		repo = trimmedString(channel.GithubRepo)
	}
	override := trimmedString(cmd.GithubRepo)
	changedRepo := override != "" && !strings.EqualFold(override, repo)
	if override != "" {
		repo = override
	}
	if repo == "" {
		return "", "", errors.New("github_repo is required for github_dispatch command")
	}

	ref, err := resolveProjectDefaultBranch(ctx, repo, changedRepo, threadProject, channelProject)
	return repo, ref, err
}

func dispatchProject(ctx context.Context, id *int64) (*models.Project, error) {
	if id == nil || *id <= 0 {
		return nil, nil
	}
	p, err := model.Find[models.Project](ctx, *id)
	if err != nil {
		return nil, err
	}
	if p.IsArchived {
		return nil, nil
	}
	return &p, nil
}

func resolveProjectDefaultBranch(ctx context.Context, repo string, changedRepo bool, candidates ...*models.Project) (string, error) {
	for _, p := range candidates {
		if p == nil || p.IsArchived {
			continue
		}
		if projRepo := trimmedString(p.GithubRepo); projRepo != "" && strings.EqualFold(projRepo, repo) {
			if branch := trimmedString(p.DefaultBranch); branch != "" {
				return branch, nil
			}
		}
	}

	proj, err := findActiveProjectByRepo(ctx, repo)
	if err != nil {
		return "", err
	}
	if proj != nil {
		if branch := trimmedString(proj.DefaultBranch); branch != "" {
			return branch, nil
		}
		return "main", nil
	}
	if changedRepo {
		return "main", nil
	}

	for _, p := range candidates {
		if p == nil || p.IsArchived {
			continue
		}
		if trimmedString(p.GithubRepo) == "" {
			if branch := trimmedString(p.DefaultBranch); branch != "" {
				return branch, nil
			}
		}
	}

	return "main", nil
}

func findActiveProjectByRepo(ctx context.Context, repo string) (*models.Project, error) {
	proj, err := models.FindProjectByRepo(ctx, repo)
	if err != nil || proj != nil {
		return proj, err
	}
	p, err := model.Query[models.Project]().
		WhereRaw("LOWER(github_repo) = ?", strings.ToLower(strings.TrimSpace(repo))).
		WhereEq("is_archived", false).
		OrderBy("id").
		First(ctx)
	if err != nil {
		if db.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return &p, nil
}

func trimmedString(v *string) string {
	if v == nil {
		return ""
	}
	return strings.TrimSpace(*v)
}

func ensureBoardBot(ctx context.Context) (models.Identity, error) {
	bot, _, err := model.FirstOrCreate[models.Identity](ctx, db.Values{"handle": "board-bot"}, db.Values{
		"display_name": "Board Bot",
		"kind":         "workflow",
		"vendor":       "custom",
		"status":       "online",
		"metadata":     "{}",
	})
	return bot, err
}
