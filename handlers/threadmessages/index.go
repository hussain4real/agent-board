package threadmessages

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	webhandlers "app/handlers/web"
	"app/models"
	"app/services/board"
)

type queryParams struct {
	RefreshIDs string `json:"refresh_ids"`
	BeforeID   int64  `json:"before_id"`
	AfterID    int64  `json:"after_id"`
	AroundID   int64  `json:"around_id"`
	Limit      int    `json:"limit"`
}

type responsePayload struct {
	DeliveryUpdates map[int64]deliveryUpdate             `json:"delivery_updates,omitempty"`
	Messages        []webhandlers.BoardMessage           `json:"messages"`
	Pagination      board.MessagePagination              `json:"pagination"`
	ThreadWaitingOn []webhandlers.ThreadWaitingRecipient `json:"thread_waiting_on"`
}

type deliveryUpdate struct {
	Deliveries []webhandlers.MessageRecipientDelivery `json:"deliveries"`
	WaitingOn  *webhandlers.MessageWaitingOn          `json:"waiting_on"`
}

func Index(r *web.Request) *web.Response {
	thread, err := model.FromRoute[models.Thread](r, "thread")
	if err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	var uid *int64
	if user != nil && user.ID > 0 {
		id := user.ID
		uid = &id
	}
	allowed, err := models.CanUserAccessChannelID(r, thread.ChannelID, uid)
	if err != nil {
		return web.Fail(err)
	}
	if !allowed {
		return web.Abort(http.StatusForbidden)
	}

	var q queryParams
	if err := r.QueryInto(&q); err != nil {
		return web.JSON(map[string]string{"error": "invalid pagination parameters"}).WithStatus(http.StatusBadRequest)
	}
	if q.Limit < 0 || q.BeforeID < 0 || q.AfterID < 0 || q.AroundID < 0 {
		return web.JSON(map[string]string{"error": "invalid pagination parameters"}).WithStatus(http.StatusBadRequest)
	}
	limit := q.Limit
	if limit == 0 {
		limit = 50
	} else if limit > 100 {
		limit = 100
	}

	page, err := board.ListThreadMessages(r, board.MessagePageInput{
		ThreadID: thread.ID,
		Limit:    limit,
		BeforeID: q.BeforeID,
		AfterID:  q.AfterID,
		AroundID: q.AroundID,
	})
	if err != nil {
		switch {
		case errors.Is(err, board.ErrInvalidPagination):
			return web.JSON(map[string]string{"error": err.Error()}).WithStatus(http.StatusBadRequest)
		case errors.Is(err, board.ErrMessageNotFound):
			return web.JSON(map[string]string{"error": err.Error()}).WithStatus(http.StatusNotFound)
		default:
			return web.Fail(err)
		}
	}

	now := date.Now(r).UTC()
	needsReplyHydration := false
	for i := range page.Messages {
		if page.Messages[i].Sender != nil {
			page.Messages[i].Sender.Status = board.EffectiveIdentityStatus(r, page.Messages[i].Sender, now)
		}
		if page.Messages[i].ReplyToMessageID != nil && *page.Messages[i].ReplyToMessageID > 0 && page.Messages[i].ReplyTo == nil {
			needsReplyHydration = true
		}
	}
	if needsReplyHydration {
		if err := models.HydrateMessageReplies(r, page.Messages); err != nil {
			return web.Fail(err)
		}
	}

	var actorIdentityID int64
	if user != nil {
		if humanID, idErr := models.EnsureHumanIdentity(r, user); idErr == nil {
			actorIdentityID = humanID.ID
		}
	}

	// Include already-rendered requests in the same delivery lookup without
	// reloading their bodies or changing the requested message window.
	window := page.Messages
	if q.RefreshIDs != "" {
		ids := strings.Split(q.RefreshIDs, ",")
		if len(ids) > 100 {
			return web.Abort(http.StatusBadRequest)
		}
		var refresh []int64
		for _, raw := range ids {
			id, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || id <= 0 {
				return web.Abort(http.StatusBadRequest)
			}
			refresh = append(refresh, id)
		}
		var existing []models.Message
		if err := db.Table("messages").Select("id", "sender_identity_id", "created_at").
			WhereEq("thread_id", thread.ID).WhereIn("id", refresh).GetInto(r, &existing); err != nil {
			return web.Fail(err)
		}
		window = append(window, existing...)
	}
	messages, waitingOn, err := webhandlers.BuildBoardMessages(r, thread.ID, window, user, actorIdentityID)
	if err != nil {
		return web.Fail(err)
	}

	updates := make(map[int64]deliveryUpdate)
	for _, msg := range messages[len(page.Messages):] {
		updates[msg.ID] = deliveryUpdate{Deliveries: msg.Deliveries, WaitingOn: msg.WaitingOn}
	}
	return web.JSON(responsePayload{
		Messages:        messages[:len(page.Messages)],
		DeliveryUpdates: updates,
		Pagination:      page.Pagination,
		ThreadWaitingOn: waitingOn,
	})
}
