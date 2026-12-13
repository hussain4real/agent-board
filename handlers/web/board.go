package webhandlers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/database/seeders"
	"app/models"
	"app/services"
	"app/services/board"
	"app/services/commands"
	"app/services/githubclient"
	"app/services/schedules"
	"app/services/wake"
)

func applyPresenceToIdentity(ctx context.Context, ident *models.Identity, now time.Time) {
	if ident == nil {
		return
	}
	ident.Status = board.EffectiveIdentityStatus(ctx, ident, now)
}

func currentActor(r *web.Request) (models.Identity, error) {
	user := models.CurrentUser(r)
	if user == nil {
		return models.Identity{}, web.Abortf(http.StatusUnauthorized, "unauthenticated").Cause()
	}
	return models.EnsureHumanIdentity(r, user)
}

func Home(r *web.Request) *web.Response {
	if models.CurrentUser(r) != nil {
		return renderBoard(r, "", 0)
	}
	policy := authPolicy(r)
	return inertia.Render("Welcome", inertia.Props{
		"registrationEnabled": policy.RegistrationEnabled,
		"inviteCodeRequired":  policy.InviteCodeRequired,
		"githubOAuthEnabled":  policy.GithubOAuthEnabled,
	})
}

func Index(r *web.Request) *web.Response {
	return renderBoard(r, r.PathValue("slug"), 0)
}

func currentUserID(r *web.Request) *int64 {
	if u := models.CurrentUser(r); u != nil && u.ID > 0 {
		v := u.ID
		return &v
	}
	return nil
}

func ensureChannelAccess(r *web.Request, channelID int64) error {
	ok, err := models.CanUserAccessChannelID(r, channelID, currentUserID(r))
	if err != nil {
		return err
	}
	if !ok {
		return web.Abort(http.StatusForbidden).Cause()
	}
	return nil
}

func ShowThread(r *web.Request) *web.Response {
	thread, err := model.FromRoute[models.Thread](r, "thread")
	if err != nil {
		return web.Fail(err)
	}
	if err := ensureChannelAccess(r, thread.ChannelID); err != nil {
		return web.Fail(err)
	}
	ch, err := model.Find[models.Channel](r, thread.ChannelID)
	if err != nil {
		return web.Fail(err)
	}
	return renderBoard(r, ch.Slug, thread.ID)
}

func renderBoard(r *web.Request, slug string, explicitThreadID int64) *web.Response {
	count, err := model.Query[models.Channel]().Count(r)
	if err != nil {
		return web.Fail(err)
	}
	if count == 0 {
		if err := seeders.BoardDefaults(r); err != nil {
			return web.Fail(err)
		}
	}

	var ch models.Channel
	if strings.TrimSpace(slug) != "" {
		ch, err = model.Query[models.Channel]().WhereEq("slug", slug).First(r)
	} else {
		ch, err = model.Query[models.Channel]().WhereEq("slug", "general").First(r)
		if db.IsNotFound(err) {
			ch, err = model.Query[models.Channel]().WhereEq("is_archived", false).OrderBy("id").First(r)
		}
	}
	if err != nil {
		return web.Fail(err)
	}

	uid := currentUserID(r)
	allowed, err := models.CanUserAccessChannel(r, &ch, uid)
	if err != nil {
		return web.Fail(err)
	}
	if !allowed {
		return web.Abort(http.StatusForbidden)
	}

	statusFilter := strings.TrimSpace(r.URL.Query().Get("status"))
	_ = model.Load(r, &ch, "default_project")
	threadPage, err := board.ListChannelThreads(r, board.ThreadListInput{
		ChannelID: ch.ID,
		Status:    statusFilter,
		Limit:     50,
	})
	if err != nil {
		return web.Fail(err)
	}
	threads := threadPage.Threads
	if threads == nil {
		threads = make([]models.Thread, 0)
	}
	now := date.Now(r).UTC()
	for i := range threads {
		applyPresenceToIdentity(r, threads[i].CreatedBy, now)
		applyPresenceToIdentity(r, threads[i].Assignee, now)
	}

	var actorIdentityID int64
	if user := models.CurrentUser(r); user != nil {
		if humanID, idErr := models.EnsureHumanIdentity(r, user); idErr == nil {
			actorIdentityID = humanID.ID
		}
	}

	selectedID := explicitThreadID
	if selectedID == 0 {
		if raw := strings.TrimSpace(r.URL.Query().Get("thread")); raw != "" {
			if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil {
				selectedID = parsed
			}
		}
	}
	threadSelected := selectedID > 0
	// A partial reload must keep the preview paired with its existing message window.
	if selectedID == 0 && r.Header.Get("X-Inertia-Partial-Component") == "Board/Index" {
		if preview, err := strconv.ParseInt(r.Header.Get("X-Board-Preview"), 10, 64); err == nil && preview > 0 {
			selectedID = preview
		}
	}
	if selectedID == 0 && len(threads) > 0 {
		selectedID = threads[0].ID
	}

	var aroundID int64
	if rawAround := strings.TrimSpace(r.URL.Query().Get("around")); rawAround != "" {
		if parsed, parseErr := strconv.ParseInt(rawAround, 10, 64); parseErr == nil && parsed > 0 {
			aroundID = parsed
		}
	}

	var activeThread *models.Thread
	messages := make([]BoardMessage, 0)
	threadWaitingOn := make([]ThreadWaitingRecipient, 0)
	commandRuns := make([]models.CommandRun, 0)
	var messagePagination *board.MessagePagination
	var aroundMessageID int64
	if selectedID > 0 {
		t, err := model.Query[models.Thread]().
			WhereEq("id", selectedID).
			WhereEq("channel_id", ch.ID).
			With("channel", "project", "created_by", "assignee").
			First(r)
		if err == nil {
			applyPresenceToIdentity(r, t.CreatedBy, now)
			applyPresenceToIdentity(r, t.Assignee, now)
			activeThread = &t
			msgPage, err := board.ListThreadMessages(r, board.MessagePageInput{
				ThreadID: t.ID,
				Limit:    50,
				AroundID: aroundID,
			})
			if err != nil && aroundID > 0 && errors.Is(err, board.ErrMessageNotFound) {
				aroundID = 0
				msgPage, err = board.ListThreadMessages(r, board.MessagePageInput{
					ThreadID: t.ID,
					Limit:    50,
				})
			}
			if err != nil {
				return web.Fail(err)
			}
			rawMessages := msgPage.Messages
			for i := range rawMessages {
				applyPresenceToIdentity(r, rawMessages[i].Sender, now)
			}
			needsReplyHydration := false
			for i := range rawMessages {
				if rawMessages[i].ReplyToMessageID != nil && *rawMessages[i].ReplyToMessageID > 0 && rawMessages[i].ReplyTo == nil {
					needsReplyHydration = true
					break
				}
			}
			if needsReplyHydration {
				if err := models.HydrateMessageReplies(r, rawMessages); err != nil {
					return web.Fail(err)
				}
			}
			pag := msgPage.Pagination
			messagePagination = &pag
			aroundMessageID = pag.AroundID
			commandRuns, err = model.Query[models.CommandRun]().
				WhereEq("thread_id", t.ID).
				OrderByDesc("id").
				Limit(10).
				With("command", "triggered_by").
				Get(r)
			if err != nil {
				return web.Fail(err)
			}
			// Mark the signed-in user's own unread mentions in this thread as read
			// only when they explicitly opened it (not when merely previewing a channel).
			if threadSelected && actorIdentityID > 0 {
				_, _ = board.AckThreadInboxForIdentity(r, actorIdentityID, t.ID)
			}
			messages, threadWaitingOn, err = BuildBoardMessages(r, t.ID, rawMessages, models.CurrentUser(r), actorIdentityID)
			if err != nil {
				return web.Fail(err)
			}
		}
	}

	cmds, err := model.Query[models.Command]().
		WhereEq("is_enabled", true).
		OrderBy("name").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	canManageChannel, err := models.CanUserManageChannel(r, &ch, uid)
	if err != nil {
		return web.Fail(err)
	}
	channelMembers := make([]models.ChannelMember, 0)
	channelIdentities := make([]models.ChannelIdentity, 0)
	if ch.IsPrivate || canManageChannel {
		channelMembers, err = model.Query[models.ChannelMember]().
			WhereEq("channel_id", ch.ID).
			OrderBy("id").
			With("user").
			Get(r)
		if err != nil {
			return web.Fail(err)
		}
		channelIdentities, err = model.Query[models.ChannelIdentity]().
			WhereEq("channel_id", ch.ID).
			OrderBy("id").
			With("identity").
			Get(r)
		if err != nil {
			return web.Fail(err)
		}
		for i := range channelIdentities {
			applyPresenceToIdentity(r, channelIdentities[i].Identity, now)
		}
	}
	workspaceUsers := make([]models.User, 0)
	if canManageChannel {
		workspaceUsers, err = model.Query[models.User]().
			OrderBy("name").
			Get(r)
		if err != nil {
			return web.Fail(err)
		}
	}

	deliveryStatuses := make(map[string]string)
	if allProjects, pErr := model.Query[models.Project]().WhereEq("is_archived", false).Get(r); pErr == nil {
		if allIdents, iErr := model.Query[models.Identity]().WhereEq("is_archived", false).Get(r); iErr == nil {
			agentIdents := make([]models.Identity, 0, len(allIdents))
			for _, ident := range allIdents {
				if ident.Kind != "human" {
					agentIdents = append(agentIdents, ident)
				}
			}
			projectIDs := make([]int64, 0, len(allProjects))
			for _, p := range allProjects {
				projectIDs = append(projectIDs, p.ID)
			}
			if resolved, rErr := board.ResolveDeliveryStatuses(r, agentIdents, projectIDs); rErr == nil {
				deliveryStatuses = resolved
			}
		}
	}

	return inertia.Render("Board/Index", inertia.Props{
		"channel":           ch,
		"threads":           threads,
		"threadPagination":  threadPage.Pagination,
		"activeThread":      activeThread,
		"threadSelected":    threadSelected,
		"messages":          messages,
		"messagePagination": messagePagination,
		"aroundMessageId":   aroundMessageID,
		"threadWaitingOn":   threadWaitingOn,
		"commandRuns":       commandRuns,
		"commands":          cmds,
		"statusFilter":      statusFilter,
		"canManageChannel":  canManageChannel,
		"channelMembers":    channelMembers,
		"channelIdentities": channelIdentities,
		"workspaceUsers":    workspaceUsers,
		"deliveryStatuses":  deliveryStatuses,
	})
}

type createChannelForm struct {
	Name             string `json:"name"`
	Description      string `json:"description"`
	GithubRepo       string `json:"github_repo"`
	DefaultProjectID *int64 `json:"default_project_id"`
	IsPrivate        bool   `json:"is_private"`
}

func (f *createChannelForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(80)),
	)
}

func CreateChannel(r *web.Request) *web.Response {
	form, err := r.Validate[createChannelForm]()
	if err != nil {
		return web.Fail(err)
	}
	slug := models.SanitizeHandle(form.Name)
	var repo *string
	if strings.TrimSpace(form.GithubRepo) != "" {
		v := strings.TrimSpace(form.GithubRepo)
		repo = &v
	}
	var defaultProjectID *int64
	if form.DefaultProjectID != nil && *form.DefaultProjectID > 0 {
		if _, pErr := model.Find[models.Project](r, *form.DefaultProjectID); pErr != nil {
			return web.Invalid("default_project_id", "Project not found")
		}
		pid := *form.DefaultProjectID
		defaultProjectID = &pid
	}
	uid := currentUserID(r)
	ch := models.Channel{
		Slug:             slug,
		Name:             strings.TrimSpace(form.Name),
		Description:      strings.TrimSpace(form.Description),
		GithubRepo:       repo,
		DefaultProjectID: defaultProjectID,
		IsPrivate:        form.IsPrivate,
		CreatedByUserID:  uid,
		IsArchived:       false,
	}
	if err := model.Create(r, &ch); err != nil {
		if db.IsUniqueViolation(err) {
			return web.Invalid("name", "Channel already exists")
		}
		return web.Fail(err)
	}
	if ch.IsPrivate && uid != nil {
		if err := models.EnsureChannelOwner(r, ch.ID, *uid); err != nil {
			return web.Fail(err)
		}
	}
	inertia.Flash(r, "success", fmt.Sprintf("Created #%s", ch.Slug))
	return web.Redirect("/channels/" + ch.Slug)
}

type updateChannelForm struct {
	IsPrivate        *bool  `json:"is_private"`
	DefaultProjectID *int64 `json:"default_project_id"`
}

func UpdateChannel(r *web.Request) *web.Response {
	ch, err := model.FromRoute[models.Channel](r, "channel")
	if err != nil {
		return web.Fail(err)
	}
	uid := currentUserID(r)
	ok, err := models.CanUserManageChannel(r, &ch, uid)
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Abort(http.StatusForbidden)
	}
	var form updateChannelForm
	if err := r.BindInto(&form); err != nil {
		return web.Fail(err)
	}
	if form.DefaultProjectID != nil {
		if *form.DefaultProjectID <= 0 {
			if err := model.Update(r, &ch, db.Values{"default_project_id": nil}); err != nil {
				return web.Fail(err)
			}
			inertia.Flash(r, "success", fmt.Sprintf("Cleared default project for #%s", ch.Slug))
		} else {
			proj, pErr := model.Find[models.Project](r, *form.DefaultProjectID)
			if pErr != nil {
				return web.Invalid("default_project_id", "Project not found")
			}
			if err := model.Update(r, &ch, db.Values{"default_project_id": proj.ID}); err != nil {
				return web.Fail(err)
			}
			inertia.Flash(r, "success", fmt.Sprintf("Set default project for #%s to %s", ch.Slug, proj.Slug))
		}
	}
	if form.IsPrivate != nil {
		updates := db.Values{"is_private": *form.IsPrivate}
		if *form.IsPrivate && ch.CreatedByUserID == nil && uid != nil {
			updates["created_by_user_id"] = *uid
		}
		if err := model.Update(r, &ch, updates); err != nil {
			return web.Fail(err)
		}
		if *form.IsPrivate && uid != nil {
			if err := models.EnsureChannelOwner(r, ch.ID, *uid); err != nil {
				return web.Fail(err)
			}
			if ch.CreatedByUserID != nil && *ch.CreatedByUserID != *uid {
				_ = models.EnsureChannelOwner(r, ch.ID, *ch.CreatedByUserID)
			}
		}
		if *form.IsPrivate {
			inertia.Flash(r, "success", fmt.Sprintf("Made #%s private", ch.Slug))
		} else {
			inertia.Flash(r, "success", fmt.Sprintf("Made #%s public", ch.Slug))
		}
	}
	return web.Redirect("/channels/" + ch.Slug)
}

type addChannelMemberForm struct {
	UserID     int64 `json:"user_id"`
	IdentityID int64 `json:"identity_id"`
}

func (f *addChannelMemberForm) Rules() validation.Rules {
	return validation.For(f)
}

func AddChannelMember(r *web.Request) *web.Response {
	ch, err := model.FromRoute[models.Channel](r, "channel")
	if err != nil {
		return web.Fail(err)
	}
	uid := currentUserID(r)
	ok, err := models.CanUserManageChannel(r, &ch, uid)
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Abort(http.StatusForbidden)
	}
	var form addChannelMemberForm
	if err := r.BindInto(&form); err != nil {
		return web.Fail(err)
	}
	if form.UserID <= 0 && form.IdentityID <= 0 {
		return web.Invalid("user_id", "Select a teammate or agent")
	}
	if ch.CreatedByUserID != nil {
		_ = models.EnsureChannelOwner(r, ch.ID, *ch.CreatedByUserID)
	} else if uid != nil {
		_ = models.EnsureChannelOwner(r, ch.ID, *uid)
	}

	if form.IdentityID > 0 {
		ident, findErr := model.Find[models.Identity](r, form.IdentityID)
		if findErr != nil || ident.IsArchived {
			return web.Invalid("identity_id", "Agent not found")
		}
		grant := models.ChannelIdentity{
			ChannelID:     ch.ID,
			IdentityID:    ident.ID,
			AddedByUserID: uid,
		}
		if err := model.Create(r, &grant); err != nil && !db.IsUniqueViolation(err) {
			return web.Fail(err)
		}
		inertia.Flash(r, "success", fmt.Sprintf("Added @%s to #%s", ident.Handle, ch.Slug))
		return web.Back()
	}

	targetUser, err := model.Find[models.User](r, form.UserID)
	if err != nil {
		return web.Invalid("user_id", "User not found")
	}
	member := models.ChannelMember{
		ChannelID: ch.ID,
		UserID:    targetUser.ID,
		Role:      "member",
	}
	if err := model.Create(r, &member); err != nil && !db.IsUniqueViolation(err) {
		return web.Fail(err)
	}
	inertia.Flash(r, "success", fmt.Sprintf("Added %s to #%s", targetUser.Name, ch.Slug))
	return web.Back()
}

func RemoveChannelIdentity(r *web.Request) *web.Response {
	ch, err := model.FromRoute[models.Channel](r, "channel")
	if err != nil {
		return web.Fail(err)
	}
	uid := currentUserID(r)
	ok, err := models.CanUserManageChannel(r, &ch, uid)
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Abort(http.StatusForbidden)
	}
	targetIdentityID, err := r.PathInt("identity")
	if err != nil {
		return web.Fail(err)
	}
	if _, err := db.Table("channel_identities").
		WhereEq("channel_id", ch.ID).
		WhereEq("identity_id", targetIdentityID).
		Delete(r); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "success", fmt.Sprintf("Removed agent from #%s", ch.Slug))
	return web.Back()
}

func RemoveChannelMember(r *web.Request) *web.Response {
	ch, err := model.FromRoute[models.Channel](r, "channel")
	if err != nil {
		return web.Fail(err)
	}
	uid := currentUserID(r)
	ok, err := models.CanUserManageChannel(r, &ch, uid)
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Abort(http.StatusForbidden)
	}
	targetUserID, err := r.PathInt("user")
	if err != nil {
		return web.Fail(err)
	}
	if ch.CreatedByUserID != nil && *ch.CreatedByUserID == targetUserID {
		return web.Invalid("user", "Cannot remove channel owner")
	}
	if _, err := db.Table("channel_members").
		WhereEq("channel_id", ch.ID).
		WhereEq("user_id", targetUserID).
		Delete(r); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "success", fmt.Sprintf("Removed member from #%s", ch.Slug))
	return web.Back()
}

type createThreadForm struct {
	ChannelID         int64  `json:"channel_id"`
	ProjectID         *int64 `json:"project_id"`
	Title             string `json:"title"`
	Body              string `json:"body"`
	AssigneeID        *int64 `json:"assignee_id"`
	GithubRepo        string `json:"github_repo"`
	GithubIssueNumber *int64 `json:"github_issue_number"`
	GithubKind        string `json:"github_kind"`
	GithubSyncEnabled bool   `json:"github_sync_enabled"`
}

func (f *createThreadForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ChannelID, rule.Required, rule.Min(1)),
		rule.Field(&f.Title, rule.Required, rule.Max(255)),
	)
}

func CreateThread(r *web.Request) *web.Response {
	actor, err := currentActor(r)
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[createThreadForm]()
	if err != nil {
		return web.Fail(err)
	}
	ch, err := model.Find[models.Channel](r, form.ChannelID)
	if err != nil {
		return web.Fail(err)
	}
	if err := ensureChannelAccess(r, ch.ID); err != nil {
		return web.Fail(err)
	}

	var ghRepo, ghKind, ghURL *string
	if strings.TrimSpace(form.GithubRepo) != "" {
		v := strings.TrimSpace(form.GithubRepo)
		ghRepo = &v
		k := strings.TrimSpace(form.GithubKind)
		if k == "" {
			k = "issue"
		}
		ghKind = &k
		if form.GithubIssueNumber != nil && *form.GithubIssueNumber > 0 {
			segment := "issues"
			if k == "pr" {
				segment = "pull"
			}
			u := fmt.Sprintf("https://github.com/%s/%s/%d", v, segment, *form.GithubIssueNumber)
			ghURL = &u
		}
	}

	var projectID *int64
	if form.ProjectID != nil && *form.ProjectID > 0 {
		if _, pErr := model.Find[models.Project](r, *form.ProjectID); pErr != nil {
			return web.Invalid("project_id", "Project not found")
		}
		pid := *form.ProjectID
		projectID = &pid
	} else if ch.DefaultProjectID != nil {
		pid := *ch.DefaultProjectID
		projectID = &pid
	}

	thread := models.Thread{
		ChannelID:           ch.ID,
		ProjectID:           projectID,
		Title:               strings.TrimSpace(form.Title),
		Status:              "open",
		CreatedByIdentityID: actor.ID,
		AssigneeIdentityID:  form.AssigneeID,
		GithubRepo:          ghRepo,
		GithubIssueNumber:   form.GithubIssueNumber,
		GithubKind:          ghKind,
		GithubURL:           ghURL,
		GithubSyncEnabled:   form.GithubSyncEnabled && ghRepo != nil && form.GithubIssueNumber != nil,
		LastActivityAt:      time.Now().UTC(),
	}
	if err := model.Create(r, &thread); err != nil {
		return web.Fail(err)
	}
	board.NotifyThreadUpdated(r, &thread)

	if strings.TrimSpace(form.Body) != "" {
		if _, err := commands.PostMessageAndRun(r, board.PostMessageInput{
			ThreadID:         thread.ID,
			SenderIdentityID: actor.ID,
			Body:             form.Body,
		}); err != nil {
			return web.Fail(err)
		}
	}

	inertia.Flash(r, "success", "Thread created")
	return web.Redirect(fmt.Sprintf("/threads/%d", thread.ID))
}

type updateThreadForm struct {
	Status            string `json:"status"`
	AssigneeID        *int64 `json:"assignee_id"`
	ProjectID         *int64 `json:"project_id"`
	GithubSyncEnabled *bool  `json:"github_sync_enabled"`
}

func UpdateThread(r *web.Request) *web.Response {
	thread, err := model.FromRoute[models.Thread](r, "thread")
	if err != nil {
		return web.Fail(err)
	}
	if err := ensureChannelAccess(r, thread.ChannelID); err != nil {
		return web.Fail(err)
	}
	form, err := r.Bind[updateThreadForm]()
	if err != nil {
		return web.Fail(err)
	}

	updates := db.Values{}
	if form.Status != "" {
		switch form.Status {
		case "open", "in_progress", "review", "blocked", "done":
			updates["status"] = form.Status
		default:
			return web.Invalid("status", "Invalid thread status")
		}
	}
	if form.AssigneeID != nil {
		if *form.AssigneeID <= 0 {
			updates["assignee_identity_id"] = nil
		} else {
			updates["assignee_identity_id"] = *form.AssigneeID
		}
	}
	if form.ProjectID != nil {
		if *form.ProjectID <= 0 {
			updates["project_id"] = nil
		} else {
			if _, pErr := model.Find[models.Project](r, *form.ProjectID); pErr != nil {
				return web.Invalid("project_id", "Project not found")
			}
			updates["project_id"] = *form.ProjectID
		}
	}
	if form.GithubSyncEnabled != nil {
		updates["github_sync_enabled"] = *form.GithubSyncEnabled
	}
	if len(updates) > 0 {
		if err := model.Update(r, &thread, updates); err != nil {
			return web.Fail(err)
		}
		if refreshed, findErr := model.Find[models.Thread](r, thread.ID); findErr == nil {
			thread = refreshed
		}
		board.NotifyThreadUpdated(r, &thread)
	}
	return web.Back()
}

type postMessageForm struct {
	Body             string `json:"body"`
	ReplyToMessageID *int64 `json:"reply_to_message_id"`
	ForceGitHubSync  bool   `json:"force_github_sync"`
}

func (f *postMessageForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Body, rule.Required),
	)
}

func PostMessage(r *web.Request) *web.Response {
	actor, err := currentActor(r)
	if err != nil {
		return web.Fail(err)
	}
	thread, err := model.FromRoute[models.Thread](r, "thread")
	if err != nil {
		return web.Fail(err)
	}
	if err := ensureChannelAccess(r, thread.ChannelID); err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[postMessageForm]()
	if err != nil {
		return web.Fail(err)
	}
	if _, err := commands.PostMessageAndRun(r, board.PostMessageInput{
		ThreadID:         thread.ID,
		SenderIdentityID: actor.ID,
		ReplyToMessageID: form.ReplyToMessageID,
		Body:             form.Body,
		ForceGitHubSync:  form.ForceGitHubSync,
	}); err != nil {
		if errors.Is(err, board.ErrInvalidReplyTarget) {
			return web.Invalid("reply_to_message_id", err.Error())
		}
		return web.Fail(err)
	}
	return web.Redirect(fmt.Sprintf("/threads/%d", thread.ID))
}

func SyncThreadToGithub(r *web.Request) *web.Response {
	thread, err := model.FromRoute[models.Thread](r, "thread")
	if err != nil {
		return web.Fail(err)
	}
	if err := ensureChannelAccess(r, thread.ChannelID); err != nil {
		return web.Fail(err)
	}
	msg, err := model.Query[models.Message]().
		WhereEq("thread_id", thread.ID).
		OrderByDesc("id").
		First(r)
	if err != nil {
		return web.Fail(err)
	}
	if _, err := board.PushMessageToGitHub(r, &thread, &msg); err != nil {
		inertia.Flash(r, "error", err.Error())
		return web.Back()
	}
	inertia.Flash(r, "success", "Synced latest message to GitHub")
	return web.Back()
}

type updateOwnIdentityForm struct {
	Handle      string `json:"handle"`
	DisplayName string `json:"display_name"`
}

func (f *updateOwnIdentityForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Handle, rule.Required, rule.Max(40)),
		rule.Field(&f.DisplayName, rule.Max(100)),
	)
}

func UpdateOwnIdentity(r *web.Request) *web.Response {
	actor, err := currentActor(r)
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[updateOwnIdentityForm]()
	if err != nil {
		return web.Fail(err)
	}
	handle := models.SanitizeHandle(form.Handle)
	if handle == "all" {
		return web.Invalid("handle", "Handle @all is reserved for channel-wide mentions")
	}
	updates := db.Values{
		"handle": handle,
	}
	if name := strings.TrimSpace(form.DisplayName); name != "" {
		updates["display_name"] = name
	}
	if err := model.Update(r, &actor, updates); err != nil {
		if db.IsUniqueViolation(err) {
			return web.Invalid("handle", "Handle already taken")
		}
		return web.Fail(err)
	}
	inertia.Flash(r, "success", fmt.Sprintf("Updated your handle to @%s", handle))
	return web.Back()
}

func SetupGuide(r *web.Request) *web.Response {
	identities, err := model.Query[models.Identity]().WhereEq("is_archived", false).OrderBy("kind").OrderBy("handle").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	board.ApplyIdentityPresence(r, identities, date.Now(r).UTC())
	channels, err := models.VisibleChannels(r, currentUserID(r))
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Setup/Index", inertia.Props{
		"allIdentities": identities,
		"channels":      channels,
		"appUrl":        r.Root(),
	})
}

func safeIdentityRedirect(raw string) string {
	if strings.TrimSpace(raw) == "/setup" {
		return "/setup"
	}
	return "/identities"
}

func IdentitiesIndex(r *web.Request) *web.Response {
	identities, err := model.Query[models.Identity]().WhereEq("is_archived", false).OrderBy("kind").OrderBy("handle").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	now := date.Now(r).UTC()
	board.ApplyIdentityPresence(r, identities, now)
	bindings, err := model.Query[models.IdentityProject]().OrderBy("id").With("project").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	for i := range bindings {
		bindings[i].Status = board.EffectiveBindingStatus(r, &bindings[i], now)
	}
	return inertia.Render("Identities/Index", inertia.Props{
		"allIdentities":   identities,
		"projectBindings": bindings,
		"appUrl":          r.Root(),
	})
}

type createIdentityForm struct {
	Handle      string `json:"handle"`
	DisplayName string `json:"display_name"`
	Kind        string `json:"kind"`
	Vendor      string `json:"vendor"`
	RedirectTo  string `json:"redirect_to"`
}

func (f *createIdentityForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Handle, rule.Required, rule.Max(40)),
		rule.Field(&f.DisplayName, rule.Required, rule.Max(100)),
		rule.Field(&f.Kind, rule.Required, rule.In("human", "agent", "workflow")),
		rule.Field(&f.Vendor, rule.Required, rule.In("human", "claude-code", "codex", "antigravity", "cursor", "custom")),
	)
}

func CreateIdentity(r *web.Request) *web.Response {
	form, err := r.Validate[createIdentityForm]()
	if err != nil {
		return web.Fail(err)
	}
	handle := models.SanitizeHandle(form.Handle)
	if handle == "all" {
		return web.Invalid("handle", "Handle @all is reserved for channel-wide mentions")
	}
	rawToken, tokenHash, tokenPrefix, err := models.GenerateAPIToken()
	if err != nil {
		return web.Fail(err)
	}
	var ownerID *int64
	if currentUser := models.CurrentUser(r); currentUser != nil {
		uid := currentUser.ID
		ownerID = &uid
	}
	identity := models.Identity{
		Handle:      handle,
		DisplayName: strings.TrimSpace(form.DisplayName),
		Kind:        form.Kind,
		Vendor:      form.Vendor,
		OwnerUserID: ownerID,
		TokenHash:   &tokenHash,
		TokenPrefix: &tokenPrefix,
		Status:      "offline",
		Metadata:    "{}",
	}
	if err := model.Create(r, &identity); err != nil {
		if db.IsUniqueViolation(err) {
			return web.Invalid("handle", "Handle already taken")
		}
		return web.Fail(err)
	}

	inertia.Flash(r, "new_token", map[string]any{
		"handle": identity.Handle,
		"vendor": identity.Vendor,
		"token":  rawToken,
	})
	inertia.Flash(r, "success", fmt.Sprintf("Created @%s", identity.Handle))
	return web.Redirect(safeIdentityRedirect(form.RedirectTo))
}

type rotateTokenForm struct {
	RedirectTo string `json:"redirect_to"`
}

func RotateToken(r *web.Request) *web.Response {
	identity, err := model.FromRoute[models.Identity](r, "identity")
	if err != nil {
		return web.Fail(err)
	}
	if !identity.CanManageToken(models.CurrentUser(r)) {
		return web.Abort(http.StatusForbidden)
	}
	if identity.IsArchived {
		return web.Abort(http.StatusNotFound)
	}
	var opts rotateTokenForm
	_ = r.BindInto(&opts)

	rawToken, tokenHash, tokenPrefix, err := models.GenerateAPIToken()
	if err != nil {
		return web.Fail(err)
	}
	if err := model.Update(r, &identity, db.Values{
		"token_hash":   tokenHash,
		"token_prefix": tokenPrefix,
	}); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "new_token", map[string]any{
		"handle": identity.Handle,
		"vendor": identity.Vendor,
		"token":  rawToken,
	})
	inertia.Flash(r, "success", fmt.Sprintf("Rotated token for @%s", identity.Handle))
	return web.Redirect(safeIdentityRedirect(opts.RedirectTo))
}

type updateWakeForm struct {
	Format     string `json:"format"`
	URL        string `json:"url"`
	Token      string `json:"token"`
	RedirectTo string `json:"redirect_to"`
}

func (f *updateWakeForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Format, rule.Required, rule.In("off", wake.FormatClaudeRoutine, wake.FormatGeneric)),
		rule.Field(&f.URL, rule.Max(2000)),
		rule.Field(&f.Token, rule.Max(4096)),
	)
}

// UpdateIdentityWake sets or clears the webhook that wakes an identity's remote agent run
// when it receives an unread inbox item. Only the identity's owner may change it.
func UpdateIdentityWake(r *web.Request) *web.Response {
	identity, err := model.FromRoute[models.Identity](r, "identity")
	if err != nil {
		return web.Fail(err)
	}
	if !identity.CanManageToken(models.CurrentUser(r)) {
		return web.Abort(http.StatusForbidden)
	}
	if identity.IsArchived {
		return web.Abort(http.StatusNotFound)
	}
	form, err := r.Validate[updateWakeForm]()
	if err != nil {
		return web.Fail(err)
	}

	if form.Format == "off" {
		if err := model.Update(r, &identity, db.Values{
			"wake_format":          nil,
			"wake_url":             nil,
			"wake_token_encrypted": nil,
			"wake_last_error":      nil,
		}); err != nil {
			return web.Fail(err)
		}
		inertia.Flash(r, "success", fmt.Sprintf("Turned off cloud wake for @%s", identity.Handle))
		return web.Redirect(safeIdentityRedirect(form.RedirectTo))
	}

	if identity.Kind == "human" {
		return web.Invalid("format", "Only agent and workflow identities can be woken in the cloud")
	}
	target := strings.TrimSpace(form.URL)
	if err := wake.ValidateURL(r, form.Format, target); err != nil {
		return web.Invalid("url", err.Error())
	}

	// A saved token only stays valid for the endpoint it was issued for, so keep it only when
	// neither the format nor the URL changed.
	token := strings.TrimSpace(form.Token)
	sameEndpoint := identity.WakeFormat != nil && *identity.WakeFormat == form.Format &&
		identity.WakeURL != nil && *identity.WakeURL == target
	keepToken := token == "" && sameEndpoint &&
		identity.WakeTokenEncrypted != nil && strings.TrimSpace(*identity.WakeTokenEncrypted) != ""
	if form.Format == wake.FormatClaudeRoutine && token == "" && !keepToken {
		return web.Invalid("token", "Paste the API trigger token from the Claude routine")
	}

	updates := db.Values{
		"wake_format":     form.Format,
		"wake_url":        target,
		"wake_last_error": nil,
	}
	switch {
	case token != "":
		encrypted, err := crypt.EncryptString(r, token)
		if err != nil {
			return web.Fail(err)
		}
		updates["wake_token_encrypted"] = encrypted
	case !keepToken:
		updates["wake_token_encrypted"] = nil
	}
	if err := model.Update(r, &identity, updates); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "success", fmt.Sprintf("Cloud wake is on for @%s", identity.Handle))
	return web.Redirect(safeIdentityRedirect(form.RedirectTo))
}

// DestroyIdentity removes an owned agent or workflow identity. If the identity has never
// authored messages, threads, command runs, or schedules, its row is deleted; otherwise it is
// archived with its Bearer token and cloud wake webhook revoked so thread history stays intact.
func DestroyIdentity(r *web.Request) *web.Response {
	identity, err := model.FromRoute[models.Identity](r, "identity")
	if err != nil {
		return web.Fail(err)
	}
	if !identity.CanManageToken(models.CurrentUser(r)) {
		return web.Abort(http.StatusForbidden)
	}
	if identity.Kind == "human" || identity.UserID != nil {
		return web.Invalid("identity", "Human account identities cannot be removed")
	}
	if identity.Handle == "board-bot" {
		return web.Invalid("identity", "The system @board-bot identity cannot be removed")
	}

	var opts rotateTokenForm
	_ = r.BindInto(&opts)

	if identity.IsArchived {
		return web.Redirect(safeIdentityRedirect(opts.RedirectTo))
	}

	archived := false
	err = db.Transaction(r, func(tx context.Context) error {
		if _, err := db.Table("channel_identities").WhereEq("identity_id", identity.ID).Delete(tx); err != nil {
			return err
		}
		if _, err := db.Table("identity_projects").WhereEq("identity_id", identity.ID).Delete(tx); err != nil {
			return err
		}
		if _, err := db.Table("inbox_items").WhereEq("recipient_identity_id", identity.ID).Delete(tx); err != nil {
			return err
		}

		msgCount, err := model.Query[models.Message]().WhereEq("sender_identity_id", identity.ID).Count(tx)
		if err != nil {
			return err
		}
		threadCount, err := model.Query[models.Thread]().WhereEq("created_by_identity_id", identity.ID).Count(tx)
		if err != nil {
			return err
		}
		runCount, err := model.Query[models.CommandRun]().WhereEq("triggered_by_identity_id", identity.ID).Count(tx)
		if err != nil {
			return err
		}
		schedCount, err := model.Query[models.Schedule]().WhereEq("sender_identity_id", identity.ID).Count(tx)
		if err != nil {
			return err
		}

		if msgCount+threadCount+runCount+schedCount == 0 {
			return model.Delete(tx, &identity)
		}

		archived = true
		if _, err := db.Table("threads").WhereEq("assignee_identity_id", identity.ID).Update(tx, db.Values{"assignee_identity_id": nil}); err != nil {
			return err
		}
		if _, err := db.Table("commands").WhereEq("target_identity_id", identity.ID).Update(tx, db.Values{"target_identity_id": nil}); err != nil {
			return err
		}
		if _, err := db.Table("schedules").WhereEq("target_identity_id", identity.ID).Update(tx, db.Values{"target_identity_id": nil}); err != nil {
			return err
		}
		return model.Update(tx, &identity, db.Values{
			"is_archived":          true,
			"status":               "offline",
			"token_hash":           nil,
			"token_prefix":         nil,
			"wake_format":          nil,
			"wake_url":             nil,
			"wake_token_encrypted": nil,
			"wake_last_error":      nil,
		})
	})
	if err != nil {
		return web.Fail(err)
	}

	if archived {
		inertia.Flash(r, "success", fmt.Sprintf("Archived @%s (token revoked; thread history preserved)", identity.Handle))
	} else {
		inertia.Flash(r, "success", fmt.Sprintf("Removed @%s", identity.Handle))
	}
	return web.Redirect(safeIdentityRedirect(opts.RedirectTo))
}

func InboxIndex(r *web.Request) *web.Response {
	stateFilter := strings.TrimSpace(r.URL.Query().Get("state"))
	identityFilter := strings.TrimSpace(r.URL.Query().Get("identity_id"))
	projectFilter := strings.TrimSpace(r.URL.Query().Get("project_id"))

	q := model.Query[models.InboxItem]().
		OrderByDesc("id").
		Limit(100).
		With("recipient", "message", "thread", "project")
	if stateFilter != "" {
		q = q.WhereEq("state", stateFilter)
	}
	if identityFilter != "" {
		if id, err := strconv.ParseInt(identityFilter, 10, 64); err == nil && id > 0 {
			q = q.WhereEq("recipient_identity_id", id)
		}
	}
	if projectFilter != "" {
		if pid, err := strconv.ParseInt(projectFilter, 10, 64); err == nil && pid > 0 {
			q = q.WhereEq("project_id", pid)
		}
	}
	items, err := q.Get(r)
	if err != nil {
		return web.Fail(err)
	}
	visibleSet, err := models.VisibleChannelIDSet(r, currentUserID(r))
	if err != nil {
		return web.Fail(err)
	}
	filteredItems := make([]models.InboxItem, 0, len(items))
	for i := range items {
		if items[i].Thread != nil && !visibleSet[items[i].Thread.ChannelID] {
			continue
		}
		filteredItems = append(filteredItems, items[i])
	}
	var actorIdentityID int64
	if user := models.CurrentUser(r); user != nil {
		if humanID, idErr := models.EnsureHumanIdentity(r, user); idErr == nil {
			actorIdentityID = humanID.ID
		}
	}
	queueItems, err := buildInboxQueueItems(r, filteredItems, models.CurrentUser(r), actorIdentityID)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Inbox/Index", inertia.Props{
		"items":          queueItems,
		"stateFilter":    stateFilter,
		"identityFilter": identityFilter,
		"projectFilter":  projectFilter,
	})
}

func safeInboxRedirect(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "/inbox") && !strings.HasPrefix(trimmed, "//") {
		return trimmed
	}
	return "/inbox"
}

func AckInboxItem(r *web.Request) *web.Response {
	item, err := model.FromRoute[models.InboxItem](r, "item")
	if err != nil {
		return web.Fail(err)
	}
	thread, err := model.Find[models.Thread](r, item.ThreadID)
	if err != nil {
		return web.Fail(err)
	}
	if err := ensureChannelAccess(r, thread.ChannelID); err != nil {
		return web.Fail(err)
	}
	recipient, err := model.Find[models.Identity](r, item.RecipientIdentityID)
	if err != nil {
		return web.Fail(err)
	}
	if !recipient.CanManageToken(models.CurrentUser(r)) {
		return web.Abort(http.StatusForbidden)
	}

	type ackItemForm struct {
		ReturnTo string `json:"return_to"`
	}
	form, _ := r.Bind[ackItemForm]()

	if _, err := board.ForceAckInbox(r, item.ID); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "success", fmt.Sprintf("Marked @%s inbox item as read", recipient.Handle))
	return web.Redirect(safeInboxRedirect(form.ReturnTo))
}

func AckAllInbox(r *web.Request) *web.Response {
	type ackAllForm struct {
		IdentityID *int64 `json:"identity_id"`
		ReturnTo   string `json:"return_to"`
	}
	form, _ := r.Bind[ackAllForm]()

	user := models.CurrentUser(r)
	if user == nil {
		return web.Abort(http.StatusForbidden)
	}

	var target models.Identity
	if form.IdentityID != nil && *form.IdentityID > 0 {
		loaded, err := model.Find[models.Identity](r, *form.IdentityID)
		if err != nil {
			return web.Fail(err)
		}
		if !loaded.CanManageToken(user) {
			return web.Abort(http.StatusForbidden)
		}
		target = loaded
	} else {
		humanID, err := models.EnsureHumanIdentity(r, user)
		if err != nil {
			return web.Fail(err)
		}
		target = humanID
	}

	channels, err := models.VisibleChannels(r, currentUserID(r))
	if err != nil {
		return web.Fail(err)
	}
	visibleChannelIDs := make([]int64, 0, len(channels))
	for _, ch := range channels {
		visibleChannelIDs = append(visibleChannelIDs, ch.ID)
	}

	n, err := board.AckAllUnreadForIdentity(r, target.ID, visibleChannelIDs)
	if err != nil {
		return web.Fail(err)
	}
	if n > 0 {
		inertia.Flash(r, "success", fmt.Sprintf("Marked %d unread items for @%s as read", n, target.Handle))
	} else {
		inertia.Flash(r, "success", fmt.Sprintf("No unread items for @%s", target.Handle))
	}
	return web.Redirect(safeInboxRedirect(form.ReturnTo))
}

func CommandsIndex(r *web.Request) *web.Response {
	cmds, err := model.Query[models.Command]().OrderBy("name").With("target_identity").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	runs, err := model.Query[models.CommandRun]().OrderByDesc("id").Limit(30).With("command", "thread", "triggered_by").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	visibleSet, err := models.VisibleChannelIDSet(r, currentUserID(r))
	if err != nil {
		return web.Fail(err)
	}
	filteredRuns := make([]models.CommandRun, 0, len(runs))
	for _, run := range runs {
		if run.Thread == nil || visibleSet[run.Thread.ChannelID] {
			filteredRuns = append(filteredRuns, run)
		}
	}
	return inertia.Render("Commands/Index", inertia.Props{
		"commands": cmds,
		"runs":     filteredRuns,
	})
}

type createCommandForm struct {
	Name             string `json:"name"`
	Description      string `json:"description"`
	HandlerType      string `json:"handler_type"`
	TargetIdentityID *int64 `json:"target_identity_id"`
	WebhookURL       string `json:"webhook_url"`
	WebhookSecret    string `json:"webhook_secret"`
	GithubRepo       string `json:"github_repo"`
	GithubWorkflow   string `json:"github_workflow"`
	PromptTemplate   string `json:"prompt_template"`
}

func (f *createCommandForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(40)),
		rule.Field(&f.HandlerType, rule.Required, rule.In("agent_dispatch", "builtin", "webhook", "github_dispatch")),
	)
}

func CreateCommand(r *web.Request) *web.Response {
	form, err := r.Validate[createCommandForm]()
	if err != nil {
		return web.Fail(err)
	}
	var targetID *int64
	if form.TargetIdentityID != nil && *form.TargetIdentityID > 0 {
		targetID = form.TargetIdentityID
	}
	var whURL, whSec, ghRepo, ghWf *string
	if strings.TrimSpace(form.WebhookURL) != "" {
		v := strings.TrimSpace(form.WebhookURL)
		whURL = &v
	}
	if form.HandlerType == "webhook" {
		if err := commands.ValidateWebhookURL(form.WebhookURL, false); err != nil {
			return web.Invalid("webhook_url", err.Error())
		}
	}
	if strings.TrimSpace(form.WebhookSecret) != "" {
		v := strings.TrimSpace(form.WebhookSecret)
		whSec = &v
	}
	if strings.TrimSpace(form.GithubRepo) != "" {
		v := strings.TrimSpace(form.GithubRepo)
		ghRepo = &v
	}
	if strings.TrimSpace(form.GithubWorkflow) != "" {
		v := strings.TrimSpace(form.GithubWorkflow)
		ghWf = &v
	}

	cmd := models.Command{
		Name:             models.SanitizeHandle(strings.TrimPrefix(form.Name, "/")),
		Description:      strings.TrimSpace(form.Description),
		HandlerType:      form.HandlerType,
		TargetIdentityID: targetID,
		WebhookURL:       whURL,
		WebhookSecret:    whSec,
		GithubRepo:       ghRepo,
		GithubWorkflow:   ghWf,
		PromptTemplate:   strings.TrimSpace(form.PromptTemplate),
		IsEnabled:        true,
	}
	if err := model.Create(r, &cmd); err != nil {
		if db.IsUniqueViolation(err) {
			return web.Invalid("name", "Command name already exists")
		}
		return web.Fail(err)
	}
	inertia.Flash(r, "success", fmt.Sprintf("Registered /%s", cmd.Name))
	return web.Redirect("/commands")
}

func ToggleCommand(r *web.Request) *web.Response {
	cmd, err := model.FromRoute[models.Command](r, "command")
	if err != nil {
		return web.Fail(err)
	}
	if err := model.Update(r, &cmd, db.Values{"is_enabled": !cmd.IsEnabled}); err != nil {
		return web.Fail(err)
	}
	return web.Redirect("/commands")
}

func SchedulesIndex(r *web.Request) *web.Response {
	list, err := model.Query[models.Schedule]().
		OrderBy("id").
		With("channel", "thread", "sender", "target").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}
	visibleSet, err := models.VisibleChannelIDSet(r, currentUserID(r))
	if err != nil {
		return web.Fail(err)
	}
	filtered := make([]models.Schedule, 0, len(list))
	for _, s := range list {
		if visibleSet[s.ChannelID] {
			filtered = append(filtered, s)
		}
	}
	return inertia.Render("Schedules/Index", inertia.Props{
		"schedules": filtered,
	})
}

type createScheduleForm struct {
	Name             string `json:"name"`
	CronExpr         string `json:"cron_expr"`
	Timezone         string `json:"timezone"`
	ChannelID        int64  `json:"channel_id"`
	TargetIdentityID *int64 `json:"target_identity_id"`
	MessageTemplate  string `json:"message_template"`
}

func (f *createScheduleForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(120)),
		rule.Field(&f.CronExpr, rule.Required),
		rule.Field(&f.ChannelID, rule.Required, rule.Min(1)),
		rule.Field(&f.MessageTemplate, rule.Required),
	)
}

func CreateSchedule(r *web.Request) *web.Response {
	actor, err := currentActor(r)
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[createScheduleForm]()
	if err != nil {
		return web.Fail(err)
	}
	if err := ensureChannelAccess(r, form.ChannelID); err != nil {
		return web.Fail(err)
	}
	tz := strings.TrimSpace(form.Timezone)
	if tz == "" {
		tz = "UTC"
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return web.Invalid("timezone", "Invalid timezone")
	}
	nextRun, err := schedules.NextRun(form.CronExpr, time.Now().UTC(), loc)
	if err != nil {
		return web.Invalid("cron_expr", err.Error())
	}

	var targetID *int64
	if form.TargetIdentityID != nil && *form.TargetIdentityID > 0 {
		targetID = form.TargetIdentityID
	}

	sched := models.Schedule{
		Name:             strings.TrimSpace(form.Name),
		CronExpr:         strings.TrimSpace(form.CronExpr),
		Timezone:         tz,
		ChannelID:        form.ChannelID,
		SenderIdentityID: actor.ID,
		TargetIdentityID: targetID,
		MessageTemplate:  strings.TrimSpace(form.MessageTemplate),
		IsEnabled:        true,
		NextRunAt:        &nextRun,
	}
	if err := model.Create(r, &sched); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "success", fmt.Sprintf("Scheduled %q", sched.Name))
	return web.Redirect("/schedules")
}

type updateScheduleForm struct {
	CronExpr        string `json:"cron_expr"`
	Timezone        string `json:"timezone"`
	MessageTemplate string `json:"message_template"`
}

func (f *updateScheduleForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.CronExpr, rule.Required),
	)
}

func UpdateSchedule(r *web.Request) *web.Response {
	sched, err := model.FromRoute[models.Schedule](r, "schedule")
	if err != nil {
		return web.Fail(err)
	}
	if err := ensureChannelAccess(r, sched.ChannelID); err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[updateScheduleForm]()
	if err != nil {
		return web.Fail(err)
	}

	tz := strings.TrimSpace(form.Timezone)
	if tz == "" {
		tz = strings.TrimSpace(sched.Timezone)
		if tz == "" {
			tz = "UTC"
		}
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return web.Invalid("timezone", "Invalid timezone")
	}

	cronExpr := strings.TrimSpace(form.CronExpr)
	nextRun, err := schedules.NextRun(cronExpr, time.Now().UTC(), loc)
	if err != nil {
		return web.Invalid("cron_expr", err.Error())
	}

	updates := db.Values{
		"cron_expr":   cronExpr,
		"timezone":    tz,
		"next_run_at": nextRun,
	}
	if tpl := strings.TrimSpace(form.MessageTemplate); tpl != "" {
		updates["message_template"] = tpl
	}
	if err := model.Update(r, &sched, updates); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "success", fmt.Sprintf("Updated schedule %q (%s · %s)", sched.Name, cronExpr, tz))
	return web.Redirect("/schedules")
}

func ToggleSchedule(r *web.Request) *web.Response {
	sched, err := model.FromRoute[models.Schedule](r, "schedule")
	if err != nil {
		return web.Fail(err)
	}
	if err := ensureChannelAccess(r, sched.ChannelID); err != nil {
		return web.Fail(err)
	}
	if err := model.Update(r, &sched, db.Values{"is_enabled": !sched.IsEnabled}); err != nil {
		return web.Fail(err)
	}
	return web.Redirect("/schedules")
}

func TriggerScheduleNow(r *web.Request) *web.Response {
	sched, err := model.FromRoute[models.Schedule](r, "schedule")
	if err != nil {
		return web.Fail(err)
	}
	if err := ensureChannelAccess(r, sched.ChannelID); err != nil {
		return web.Fail(err)
	}
	if _, err := schedules.TriggerSchedule(r, sched.ID, time.Now().UTC(), false); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "success", fmt.Sprintf("Triggered %q", sched.Name))
	return web.Redirect("/schedules")
}

func GithubIndex(r *web.Request) *web.Response {
	visibleSet, err := models.VisibleChannelIDSet(r, currentUserID(r))
	if err != nil {
		return web.Fail(err)
	}
	integrations, err := model.Query[models.GithubIntegration]().
		OrderBy("repo").
		With("default_channel").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}
	visibleIntegrations := make([]models.GithubIntegration, 0, len(integrations))
	for _, intg := range integrations {
		if visibleSet[intg.DefaultChannelID] {
			visibleIntegrations = append(visibleIntegrations, intg)
		}
	}
	linkedThreads, err := model.Query[models.Thread]().
		WhereNotNull("github_issue_number").
		OrderByDesc("last_activity_at").
		Limit(30).
		With("channel", "assignee").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}
	visibleThreads := make([]models.Thread, 0, len(linkedThreads))
	for _, t := range linkedThreads {
		if visibleSet[t.ChannelID] {
			visibleThreads = append(visibleThreads, t)
		}
	}
	currentUser := models.CurrentUser(r)
	if currentUser != nil {
		if loaded, loadErr := model.Find[models.User](r, currentUser.ID); loadErr == nil {
			currentUser = &loaded
		}
	}
	return inertia.Render("Integrations/GitHub", inertia.Props{
		"integrations":         visibleIntegrations,
		"linkedThreads":        visibleThreads,
		"webhookUrl":           r.Root() + "/webhooks/github",
		"githubOAuthEnabled":   authPolicy(r).GithubOAuthEnabled,
		"githubReposConnected": currentUser != nil && currentUser.HasGithubRepoAccess(),
	})
}

type listGithubReposRequest struct {
	AccessToken string `json:"access_token"`
}

func ListGithubRepos(r *web.Request) *web.Response {
	var token, source string
	if r.Method == http.MethodPost {
		var body listGithubReposRequest
		if err := r.JSONInto(&body); err != nil && !r.IsJSON() {
			// Ignore empty or non-JSON bodies and fall back to user's OAuth token.
		}
		if clean := strings.TrimSpace(body.AccessToken); clean != "" {
			token = clean
			source = "pat"
		}
	}

	if token == "" {
		if user := models.CurrentUser(r); user != nil {
			if loaded, loadErr := model.Find[models.User](r, user.ID); loadErr == nil {
				user = &loaded
			}
			if user.HasGithubRepoAccess() {
				dec, err := crypt.DecryptString(r, *user.GithubTokenEncrypted)
				if err == nil && strings.TrimSpace(dec) != "" {
					token = strings.TrimSpace(dec)
					source = "oauth"
				}
			}
		}
	}

	if token == "" {
		return web.JSON(map[string]any{
			"repos":         []githubclient.Repository{},
			"needs_connect": true,
		})
	}

	var ghClient *githubclient.Client
	if svcs := services.From(r); svcs != nil && svcs.Github != nil {
		ghClient = svcs.Github.WithToken(token)
	} else {
		ghClient = githubclient.NewFromEnv().WithToken(token)
	}

	repos, err := ghClient.ListUserRepos(r)
	if errors.Is(err, githubclient.ErrUnauthorized) {
		return web.JSON(map[string]any{
			"repos":         []githubclient.Repository{},
			"needs_connect": source == "oauth",
			"error":         "GitHub token is invalid, expired, or lacks repository read access.",
		})
	}
	if err != nil {
		resp := web.JSON(map[string]any{
			"repos": []githubclient.Repository{},
			"error": "Could not load repositories from GitHub right now.",
		})
		resp.Status = http.StatusBadGateway
		return resp
	}

	if repos == nil {
		repos = []githubclient.Repository{}
	}
	return web.JSON(map[string]any{
		"repos":  repos,
		"source": source,
	})
}

type createGithubIntegrationForm struct {
	Repo             string `json:"repo"`
	DefaultChannelID int64  `json:"default_channel_id"`
	WebhookSecret    string `json:"webhook_secret"`
	AccessToken      string `json:"access_token"`
	SyncIssues       bool   `json:"sync_issues"`
	SyncComments     bool   `json:"sync_comments"`
	PushHandoffsOnly bool   `json:"push_handoffs_only"`
}

func (f *createGithubIntegrationForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Repo, rule.Required, rule.Regex(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)),
		rule.Field(&f.DefaultChannelID, rule.Required, rule.Min(1)),
	)
}

func CreateGithubIntegration(r *web.Request) *web.Response {
	form, err := r.Validate[createGithubIntegrationForm]()
	if err != nil {
		return web.Fail(err)
	}
	if err := ensureChannelAccess(r, form.DefaultChannelID); err != nil {
		return web.Fail(err)
	}
	var secret *string
	if strings.TrimSpace(form.WebhookSecret) != "" {
		v := strings.TrimSpace(form.WebhookSecret)
		secret = &v
	}
	var tokenEnc, tokenPrefix *string
	if cleanToken := strings.TrimSpace(form.AccessToken); cleanToken != "" {
		enc, err := crypt.EncryptString(r, cleanToken)
		if err != nil {
			return web.Fail(err)
		}
		pref := models.GitHubTokenPrefix(cleanToken)
		tokenEnc = &enc
		tokenPrefix = &pref
	}
	integration := models.GithubIntegration{
		Repo:                 strings.TrimSpace(form.Repo),
		DefaultChannelID:     form.DefaultChannelID,
		WebhookSecret:        secret,
		AccessTokenEncrypted: tokenEnc,
		AccessTokenPrefix:    tokenPrefix,
		SyncIssues:           form.SyncIssues,
		SyncComments:         form.SyncComments,
		PushHandoffsOnly:     form.PushHandoffsOnly,
	}
	if err := model.Create(r, &integration); err != nil {
		if db.IsUniqueViolation(err) {
			return web.Invalid("repo", "Repository integration already configured")
		}
		return web.Fail(err)
	}
	inertia.Flash(r, "success", fmt.Sprintf("Connected %s", integration.Repo))
	return web.Redirect("/integrations/github")
}

type updateGithubIntegrationForm struct {
	SyncIssues       *bool  `json:"sync_issues"`
	SyncComments     *bool  `json:"sync_comments"`
	PushHandoffsOnly *bool  `json:"push_handoffs_only"`
	AccessToken      string `json:"access_token"`
	ClearAccessToken bool   `json:"clear_access_token"`
}

func UpdateGithubIntegration(r *web.Request) *web.Response {
	integration, err := model.FromRoute[models.GithubIntegration](r, "integration")
	if err != nil {
		return web.Fail(err)
	}
	if err := ensureChannelAccess(r, integration.DefaultChannelID); err != nil {
		return web.Fail(err)
	}
	form, err := r.Bind[updateGithubIntegrationForm]()
	if err != nil {
		return web.Fail(err)
	}
	updates := db.Values{}
	if form.SyncIssues != nil {
		updates["sync_issues"] = *form.SyncIssues
	}
	if form.SyncComments != nil {
		updates["sync_comments"] = *form.SyncComments
	}
	if form.PushHandoffsOnly != nil {
		updates["push_handoffs_only"] = *form.PushHandoffsOnly
	}
	if form.ClearAccessToken {
		updates["access_token_encrypted"] = nil
		updates["access_token_prefix"] = nil
	} else if cleanToken := strings.TrimSpace(form.AccessToken); cleanToken != "" {
		enc, err := crypt.EncryptString(r, cleanToken)
		if err != nil {
			return web.Fail(err)
		}
		updates["access_token_encrypted"] = enc
		updates["access_token_prefix"] = models.GitHubTokenPrefix(cleanToken)
	}

	if len(updates) > 0 {
		if err := model.Update(r, &integration, updates); err != nil {
			return web.Fail(err)
		}
	}
	if form.ClearAccessToken {
		inertia.Flash(r, "success", fmt.Sprintf("Reverted %s to default GITHUB_TOKEN", integration.Repo))
	} else if strings.TrimSpace(form.AccessToken) != "" {
		inertia.Flash(r, "success", fmt.Sprintf("Saved custom GitHub token for %s", integration.Repo))
	}
	return web.Redirect("/integrations/github")
}
