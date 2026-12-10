package delegations

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
	"app/services/board"
)

type storeForm struct {
	RecipientIdentityID int64  `json:"recipient_identity_id"`
	RecipientHandle     string `json:"recipient_handle"`
	ProjectID           *int64 `json:"project_id"`
	ProjectSlug         string `json:"project_slug"`
	Body                string `json:"body"`
	AssignThread        bool   `json:"assign_thread"`
}

func (f *storeForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Body, rule.Required),
	)
}

func Store(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if user == nil {
		return web.Abort(http.StatusUnauthorized)
	}
	actor, err := models.EnsureHumanIdentity(r, user)
	if err != nil {
		return web.Fail(err)
	}
	thread, err := model.FromRoute[models.Thread](r, "thread")
	if err != nil {
		return web.Fail(err)
	}
	uid := user.ID
	allowed, err := models.CanUserAccessChannelID(r, thread.ChannelID, &uid)
	if err != nil {
		return web.Fail(err)
	}
	if !allowed {
		return web.Abort(http.StatusForbidden)
	}
	form, err := r.Validate[storeForm]()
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
