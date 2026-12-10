package webhandlers

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
	"app/services/board"
	"app/services/githubclient"
	"app/services/wake"
)

func ProjectsIndex(r *web.Request) *web.Response {
	projects, err := model.Query[models.Project]().
		WhereEq("is_archived", false).
		OrderBy("slug").
		With("bindings").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}
	identities, err := model.Query[models.Identity]().
		OrderBy("kind").
		OrderBy("handle").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	identByID := make(map[int64]*models.Identity, len(identities))
	for i := range identities {
		identByID[identities[i].ID] = &identities[i]
	}

	deliveryStatuses := make(map[string]string)
	for i := range projects {
		pid := projects[i].ID
		for j := range projects[i].Bindings {
			b := &projects[i].Bindings[j]
			if ident, ok := identByID[b.IdentityID]; ok {
				b.Identity = ident
				key := fmt.Sprintf("%d:%d", ident.ID, pid)
				deliveryStatuses[key] = board.ResolveDeliveryStatus(r, ident, &pid)
			}
		}
		for _, ident := range identities {
			if ident.Kind == "human" {
				continue
			}
			key := fmt.Sprintf("%d:%d", ident.ID, pid)
			if _, exists := deliveryStatuses[key]; !exists {
				deliveryStatuses[key] = board.ResolveDeliveryStatus(r, &ident, &pid)
			}
		}
	}

	return inertia.Render("Projects/Index", inertia.Props{
		"projects":         projects,
		"allIdentities":    identities,
		"deliveryStatuses": deliveryStatuses,
		"appUrl":           r.Root(),
	})
}

type createProjectForm struct {
	Name          string `json:"name"`
	Slug          string `json:"slug"`
	Description   string `json:"description"`
	GithubRepo    string `json:"github_repo"`
	DefaultBranch string `json:"default_branch"`
}

func (f *createProjectForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(100)),
		rule.Field(&f.Slug, rule.Max(60)),
		rule.Field(&f.Description, rule.Max(500)),
		rule.Field(&f.DefaultBranch, rule.Max(80)),
	)
}

func CreateProject(r *web.Request) *web.Response {
	form, err := r.Validate[createProjectForm]()
	if err != nil {
		return web.Fail(err)
	}

	var ghRepo *string
	if v := strings.TrimSpace(form.GithubRepo); v != "" {
		if _, _, err := githubclient.ValidateRepo(v); err != nil {
			return web.Invalid("github_repo", err.Error())
		}
		ghRepo = &v
	}
	var branch *string
	if v := strings.TrimSpace(form.DefaultBranch); v != "" {
		branch = &v
	}
	slugSrc := strings.TrimSpace(form.Slug)
	if slugSrc == "" {
		slugSrc = form.Name
	}

	project := models.Project{
		Slug:            models.SanitizeHandle(slugSrc),
		Name:            strings.TrimSpace(form.Name),
		Description:     strings.TrimSpace(form.Description),
		GithubRepo:      ghRepo,
		DefaultBranch:   branch,
		CreatedByUserID: currentUserID(r),
		IsArchived:      false,
	}
	if err := model.Create(r, &project); err != nil {
		if db.IsUniqueViolation(err) {
			return web.Invalid("slug", "Project slug already exists")
		}
		return web.Fail(err)
	}

	inertia.Flash(r, "success", fmt.Sprintf("Created project %s", project.Slug))
	return web.Redirect("/projects")
}

type updateProjectForm struct {
	Name          *string `json:"name"`
	Description   *string `json:"description"`
	GithubRepo    *string `json:"github_repo"`
	DefaultBranch *string `json:"default_branch"`
	IsArchived    *bool   `json:"is_archived"`
}

func UpdateProject(r *web.Request) *web.Response {
	project, err := model.FromRoute[models.Project](r, "project")
	if err != nil {
		return web.Fail(err)
	}
	var form updateProjectForm
	if err := r.BindInto(&form); err != nil {
		return web.Fail(err)
	}

	updates := db.Values{}
	if form.Name != nil && strings.TrimSpace(*form.Name) != "" {
		updates["name"] = strings.TrimSpace(*form.Name)
	}
	if form.Description != nil {
		updates["description"] = strings.TrimSpace(*form.Description)
	}
	if form.GithubRepo != nil {
		v := strings.TrimSpace(*form.GithubRepo)
		if v == "" {
			updates["github_repo"] = nil
		} else {
			if _, _, err := githubclient.ValidateRepo(v); err != nil {
				return web.Invalid("github_repo", err.Error())
			}
			updates["github_repo"] = v
		}
	}
	if form.DefaultBranch != nil {
		v := strings.TrimSpace(*form.DefaultBranch)
		if v == "" {
			updates["default_branch"] = nil
		} else {
			updates["default_branch"] = v
		}
	}
	if form.IsArchived != nil {
		updates["is_archived"] = *form.IsArchived
	}
	if len(updates) > 0 {
		if err := model.Update(r, &project, updates); err != nil {
			return web.Fail(err)
		}
	}
	inertia.Flash(r, "success", fmt.Sprintf("Updated project %s", project.Slug))
	return web.Redirect("/projects")
}

type upsertProjectBindingForm struct {
	IdentityID int64  `json:"identity_id"`
	Format     string `json:"format"` // off | claude_routine | generic
	URL        string `json:"url"`
	Token      string `json:"token"`
}

func (f *upsertProjectBindingForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.IdentityID, rule.Required, rule.Min(1)),
		rule.Field(&f.Format, rule.Required, rule.In("off", wake.FormatClaudeRoutine, wake.FormatGeneric)),
		rule.Field(&f.URL, rule.Max(2000)),
		rule.Field(&f.Token, rule.Max(4096)),
	)
}

func UpsertProjectBinding(r *web.Request) *web.Response {
	project, err := model.FromRoute[models.Project](r, "project")
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[upsertProjectBindingForm]()
	if err != nil {
		return web.Fail(err)
	}
	identity, err := model.Find[models.Identity](r, form.IdentityID)
	if err != nil {
		return web.Invalid("identity_id", "Agent identity not found")
	}
	if !identity.CanManageToken(models.CurrentUser(r)) {
		return web.Abort(http.StatusForbidden)
	}
	if identity.Kind == "human" {
		return web.Invalid("identity_id", "Only agent and workflow identities can be bound to a project wake webhook")
	}

	existing, findErr := model.Query[models.IdentityProject]().
		WhereEq("identity_id", identity.ID).
		WhereEq("project_id", project.ID).
		First(r)
	hasExisting := findErr == nil
	if findErr != nil && !db.IsNotFound(findErr) {
		return web.Fail(findErr)
	}

	if form.Format == "off" {
		if hasExisting {
			if err := model.Update(r, &existing, db.Values{
				"wake_format":          nil,
				"wake_url":             nil,
				"wake_token_encrypted": nil,
				"wake_last_error":      nil,
			}); err != nil {
				return web.Fail(err)
			}
		}
		inertia.Flash(r, "success", fmt.Sprintf("Turned off cloud wake for @%s on %s", identity.Handle, project.Slug))
		return web.Redirect("/projects")
	}

	target := strings.TrimSpace(form.URL)
	if err := wake.ValidateURL(r, form.Format, target); err != nil {
		return web.Invalid("url", err.Error())
	}

	token := strings.TrimSpace(form.Token)
	sameEndpoint := hasExisting &&
		existing.WakeFormat != nil && *existing.WakeFormat == form.Format &&
		existing.WakeURL != nil && *existing.WakeURL == target
	keepToken := token == "" && sameEndpoint &&
		existing.WakeTokenEncrypted != nil && strings.TrimSpace(*existing.WakeTokenEncrypted) != ""
	if form.Format == wake.FormatClaudeRoutine && token == "" && !keepToken {
		return web.Invalid("token", "Paste the API trigger token from the Claude routine")
	}

	var encryptedToken *string
	switch {
	case token != "":
		encrypted, err := crypt.EncryptString(r, token)
		if err != nil {
			return web.Fail(err)
		}
		encryptedToken = &encrypted
	case keepToken:
		encryptedToken = existing.WakeTokenEncrypted
	}

	if hasExisting {
		updates := db.Values{
			"wake_format":          form.Format,
			"wake_url":             target,
			"wake_token_encrypted": encryptedToken,
			"wake_last_error":      nil,
		}
		if err := model.Update(r, &existing, updates); err != nil {
			return web.Fail(err)
		}
	} else {
		f := form.Format
		u := target
		binding := models.IdentityProject{
			IdentityID:         identity.ID,
			ProjectID:          project.ID,
			Status:             "offline",
			Metadata:           "{}",
			WakeFormat:         &f,
			WakeURL:            &u,
			WakeTokenEncrypted: encryptedToken,
		}
		if err := model.Create(r, &binding); err != nil {
			return web.Fail(err)
		}
	}

	inertia.Flash(r, "success", fmt.Sprintf("Saved cloud wake for @%s on %s", identity.Handle, project.Slug))
	return web.Redirect("/projects")
}

func DeleteProjectBinding(r *web.Request) *web.Response {
	project, err := model.FromRoute[models.Project](r, "project")
	if err != nil {
		return web.Fail(err)
	}
	identityID, err := r.PathInt("identity")
	if err != nil {
		return web.Fail(err)
	}
	identity, err := model.Find[models.Identity](r, identityID)
	if err != nil {
		return web.Fail(err)
	}
	if !identity.CanManageToken(models.CurrentUser(r)) {
		return web.Abort(http.StatusForbidden)
	}
	if _, err := db.Table("identity_projects").
		WhereEq("project_id", project.ID).
		WhereEq("identity_id", identity.ID).
		Delete(r); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "success", fmt.Sprintf("Removed @%s binding from %s", identity.Handle, project.Slug))
	return web.Redirect("/projects")
}

type delegateTaskForm struct {
	RecipientIdentityID int64  `json:"recipient_identity_id"`
	RecipientHandle     string `json:"recipient_handle"`
	ProjectID           *int64 `json:"project_id"`
	ProjectSlug         string `json:"project_slug"`
	Body                string `json:"body"`
	AssignThread        bool   `json:"assign_thread"`
}

func (f *delegateTaskForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Body, rule.Required),
	)
}

func DelegateTask(r *web.Request) *web.Response {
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
	form, err := r.Validate[delegateTaskForm]()
	if err != nil {
		return web.Fail(err)
	}
	if form.RecipientIdentityID <= 0 && strings.TrimSpace(form.RecipientHandle) == "" {
		return web.Invalid("recipient_identity_id", "Select an agent to delegate to")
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
			return web.Invalid("recipient_identity_id", err.Error())
		case errors.Is(err, board.ErrCannotDelegateSelf):
			return web.Invalid("recipient_identity_id", err.Error())
		case db.IsNotFound(err):
			return web.Invalid("recipient_identity_id", "Target agent or project not found")
		default:
			return web.Fail(err)
		}
	}

	projSuffix := ""
	if res.Project != nil {
		projSuffix = fmt.Sprintf(" on %s", res.Project.Slug)
	}
	switch res.DeliveryStatus {
	case board.DeliveryHotSession:
		inertia.Flash(r, "success", fmt.Sprintf("Delegated to @%s%s (delivered to active session)", res.Recipient.Handle, projSuffix))
	case board.DeliveryLocalSpawner:
		inertia.Flash(r, "success", fmt.Sprintf("Delegated to @%s%s (routed to local bridge)", res.Recipient.Handle, projSuffix))
	case board.DeliveryCloudWake:
		inertia.Flash(r, "success", fmt.Sprintf("Delegated to @%s%s (triggering cloud wake)", res.Recipient.Handle, projSuffix))
	default:
		inertia.Flash(r, "success", fmt.Sprintf("Delegated to @%s%s — queued (no active session, local bridge, or cloud wake configured)", res.Recipient.Handle, projSuffix))
	}
	return web.Redirect(fmt.Sprintf("/threads/%d", thread.ID))
}
