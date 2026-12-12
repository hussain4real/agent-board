package apiinboxnudges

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

type storeForm struct {
	Note string `json:"note"`
}

func (form *storeForm) Rules() validation.Rules {
	return validation.For(form, rule.Field(&form.Note, rule.Max(board.MaxNudgeNote)))
}

func Store(r *web.Request) *web.Response {
	id, err := r.PathInt("item")
	if err != nil {
		return web.Fail(err)
	}
	var form storeForm
	if r.ContentLength != 0 {
		form, err = r.Validate[storeForm]()
		if err != nil {
			return web.Fail(err)
		}
	}
	post, err := board.NudgeInboxItem(r, board.NudgeInput{ActorIdentityID: r.User[models.Identity]().ID, InboxItemID: id, Note: form.Note})
	switch {
	case err == nil:
		res := web.JSON(map[string]any{"message": post.Message})
		res.Status = http.StatusCreated
		return res
	case db.IsNotFound(err):
		return web.Abort(http.StatusNotFound)
	case errors.Is(err, board.ErrInboxNotNudgeable), errors.Is(err, board.ErrInboxAlreadyReplied), errors.Is(err, board.ErrNudgeCooldown):
		res := web.JSON(map[string]string{"error": err.Error()})
		res.Status = http.StatusConflict
		if errors.Is(err, board.ErrNudgeCooldown) {
			res.Status = http.StatusTooManyRequests
		}
		return res
	default:
		return web.Fail(err)
	}
}
