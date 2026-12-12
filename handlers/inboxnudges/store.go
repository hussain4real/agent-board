package inboxnudges

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
	"app/services/board"
)

type storeNudgeForm struct {
	Note     string `json:"note"`
	ReturnTo string `json:"return_to"`
}

func (f *storeNudgeForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Note, rule.Max(500)),
	)
}

func safeNudgeReturnRedirect(raw string, threadID int64) string {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "//") && !strings.ContainsAny(trimmed, "\r\n") {
		if strings.HasPrefix(trimmed, "/inbox") ||
			strings.HasPrefix(trimmed, "/threads/") ||
			strings.HasPrefix(trimmed, "/channels/") {
			return trimmed
		}
	}
	if threadID > 0 {
		return fmt.Sprintf("/threads/%d", threadID)
	}
	return "/inbox"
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

	item, err := model.FromRoute[models.InboxItem](r, "item")
	if err != nil {
		return web.Fail(err)
	}
	thread, err := model.Find[models.Thread](r, item.ThreadID)
	if err != nil {
		return web.Fail(err)
	}
	allowed, err := models.CanUserAccessChannelID(r, thread.ChannelID, &user.ID)
	if err != nil {
		return web.Fail(err)
	}
	if !allowed {
		return web.Abort(http.StatusForbidden)
	}

	form, err := r.Validate[storeNudgeForm]()
	if err != nil {
		return web.Fail(err)
	}
	redirectTo := safeNudgeReturnRedirect(form.ReturnTo, item.ThreadID)

	handle := fmt.Sprintf("#%d", item.RecipientIdentityID)
	if recipient, rErr := model.Find[models.Identity](r, item.RecipientIdentityID); rErr == nil && strings.TrimSpace(recipient.Handle) != "" {
		handle = recipient.Handle
	}

	_, err = board.NudgeInboxItem(r, board.NudgeInput{
		ActorIdentityID: actor.ID,
		InboxItemID:     item.ID,
		Note:            strings.TrimSpace(form.Note),
	})
	if err != nil {
		switch {
		case errors.Is(err, board.ErrInboxAlreadyReplied):
			inertia.Flash(r, "error", fmt.Sprintf("@%s has already replied to this request", handle))
			return web.Redirect(redirectTo)
		case errors.Is(err, board.ErrNudgeCooldown):
			inertia.Flash(r, "error", fmt.Sprintf("@%s was nudged recently — wait 60s before nudging again", handle))
			return web.Redirect(redirectTo)
		case errors.Is(err, board.ErrInboxNotNudgeable):
			inertia.Flash(r, "error", fmt.Sprintf("Cannot nudge @%s for this inbox item", handle))
			return web.Redirect(redirectTo)
		default:
			return web.Fail(err)
		}
	}

	inertia.Flash(r, "success", fmt.Sprintf("Nudged @%s", handle))
	return web.Redirect(redirectTo)
}
