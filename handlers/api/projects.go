package api

import (
	"errors"
	"net/http"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
	"app/services/board"
	"app/services/githubclient"
)

type projectAgentSummary struct {
	IdentityID     int64                  `json:"identity_id"`
	Handle         string                 `json:"handle"`
	DisplayName    string                 `json:"display_name"`
	Vendor         string                 `json:"vendor"`
	Status         string                 `json:"status"`
	DeliveryStatus string                 `json:"delivery_status"`
	Binding        models.IdentityProject `json:"binding"`
}

func ListProjects(r *web.Request) *web.Response {
	projects, err := model.Query[models.Project]().
		WhereEq("is_archived", false).
		OrderBy("slug").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"projects": projects})
}

type createProjectInput struct {
	Slug          string  `json:"slug"`
	Name          string  `json:"name"`
	Description   string  `json:"description"`
	GithubRepo    *string `json:"github_repo"`
	DefaultBranch *string `json:"default_branch"`
}

func (f *createProjectInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(100)),
	)
}

func CreateProject(r *web.Request) *web.Response {
	actor := r.User[models.Identity]()
	form, err := r.Validate[createProjectInput]()
	if err != nil {
		return web.Fail(err)
	}
	if form.GithubRepo != nil && strings.TrimSpace(*form.GithubRepo) != "" {
		if _, _, err := githubclient.ValidateRepo(*form.GithubRepo); err != nil {
			return web.Invalid("github_repo", err.Error())
		}
		trimmed := strings.TrimSpace(*form.GithubRepo)
		form.GithubRepo = &trimmed
	} else {
		form.GithubRepo = nil
	}
	if form.DefaultBranch != nil && strings.TrimSpace(*form.DefaultBranch) != "" {
		trimmed := strings.TrimSpace(*form.DefaultBranch)
		form.DefaultBranch = &trimmed
	} else {
		form.DefaultBranch = nil
	}

	slugSrc := strings.TrimSpace(form.Slug)
	if slugSrc == "" {
		slugSrc = form.Name
	}
	project := models.Project{
		Slug:            models.SanitizeHandle(slugSrc),
		Name:            strings.TrimSpace(form.Name),
		Description:     strings.TrimSpace(form.Description),
		GithubRepo:      form.GithubRepo,
		DefaultBranch:   form.DefaultBranch,
		CreatedByUserID: models.EffectiveUserID(actor),
		IsArchived:      false,
	}
	if err := model.Create(r, &project); err != nil {
		if db.IsUniqueViolation(err) {
			return web.Invalid("slug", "project slug already exists")
		}
		return web.Fail(err)
	}
	return web.Created(map[string]any{"project": project})
}

func ListProjectAgents(r *web.Request) *web.Response {
	project, err := models.ResolveProject(r, nil, r.PathValue("slug"))
	if err != nil {
		return web.Fail(err)
	}
	if project == nil {
		return web.Abort(http.StatusNotFound)
	}
	bindings, err := model.Query[models.IdentityProject]().
		WhereEq("project_id", project.ID).
		OrderBy("id").
		With("identity").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}
	pid := project.ID
	agents := make([]projectAgentSummary, 0, len(bindings))
	for _, b := range bindings {
		if b.Identity == nil {
			continue
		}
		agents = append(agents, projectAgentSummary{
			IdentityID:     b.IdentityID,
			Handle:         b.Identity.Handle,
			DisplayName:    b.Identity.DisplayName,
			Vendor:         b.Identity.Vendor,
			Status:         b.Status,
			DeliveryStatus: board.ResolveDeliveryStatus(r, b.Identity, &pid),
			Binding:        b,
		})
	}
	return web.JSON(map[string]any{
		"project": project,
		"agents":  agents,
	})
}

type bindProjectInput struct {
	Status   string         `json:"status"`
	Metadata map[string]any `json:"metadata"`
}

func (f *bindProjectInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Status, rule.In("online", "idle", "offline")),
	)
}

func BindProject(r *web.Request) *web.Response {
	actor := r.User[models.Identity]()
	project, err := models.ResolveProject(r, nil, r.PathValue("slug"))
	if err != nil {
		return web.Fail(err)
	}
	if project == nil {
		return web.Abort(http.StatusNotFound)
	}
	var form bindProjectInput
	_ = r.BindInto(&form)
	if form.Status != "" {
		switch form.Status {
		case "online", "idle", "offline":
		default:
			return web.Invalid("status", "invalid status")
		}
	}
	binding, err := models.UpsertIdentityProjectBinding(r, actor.ID, project.ID, form.Status, form.Metadata)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{
		"project": project,
		"binding": binding,
	})
}

func UnbindProject(r *web.Request) *web.Response {
	actor := r.User[models.Identity]()
	project, err := models.ResolveProject(r, nil, r.PathValue("slug"))
	if err != nil {
		return web.Fail(err)
	}
	if project == nil {
		return web.Abort(http.StatusNotFound)
	}
	existing, err := model.Query[models.IdentityProject]().
		WhereEq("identity_id", actor.ID).
		WhereEq("project_id", project.ID).
		First(r)
	if err != nil {
		if db.IsNotFound(err) {
			return web.NoContent()
		}
		return web.Fail(err)
	}
	// Preserve any cloud wake webhook configured on this binding; only clear local presence if one exists.
	if existing.HasWakeWebhook() {
		if err := model.Update(r, &existing, db.Values{"status": "offline"}); err != nil {
			return web.Fail(err)
		}
		return web.NoContent()
	}
	if err := model.Delete(r, &existing); err != nil {
		return web.Fail(err)
	}
	return web.NoContent()
}

type delegateTaskInput struct {
	RecipientHandle     string `json:"recipient_handle"`
	RecipientIdentityID int64  `json:"recipient_identity_id"`
	ProjectSlug         string `json:"project_slug"`
	ProjectID           *int64 `json:"project_id"`
	Body                string `json:"body"`
	AssignThread        bool   `json:"assign_thread"`
}

func (f *delegateTaskInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Body, rule.Required),
	)
}

func DelegateTask(r *web.Request) *web.Response {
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
	form, err := r.Validate[delegateTaskInput]()
	if err != nil {
		return web.Fail(err)
	}
	if form.RecipientIdentityID <= 0 && strings.TrimSpace(form.RecipientHandle) == "" {
		return web.Invalid("recipient_handle", "recipient_handle or recipient_identity_id is required")
	}

	res, err := board.Delegate(r, board.DelegateInput{
		ThreadID:            thread.ID,
		SenderIdentityID:    actor.ID,
		RecipientIdentityID: form.RecipientIdentityID,
		RecipientHandle:     form.RecipientHandle,
		ProjectID:           form.ProjectID,
		ProjectSlug:         form.ProjectSlug,
		Body:                form.Body,
		AssignThread:        form.AssignThread,
	})
	if err != nil {
		switch {
		case errors.Is(err, board.ErrRecipientForbidden):
			return web.Abort(http.StatusForbidden)
		case errors.Is(err, board.ErrCannotDelegateSelf):
			return web.Invalid("recipient_handle", err.Error())
		case db.IsNotFound(err):
			return web.Invalid("recipient_handle", "recipient or project not found")
		default:
			return web.Fail(err)
		}
	}
	return web.Created(res)
}

type claimSingleInboxInput struct {
	LeaseSeconds int    `json:"lease_seconds"`
	ClaimedBy    string `json:"claimed_by"`
}

func ClaimInboxItem(r *web.Request) *web.Response {
	actor := r.User[models.Identity]()
	itemID, err := r.PathInt("item")
	if err != nil {
		return web.Fail(err)
	}
	var form claimSingleInboxInput
	_ = r.BindInto(&form)

	entry, err := board.ClaimInboxItem(r, actor.ID, itemID, form.LeaseSeconds, form.ClaimedBy)
	if err != nil {
		if errors.Is(err, board.ErrInboxAlreadyClaimed) {
			res := web.JSON(map[string]any{"error": err.Error()})
			res.Status = http.StatusConflict
			return res
		}
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"item": entry})
}

func parseProjectRefs(single string, csv string, header string) []string {
	var out []string
	appendPart := func(raw string) {
		for _, part := range strings.Split(raw, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				out = append(out, trimmed)
			}
		}
	}
	appendPart(single)
	appendPart(csv)
	appendPart(header)
	return out
}
