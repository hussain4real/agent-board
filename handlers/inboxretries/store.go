package inboxretries

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/services/board"
)

func safeDeliveryReturnRedirect(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "//") || strings.ContainsAny(trimmed, "\r\n") {
		return "/inbox"
	}
	if strings.HasPrefix(trimmed, "/inbox") ||
		strings.HasPrefix(trimmed, "/threads/") ||
		strings.HasPrefix(trimmed, "/channels/") {
		return trimmed
	}
	return "/inbox"
}

func retryConflictMessage(item models.InboxItem, handle string, replied bool) string {
	stage := item.EffectiveDeliveryStage()
	switch {
	case replied:
		return fmt.Sprintf("Cannot retry @%s because a reply already exists", handle)
	case item.State == "failed" && stage == "failed" && item.RetryCount >= models.MaxInboxRetries:
		return fmt.Sprintf("Retry limit reached (%d/%d) for @%s", item.RetryCount, models.MaxInboxRetries, handle)
	case stage == "queued" || stage == "dispatching" || stage == "uncertain":
		return fmt.Sprintf("Cannot retry @%s while delivery stage is %s — check status instead", handle, stage)
	default:
		return fmt.Sprintf("Inbox item for @%s cannot be retried in its current state (%s / %s)", handle, item.State, stage)
	}
}

func Store(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if user == nil {
		return web.Abort(http.StatusUnauthorized)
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
	recipient, err := model.Find[models.Identity](r, item.RecipientIdentityID)
	if err != nil {
		return web.Fail(err)
	}
	if !recipient.CanManageToken(user) {
		return web.Abort(http.StatusForbidden)
	}
	if recipient.IsArchived {
		return web.Abort(http.StatusNotFound)
	}

	type retryItemForm struct {
		ReturnTo string `json:"return_to"`
	}
	form, _ := r.Bind[retryItemForm]()
	redirectTo := safeDeliveryReturnRedirect(form.ReturnTo)

	updated, err := board.RetryInbox(r, item.RecipientIdentityID, item.ID)
	if err != nil {
		if errors.Is(err, board.ErrInboxNotRetryable) {
			replied, _ := model.Query[models.Message]().
				WhereEq("thread_id", item.ThreadID).
				WhereEq("sender_identity_id", item.RecipientIdentityID).
				WhereEq("reply_to_message_id", item.MessageID).
				Exists(r)
			inertia.Flash(r, "error", retryConflictMessage(item, recipient.Handle, replied))
			return web.Redirect(redirectTo)
		}
		return web.Fail(err)
	}

	inertia.Flash(r, "success", fmt.Sprintf("Requeued @%s inbox item (retry %d/%d)", recipient.Handle, updated.RetryCount, models.MaxInboxRetries))
	return web.Redirect(redirectTo)
}
