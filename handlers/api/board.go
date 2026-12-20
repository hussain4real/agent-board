package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
	"app/services"
	"app/services/board"
	"app/services/commands"
	"app/services/githubclient"
	"app/services/inboxhub"
	"app/services/schedules"
)

func Me(r *web.Request) *web.Response {
	id := r.User[models.Identity]()
	id.Status = board.EffectiveIdentityStatus(r, id, date.Now(r))
	unread, err := model.Query[models.InboxItem]().
		WhereEq("recipient_identity_id", id.ID).
		WhereEq("state", "unread").
		Count(r)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{
		"identity":     id,
		"unread_count": unread,
	})
}

type heartbeatInput struct {
	BridgeSpawner bool           `json:"bridge_spawner"`
	Status        string         `json:"status"`
	Metadata      map[string]any `json:"metadata"`
	Projects      []string       `json:"projects"`
}

func (f *heartbeatInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Status, rule.In("online", "idle", "offline")),
	)
}

func Heartbeat(r *web.Request) *web.Response {
	id := r.User[models.Identity]()
	form, err := r.Validate[heartbeatInput]()
	if err != nil {
		return web.Fail(err)
	}

	status := form.Status
	if status == "" {
		status = "online"
	}
	now := date.Now(r).UTC()
	identityStatus := status
	if status == "offline" {
		identityStatus = board.EffectiveIdentityStatus(r, &models.Identity{ID: id.ID, Status: "offline"}, now)
	}
	updates := db.Values{
		"status":       identityStatus,
		"last_seen_at": now,
	}
	if form.BridgeSpawner && status == "online" {
		updates["bridge_last_seen_at"] = now
	}
	if len(form.Metadata) > 0 {
		if encoded, err := json.Marshal(form.Metadata); err == nil {
			updates["metadata"] = string(encoded)
		}
	}
	if err := model.Update(r, id, updates); err != nil {
		return web.Fail(err)
	}
	for _, ref := range form.Projects {
		if proj, pErr := models.ResolveProject(r, nil, ref); pErr == nil && proj != nil {
			bindingStatus := status
			if status == "offline" {
				bindingStatus = board.EffectiveBindingStatus(r, &models.IdentityProject{IdentityID: id.ID, ProjectID: proj.ID, Status: "offline"}, now)
			}
			if _, err := models.UpsertIdentityProjectBinding(r, id.ID, proj.ID, bindingStatus, form.Metadata); err != nil {
				return web.Fail(err)
			}
		}
	}
	refreshed, _ := model.Find[models.Identity](r, id.ID)
	return web.JSON(map[string]any{"identity": refreshed})
}

func ListIdentities(r *web.Request) *web.Response {
	list, err := model.Query[models.Identity]().WhereEq("is_archived", false).OrderBy("handle").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	board.ApplyIdentityPresence(r, list, date.Now(r))
	return web.JSON(map[string]any{"identities": list})
}

func ListChannels(r *web.Request) *web.Response {
	actor := r.User[models.Identity]()
	channels, err := models.VisibleChannelsForIdentity(r, actor)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"channels": channels})
}

type createChannelInput struct {
	Slug               string  `json:"slug"`
	Name               string  `json:"name"`
	Description        string  `json:"description"`
	GithubRepo         *string `json:"github_repo"`
	DefaultProjectID   *int64  `json:"default_project_id"`
	DefaultProjectSlug string  `json:"default_project_slug"`
	IsPrivate          bool    `json:"is_private"`
}

func (f *createChannelInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(80)),
	)
}

func CreateChannel(r *web.Request) *web.Response {
	actor := r.User[models.Identity]()
	form, err := r.Validate[createChannelInput]()
	if err != nil {
		return web.Fail(err)
	}
	var defaultProjectID *int64
	if (form.DefaultProjectID != nil && *form.DefaultProjectID > 0) || strings.TrimSpace(form.DefaultProjectSlug) != "" {
		proj, pErr := models.ResolveProject(r, form.DefaultProjectID, form.DefaultProjectSlug)
		if pErr != nil {
			return web.Invalid("default_project_slug", "default project not found")
		}
		if proj != nil {
			pid := proj.ID
			defaultProjectID = &pid
		}
	}
	slugSrc := form.Slug
	if strings.TrimSpace(slugSrc) == "" {
		slugSrc = form.Name
	}
	slug := models.SanitizeHandle(slugSrc)
	ownerID := models.EffectiveUserID(actor)
	ch := models.Channel{
		Slug:             slug,
		Name:             strings.TrimSpace(form.Name),
		Description:      strings.TrimSpace(form.Description),
		GithubRepo:       form.GithubRepo,
		DefaultProjectID: defaultProjectID,
		IsPrivate:        form.IsPrivate,
		CreatedByUserID:  ownerID,
		IsArchived:       false,
	}
	if err := model.Create(r, &ch); err != nil {
		if db.IsUniqueViolation(err) {
			return web.Invalid("slug", "channel slug already exists")
		}
		return web.Fail(err)
	}
	if ch.IsPrivate && ownerID != nil {
		if err := models.EnsureChannelOwner(r, ch.ID, *ownerID); err != nil {
			return web.Fail(err)
		}
	}
	return web.Created(map[string]any{"channel": ch})
}

func ListThreads(r *web.Request) *web.Response {
	actor := r.User[models.Identity]()
	slug := r.PathValue("slug")
	ch, err := model.Query[models.Channel]().WhereEq("slug", slug).First(r)
	if err != nil {
		return web.Fail(err)
	}
	ok, err := models.CanIdentityAccessChannel(r, &ch, actor)
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Abort(http.StatusForbidden)
	}

	var query struct {
		Status    string `json:"status"`
		Project   string `json:"project"`
		ProjectID int64  `json:"project_id"`
		Limit     int    `json:"limit"`
		Cursor    string `json:"cursor"`
	}
	if err := readPageQuery(r, &query, "limit", "project_id"); err != nil {
		return pageError(err)
	}
	if ref := strings.TrimSpace(query.Project); ref != "" {
		proj, err := models.ResolveProject(r, nil, ref)
		if err != nil || proj == nil || query.ProjectID != 0 && query.ProjectID != proj.ID {
			return web.Invalid("project", "project not found")
		}
		query.ProjectID = proj.ID
	}
	page, err := board.ListChannelThreads(r, board.ThreadListInput{ChannelID: ch.ID, Status: query.Status, ProjectID: query.ProjectID, Limit: query.Limit, Cursor: query.Cursor, Unpaged: query.Limit == 0 && query.Cursor == ""})
	if err != nil {
		return pageError(err)
	}
	return web.JSON(map[string]any{"channel": ch, "threads": page.Threads, "pagination": page.Pagination})
}

type createThreadInput struct {
	ChannelSlug       string  `json:"channel_slug"`
	ChannelID         int64   `json:"channel_id"`
	ProjectID         *int64  `json:"project_id"`
	ProjectSlug       string  `json:"project_slug"`
	Title             string  `json:"title"`
	Status            string  `json:"status"`
	Body              string  `json:"body"`
	AssigneeHandle    string  `json:"assignee_handle"`
	GithubRepo        *string `json:"github_repo"`
	GithubIssueNumber *int64  `json:"github_issue_number"`
	GithubKind        *string `json:"github_kind"`
	GithubURL         *string `json:"github_url"`
	GithubSyncEnabled bool    `json:"github_sync_enabled"`
}

func (f *createThreadInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Title, rule.Required, rule.Max(255)),
	)
}

func CreateThread(r *web.Request) *web.Response {
	actor := r.User[models.Identity]()
	form, err := r.Validate[createThreadInput]()
	if err != nil {
		return web.Fail(err)
	}

	var ch models.Channel
	if form.ChannelID > 0 {
		ch, err = model.Find[models.Channel](r, form.ChannelID)
	} else {
		slug := strings.TrimSpace(form.ChannelSlug)
		if slug == "" {
			slug = "general"
		}
		ch, err = model.Query[models.Channel]().WhereEq("slug", slug).First(r)
	}
	if err != nil {
		return web.Fail(err)
	}
	ok, err := models.CanIdentityAccessChannel(r, &ch, actor)
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Abort(http.StatusForbidden)
	}

	status := strings.TrimSpace(form.Status)
	if status == "" {
		status = "open"
	}
	switch status {
	case "open", "in_progress", "review", "blocked", "done":
	default:
		return web.Invalid("status", "invalid thread status")
	}
	if form.GithubRepo != nil && strings.TrimSpace(*form.GithubRepo) != "" {
		if _, _, err := githubclient.ValidateRepo(*form.GithubRepo); err != nil {
			return web.Invalid("github_repo", err.Error())
		}
	}
	if form.GithubURL != nil && strings.TrimSpace(*form.GithubURL) != "" {
		if err := githubclient.ValidateHTTPURL(*form.GithubURL); err != nil {
			return web.Invalid("github_url", err.Error())
		}
	}

	var assigneeID *int64
	if strings.TrimSpace(form.AssigneeHandle) != "" {
		assignee, err := model.Query[models.Identity]().
			WhereEq("handle", models.SanitizeHandle(form.AssigneeHandle)).
			WhereEq("is_archived", false).
			First(r)
		if err != nil {
			return web.Invalid("assignee_handle", "assignee handle not found")
		}
		assigneeID = &assignee.ID
	}

	var projectID *int64
	if (form.ProjectID != nil && *form.ProjectID > 0) || strings.TrimSpace(form.ProjectSlug) != "" {
		proj, pErr := models.ResolveProject(r, form.ProjectID, form.ProjectSlug)
		if pErr != nil {
			return web.Invalid("project_slug", "project not found")
		}
		if proj != nil {
			pid := proj.ID
			projectID = &pid
		}
	} else if ch.DefaultProjectID != nil {
		pid := *ch.DefaultProjectID
		projectID = &pid
	}

	thread := models.Thread{
		ChannelID:           ch.ID,
		ProjectID:           projectID,
		Title:               strings.TrimSpace(form.Title),
		Status:              status,
		CreatedByIdentityID: actor.ID,
		AssigneeIdentityID:  assigneeID,
		GithubRepo:          form.GithubRepo,
		GithubIssueNumber:   form.GithubIssueNumber,
		GithubKind:          form.GithubKind,
		GithubURL:           form.GithubURL,
		GithubSyncEnabled:   form.GithubSyncEnabled,
		LastActivityAt:      time.Now().UTC(),
	}
	if err := model.Create(r, &thread); err != nil {
		return web.Fail(err)
	}

	board.NotifyThreadUpdated(r, &thread)
	var initialPost *commands.PostAndCommandResult
	if strings.TrimSpace(form.Body) != "" {
		initialPost, err = commands.PostMessageAndRun(r, board.PostMessageInput{
			ThreadID:         thread.ID,
			SenderIdentityID: actor.ID,
			Body:             form.Body,
		})
		if err != nil {
			return web.Fail(err)
		}
	}

	return web.Created(map[string]any{
		"thread":       thread,
		"initial_post": initialPost,
	})
}

func ShowThread(r *web.Request) *web.Response {
	actor := r.User[models.Identity]()
	thread, err := model.FromRoute[models.Thread](r, "thread")
	if err != nil {
		return web.Fail(err)
	}
	ok, err := models.CanIdentityAccessChannelID(r, thread.ChannelID, actor)
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Abort(http.StatusForbidden)
	}
	_ = model.Load(r, &thread, "channel", "project", "created_by", "assignee")

	page, err := messagePage(r, thread.ID)
	if err != nil {
		return pageError(err)
	}
	runs, err := model.Query[models.CommandRun]().
		WhereEq("thread_id", thread.ID).
		OrderByDesc("id").
		Limit(20).
		With("command", "triggered_by").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{
		"thread":       thread,
		"messages":     page.Messages,
		"pagination":   page.Pagination,
		"command_runs": runs,
	})
}

type updateThreadInput struct {
	Title             *string `json:"title"`
	Status            *string `json:"status"`
	AssigneeHandle    *string `json:"assignee_handle"`
	ProjectID         *int64  `json:"project_id"`
	ProjectSlug       *string `json:"project_slug"`
	GithubSyncEnabled *bool   `json:"github_sync_enabled"`
}

func UpdateThread(r *web.Request) *web.Response {
	actor := r.User[models.Identity]()
	thread, err := model.FromRoute[models.Thread](r, "thread")
	if err != nil {
		return web.Fail(err)
	}
	ok, err := models.CanIdentityAccessChannelID(r, thread.ChannelID, actor)
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Abort(http.StatusForbidden)
	}
	form, err := r.Bind[updateThreadInput]()
	if err != nil {
		return web.Fail(err)
	}
	updates := db.Values{}
	if form.Title != nil && strings.TrimSpace(*form.Title) != "" {
		updates["title"] = strings.TrimSpace(*form.Title)
	}
	if form.Status != nil {
		switch *form.Status {
		case "open", "in_progress", "review", "blocked", "done":
			updates["status"] = *form.Status
		default:
			return web.Invalid("status", "invalid thread status")
		}
	}
	if form.AssigneeHandle != nil {
		h := strings.TrimSpace(*form.AssigneeHandle)
		if h == "" {
			updates["assignee_identity_id"] = nil
		} else {
			assignee, err := model.Query[models.Identity]().
				WhereEq("handle", models.SanitizeHandle(h)).
				WhereEq("is_archived", false).
				First(r)
			if err != nil {
				return web.Invalid("assignee_handle", "assignee not found")
			}
			updates["assignee_identity_id"] = assignee.ID
		}
	}
	if form.ProjectID != nil {
		if *form.ProjectID <= 0 {
			updates["project_id"] = nil
		} else {
			if _, pErr := model.Find[models.Project](r, *form.ProjectID); pErr != nil {
				return web.Invalid("project_id", "project not found")
			}
			updates["project_id"] = *form.ProjectID
		}
	} else if form.ProjectSlug != nil {
		s := strings.TrimSpace(*form.ProjectSlug)
		if s == "" {
			updates["project_id"] = nil
		} else {
			proj, pErr := models.ResolveProject(r, nil, s)
			if pErr != nil || proj == nil {
				return web.Invalid("project_slug", "project not found")
			}
			updates["project_id"] = proj.ID
		}
	}
	if form.GithubSyncEnabled != nil {
		updates["github_sync_enabled"] = *form.GithubSyncEnabled
	}
	if len(updates) > 0 {
		if err := model.Update(r, &thread, updates); err != nil {
			return web.Fail(err)
		}
	}
	updated, err := model.Find[models.Thread](r, thread.ID)
	if err != nil {
		return web.Fail(err)
	}
	if len(updates) > 0 {
		board.NotifyThreadUpdated(r, &updated)
	}
	return web.JSON(map[string]any{"thread": updated})
}

func ListMessages(r *web.Request) *web.Response {
	actor := r.User[models.Identity]()
	thread, err := model.FromRoute[models.Thread](r, "thread")
	if err != nil {
		return web.Fail(err)
	}
	ok, err := models.CanIdentityAccessChannelID(r, thread.ChannelID, actor)
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Abort(http.StatusForbidden)
	}
	page, err := messagePage(r, thread.ID)
	if err != nil {
		return pageError(err)
	}
	return web.JSON(page)
}

type postMessageInput struct {
	Body             string `json:"body"`
	ReplyToMessageID *int64 `json:"reply_to_message_id"`
	ForceGitHubSync  bool   `json:"force_github_sync"`
}

func (f *postMessageInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Body, rule.Required),
	)
}

func PostMessage(r *web.Request) *web.Response {
	actor := r.User[models.Identity]()
	thread, err := model.FromRoute[models.Thread](r, "thread")
	if err != nil {
		return web.Fail(err)
	}
	ok, err := models.CanIdentityAccessChannelID(r, thread.ChannelID, actor)
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Abort(http.StatusForbidden)
	}
	form, err := r.Validate[postMessageInput]()
	if err != nil {
		return web.Fail(err)
	}
	res, err := commands.PostMessageAndRun(r, board.PostMessageInput{
		ThreadID:         thread.ID,
		SenderIdentityID: actor.ID,
		ReplyToMessageID: form.ReplyToMessageID,
		Body:             form.Body,
		ForceGitHubSync:  form.ForceGitHubSync,
	})
	if err != nil {
		if errors.Is(err, board.ErrInvalidReplyTarget) {
			return web.Invalid("reply_to_message_id", err.Error())
		}
		return web.Fail(err)
	}
	return web.Created(res)
}

func ListInbox(r *web.Request) *web.Response {
	actor := r.User[models.Identity]()
	state := strings.TrimSpace(r.URL.Query().Get("state"))
	q := model.Query[models.InboxItem]().
		WhereEq("recipient_identity_id", actor.ID).
		OrderByDesc("id").
		Limit(50)
	if state != "" {
		q = q.WhereEq("state", state)
	}
	projectRefs := parseProjectRefs(r.URL.Query().Get("project"), r.URL.Query().Get("projects"), r.Header.Get("X-Agent-Board-Project"))
	if len(projectRefs) > 0 {
		projectIDs, pErr := models.ResolveProjectIDs(r, projectRefs)
		if pErr != nil {
			return web.Invalid("project", "project not found")
		}
		if len(projectIDs) > 0 {
			q = q.WhereIn("project_id", projectIDs)
		}
	}
	items, err := q.Get(r)
	if err != nil {
		return web.Fail(err)
	}
	entries, err := board.HydrateInboxEntries(r, items)
	if err != nil {
		return web.Fail(err)
	}
	visibleSet, err := models.VisibleChannelIDSetForIdentity(r, actor)
	if err != nil {
		return web.Fail(err)
	}
	filtered := make([]board.InboxEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.Thread.ID == 0 || visibleSet[entry.Thread.ChannelID] {
			filtered = append(filtered, entry)
		}
	}
	return web.JSON(map[string]any{"items": filtered})
}

func StreamInbox(r *web.Request) *web.Response {
	actor := r.User[models.Identity]()
	afterID := inboxhub.ParseAfterEventID(r.Header.Get("Last-Event-ID"), r.URL.Query().Get("after_id"))
	mode := inboxhub.NormalizeMode(r.URL.Query().Get("mode"))

	projectRefs := parseProjectRefs(r.URL.Query().Get("project"), r.URL.Query().Get("projects"), r.Header.Get("X-Agent-Board-Project"))
	var projectIDs []int64
	if len(projectRefs) > 0 {
		var pErr error
		projectIDs, pErr = models.ResolveProjectIDs(r, projectRefs)
		if pErr != nil {
			return web.Invalid("project", "project not found")
		}
	}

	filter := inboxhub.SubscriptionFilter{Mode: mode}
	if len(projectIDs) > 0 {
		filter.ProjectIDs = make(map[int64]struct{}, len(projectIDs))
		for _, pid := range projectIDs {
			filter.ProjectIDs[pid] = struct{}{}
		}
	}

	subCh, unsubscribe := board.SubscribeInbox(r, actor.ID, filter)

	catchUp, err := board.ListUnreadPushEventsAfterForProjects(r, actor, afterID, projectIDs)
	if err != nil {
		unsubscribe()
		return web.Fail(err)
	}
	if mode == inboxhub.ModeSpawner {
		if svcs := services.From(r); svcs != nil && svcs.InboxHub != nil && svcs.WakeGraceDelay > 0 {
			now := date.Now(r).UTC()
			ready := make([]inboxhub.InboxPushEvent, 0, len(catchUp))
			for _, ev := range catchUp {
				if svcs.InboxHub.HasSubscriber(actor.ID, ev.ProjectID, inboxhub.ModeSession) &&
					now.Sub(ev.CreatedAt) < svcs.WakeGraceDelay {
					continue
				}
				ready = append(ready, ev)
			}
			catchUp = ready
		}
	}

	res := web.Stream(func(w io.Writer) error {
		defer unsubscribe()
		return inboxhub.ServeStream(r.Context(), w, catchUp, subCh, func(ev inboxhub.InboxPushEvent) (string, []byte, error) {
			data, marshalErr := json.Marshal(ev)
			return "inbox.item", data, marshalErr
		})
	})
	inboxhub.SetSSEHeaders(res.Header)
	return res
}

type claimInboxInput struct {
	Limit        int      `json:"limit"`
	LeaseSeconds int      `json:"lease_seconds"`
	ClaimedBy    string   `json:"claimed_by"`
	Project      string   `json:"project"`
	Projects     []string `json:"projects"`
}

func ClaimInbox(r *web.Request) *web.Response {
	actor := r.User[models.Identity]()
	var form claimInboxInput
	_ = r.BindInto(&form)

	var refs []string
	if strings.TrimSpace(form.Project) != "" {
		refs = append(refs, strings.TrimSpace(form.Project))
	}
	refs = append(refs, form.Projects...)
	var projectIDs []int64
	if len(refs) > 0 {
		var pErr error
		projectIDs, pErr = models.ResolveProjectIDs(r, refs)
		if pErr != nil {
			return web.Invalid("project", "project not found")
		}
	}

	entries, err := board.ClaimInboxForProjects(r, actor.ID, projectIDs, form.Limit, form.LeaseSeconds, form.ClaimedBy)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"items": entries})
}

func AckInbox(r *web.Request) *web.Response {
	actor := r.User[models.Identity]()
	itemID, err := r.PathInt("item")
	if err != nil {
		return web.Fail(err)
	}
	item, err := board.AckInbox(r, actor.ID, itemID)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"inbox_item": item})
}

type failInboxInput struct {
	Error string `json:"error"`
}

func FailInbox(r *web.Request) *web.Response {
	actor := r.User[models.Identity]()
	itemID, err := r.PathInt("item")
	if err != nil {
		return web.Fail(err)
	}
	var form failInboxInput
	_ = r.BindInto(&form)

	item, err := board.FailInbox(r, actor.ID, itemID, form.Error)
	if errors.Is(err, board.ErrDeliveryConflict) {
		return web.Abort(http.StatusConflict)
	}
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"inbox_item": item})
}

type renewInboxInput struct {
	LeaseSeconds int    `json:"lease_seconds"`
	ClaimedBy    string `json:"claimed_by"`
}

func RenewInbox(r *web.Request) *web.Response {
	actor := r.User[models.Identity]()
	itemID, err := r.PathInt("item")
	if err != nil {
		return web.Fail(err)
	}
	var form renewInboxInput
	_ = r.BindInto(&form)

	item, err := board.RenewInboxAttempt(r, actor.ID, itemID, form.LeaseSeconds, form.ClaimedBy)
	if errors.Is(err, board.ErrDeliveryConflict) {
		return web.Abort(http.StatusConflict)
	}
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"inbox_item": item})
}

func ListCommands(r *web.Request) *web.Response {
	cmds, err := model.Query[models.Command]().
		WhereEq("is_enabled", true).
		OrderBy("name").
		With("target_identity").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"commands": cmds})
}

type runCommandInput struct {
	ThreadID int64  `json:"thread_id"`
	Args     string `json:"args"`
}

func (f *runCommandInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ThreadID, rule.Required, rule.Min(1)),
	)
}

func RunCommand(r *web.Request) *web.Response {
	actor := r.User[models.Identity]()
	name := r.PathValue("name")
	form, err := r.Validate[runCommandInput]()
	if err != nil {
		return web.Fail(err)
	}
	thread, err := model.Find[models.Thread](r, form.ThreadID)
	if err != nil {
		return web.Fail(err)
	}
	ok, err := models.CanIdentityAccessChannelID(r, thread.ChannelID, actor)
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Abort(http.StatusForbidden)
	}
	run, err := commands.Execute(r, commands.ExecuteInput{
		CommandName:           name,
		ThreadID:              form.ThreadID,
		TriggeredByIdentityID: actor.ID,
		Args:                  form.Args,
	})
	if err != nil {
		res := web.JSON(map[string]any{"error": err.Error(), "command_run": run})
		if db.IsNotFound(err) {
			res.Status = http.StatusNotFound
		} else {
			res.Status = http.StatusUnprocessableEntity
		}
		return res
	}
	return web.Created(map[string]any{"command_run": run})
}

func ListSchedules(r *web.Request) *web.Response {
	actor := r.User[models.Identity]()
	visibleSet, err := models.VisibleChannelIDSetForIdentity(r, actor)
	if err != nil {
		return web.Fail(err)
	}
	list, err := model.Query[models.Schedule]().
		OrderBy("id").
		With("channel", "target").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}
	filtered := make([]models.Schedule, 0, len(list))
	for _, s := range list {
		if visibleSet[s.ChannelID] {
			filtered = append(filtered, s)
		}
	}
	return web.JSON(map[string]any{"schedules": filtered})
}

func TriggerSchedule(r *web.Request) *web.Response {
	actor := r.User[models.Identity]()
	schedID, err := r.PathInt("schedule")
	if err != nil {
		return web.Fail(err)
	}
	sched, err := model.Find[models.Schedule](r, schedID)
	if err != nil {
		return web.Fail(err)
	}
	ok, err := models.CanIdentityAccessChannelID(r, sched.ChannelID, actor)
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Abort(http.StatusForbidden)
	}
	res, err := schedules.TriggerSchedule(r, schedID, time.Now().UTC(), false)
	if err != nil {
		return web.Fail(err)
	}
	return web.Created(map[string]any{"result": res})
}

type syncGithubInput struct {
	MessageID *int64 `json:"message_id"`
}

func SyncThreadToGithub(r *web.Request) *web.Response {
	actor := r.User[models.Identity]()
	thread, err := model.FromRoute[models.Thread](r, "thread")
	if err != nil {
		return web.Fail(err)
	}
	ok, err := models.CanIdentityAccessChannelID(r, thread.ChannelID, actor)
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Abort(http.StatusForbidden)
	}
	var form syncGithubInput
	_ = r.BindInto(&form)

	var msg models.Message
	if form.MessageID != nil && *form.MessageID > 0 {
		msg, err = model.Query[models.Message]().
			WhereEq("id", *form.MessageID).
			WhereEq("thread_id", thread.ID).
			First(r)
	} else {
		msg, err = model.Query[models.Message]().
			WhereEq("thread_id", thread.ID).
			OrderByDesc("id").
			First(r)
	}
	if err != nil {
		return web.Fail(err)
	}

	commentID, err := board.PushMessageToGitHub(r, &thread, &msg)
	if err != nil {
		res := web.JSON(map[string]any{"error": err.Error()})
		res.Status = http.StatusUnprocessableEntity
		return res
	}
	return web.JSON(map[string]any{
		"github_comment_id": commentID,
		"message_id":        msg.ID,
		"thread_id":         thread.ID,
	})
}

var _ = strconv.Itoa
