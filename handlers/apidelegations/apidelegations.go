package apidelegations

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
)

type storeInput struct {
	RecipientHandle     string `json:"recipient_handle"`
	RecipientIdentityID int64  `json:"recipient_identity_id"`
	ProjectSlug         string `json:"project_slug"`
	ProjectID           *int64 `json:"project_id"`
	Body                string `json:"body"`
	AssignThread        bool   `json:"assign_thread"`
}

func (f *storeInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Body, rule.Required),
	)
}

func Store(r *web.Request) *web.Response {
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
	form, err := r.Validate[storeInput]()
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
