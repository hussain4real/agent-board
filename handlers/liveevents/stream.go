package liveevents

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/services"
	"app/services/inboxhub"
	"app/services/livehub"
)

func parsePositiveInt64(raw string) (int64, bool, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, false, nil
	}
	v, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil || v <= 0 {
		return 0, true, fmt.Errorf("invalid id")
	}
	return v, true, nil
}

func parseIdentityIDs(values []string) ([]int64, error) {
	seen := make(map[int64]bool)
	ids := make([]int64, 0)
	for _, raw := range values {
		for _, part := range strings.Split(raw, ",") {
			trimmed := strings.TrimSpace(part)
			if trimmed == "" {
				continue
			}
			id, err := strconv.ParseInt(trimmed, 10, 64)
			if err != nil || id <= 0 {
				return nil, fmt.Errorf("invalid identity_id")
			}
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	return ids, nil
}

func Stream(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if user == nil || user.ID <= 0 {
		return web.Abort(http.StatusUnauthorized)
	}
	userID := user.ID

	channelID, _, err := parsePositiveInt64(r.URL.Query().Get("channel_id"))
	if err != nil {
		return web.Abort(http.StatusBadRequest)
	}
	threadID, _, err := parsePositiveInt64(r.URL.Query().Get("thread_id"))
	if err != nil {
		return web.Abort(http.StatusBadRequest)
	}
	identityIDs, err := parseIdentityIDs(r.URL.Query()["identity_ids"])
	if err != nil {
		return web.Abort(http.StatusBadRequest)
	}

	if channelID > 0 {
		allowed, accessErr := models.CanUserAccessChannelID(r, channelID, &userID)
		if accessErr != nil {
			if db.IsNotFound(accessErr) {
				return web.Abort(http.StatusNotFound)
			}
			return web.Fail(accessErr)
		}
		if !allowed {
			return web.Abort(http.StatusForbidden)
		}
	}

	if threadID > 0 {
		thread, findErr := model.Find[models.Thread](r, threadID)
		if findErr != nil {
			if db.IsNotFound(findErr) {
				return web.Abort(http.StatusNotFound)
			}
			return web.Fail(findErr)
		}
		if channelID > 0 && thread.ChannelID != channelID {
			return web.Abort(http.StatusBadRequest)
		}
		allowed, accessErr := models.CanUserAccessChannelID(r, thread.ChannelID, &userID)
		if accessErr != nil {
			return web.Fail(accessErr)
		}
		if !allowed {
			return web.Abort(http.StatusForbidden)
		}
	}

	identitySet := make(map[int64]bool, len(identityIDs))
	for _, identID := range identityIDs {
		ident, findErr := model.Find[models.Identity](r, identID)
		if findErr != nil {
			if db.IsNotFound(findErr) {
				return web.Abort(http.StatusNotFound)
			}
			return web.Fail(findErr)
		}
		if ident.IsArchived || !ident.CanManageToken(user) {
			return web.Abort(http.StatusForbidden)
		}
		identitySet[identID] = true
	}

	if channelID == 0 && threadID == 0 && len(identityIDs) == 0 {
		if human, hErr := models.EnsureHumanIdentity(r, user); hErr == nil && human.ID > 0 {
			identityIDs = []int64{human.ID}
			identitySet[human.ID] = true
		}
	}

	svcs := services.From(r)
	if svcs == nil || svcs.LiveHub == nil {
		return web.Abort(http.StatusServiceUnavailable)
	}

	subCh, unsubscribe := svcs.LiveHub.Subscribe(livehub.Filter{
		ChannelID:   channelID,
		ThreadID:    threadID,
		IdentityIDs: identityIDs,
	})

	res := web.Stream(func(w io.Writer) error {
		defer unsubscribe()

		if _, err := io.WriteString(w, "retry: 3000\n\nevent: ready\ndata: {}\n\n"); err != nil {
			return nil
		}

		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()

		for {
			select {
			case <-r.Done():
				return nil
			case ev, ok := <-subCh:
				if !ok {
					return nil
				}
				if !canDeliverEvent(r, user, identitySet, ev) {
					continue
				}
				payload, marshalErr := json.Marshal(ev)
				if marshalErr != nil {
					continue
				}
				eventName := strings.TrimSpace(ev.Type)
				if eventName == "" {
					eventName = "update"
				}
				if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", eventName, payload); err != nil {
					return nil
				}
			case <-ticker.C:
				if _, err := io.WriteString(w, ": keepalive\n\n"); err != nil {
					return nil
				}
			}
		}
	})
	inboxhub.SetSSEHeaders(res.Header)
	return res
}

func resolveEventChannelID(ctx context.Context, ev livehub.Event) int64 {
	if ev.ChannelID > 0 {
		return ev.ChannelID
	}
	if ev.ThreadID > 0 {
		if thread, err := model.Find[models.Thread](ctx, ev.ThreadID); err == nil && thread.ChannelID > 0 {
			return thread.ChannelID
		}
	}
	if ev.InboxID > 0 {
		if item, err := model.Find[models.InboxItem](ctx, ev.InboxID); err == nil && item.ThreadID > 0 {
			if thread, tErr := model.Find[models.Thread](ctx, item.ThreadID); tErr == nil && thread.ChannelID > 0 {
				return thread.ChannelID
			}
		}
	}
	return 0
}

func canDeliverEvent(ctx context.Context, user *models.User, subscribedIdentities map[int64]bool, ev livehub.Event) bool {
	if user == nil || user.ID <= 0 {
		return false
	}
	userID := user.ID

	if ev.Type == "inbox.updated" || ev.IdentityID > 0 {
		if ev.IdentityID <= 0 || !subscribedIdentities[ev.IdentityID] {
			return false
		}
		ident, err := model.Find[models.Identity](ctx, ev.IdentityID)
		if err != nil || ident.IsArchived || !ident.CanManageToken(user) {
			return false
		}
		evChannelID := resolveEventChannelID(ctx, ev)
		if evChannelID <= 0 {
			return false
		}
		allowed, err := models.CanUserAccessChannelID(ctx, evChannelID, &userID)
		return err == nil && allowed
	}

	evChannelID := resolveEventChannelID(ctx, ev)
	if evChannelID <= 0 {
		return false
	}
	allowed, err := models.CanUserAccessChannelID(ctx, evChannelID, &userID)
	return err == nil && allowed
}
