package apideliveries

import (
	"errors"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
	"app/services/board"
)

type deliveryInput struct {
	ClaimedBy string `json:"claimed_by"`
	Stage     string `json:"stage"`
}

func (form *deliveryInput) Rules() validation.Rules {
	return validation.For(form,
		rule.Field(&form.ClaimedBy, rule.Required),
		rule.Field(&form.Stage, rule.Required, rule.In("dispatching", "queued", "dispatched", "failed", "uncertain")),
	)
}

func Update(r *web.Request) *web.Response {
	itemID, err := r.PathInt("item")
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[deliveryInput]()
	if err != nil {
		return web.Fail(err)
	}
	return result(board.ReportDelivery(r, r.User[models.Identity]().ID, itemID, form.ClaimedBy, form.Stage))
}

func Store(r *web.Request) *web.Response {
	itemID, err := r.PathInt("item")
	if err != nil {
		return web.Fail(err)
	}
	var form struct {
		ClaimedBy string `json:"claimed_by"`
	}
	if r.ContentLength != 0 {
		if err := r.BindInto(&form); err != nil {
			return web.Fail(err)
		}
	}
	return result(board.RetryInboxAttempt(r, r.User[models.Identity]().ID, itemID, form.ClaimedBy))
}

func result(item models.InboxItem, err error) *web.Response {
	if errors.Is(err, board.ErrInboxNotRetryable) || errors.Is(err, board.ErrDeliveryConflict) {
		response := web.JSON(map[string]string{"error": err.Error()})
		response.Status = http.StatusConflict
		return response
	}
	if err != nil {
		if db.IsNotFound(err) {
			return web.Abort(http.StatusNotFound)
		}
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"inbox_item": item})
}
