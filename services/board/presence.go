package board

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services"
	"app/services/inboxhub"
)

const (
	PresenceOnlineWindow = 2 * time.Minute
	PresenceIdleWindow   = 10 * time.Minute
)

func presenceStatus(stored string, seen *time.Time, now time.Time) string {
	if stored == "offline" || seen == nil || now.Sub(*seen) > PresenceIdleWindow {
		return "offline"
	}
	if stored == "idle" || now.Sub(*seen) > PresenceOnlineWindow {
		return "idle"
	}
	return "online"
}

func hasSession(ctx context.Context, identityID int64, projectID *int64) bool {
	svcs := services.From(ctx)
	if svcs == nil || svcs.InboxHub == nil {
		return false
	}
	hub := svcs.InboxHub
	if projectID == nil {
		return hub.SubscriberCount(identityID) > 0
	}
	return hub.HasSubscriber(identityID, projectID, inboxhub.ModeSession) || hub.HasSubscriber(identityID, projectID, inboxhub.ModeSpawner)
}

func EffectiveIdentityStatus(ctx context.Context, id *models.Identity, now time.Time) string {
	if id == nil || id.IsArchived {
		return "offline"
	}
	if hasSession(ctx, id.ID, nil) {
		return "online"
	}
	return presenceStatus(id.Status, id.LastSeenAt, now)
}

func ApplyIdentityPresence(ctx context.Context, ids []models.Identity, now time.Time) {
	for i := range ids {
		ids[i].Status = EffectiveIdentityStatus(ctx, &ids[i], now)
		switch seen := ids[i].BridgeLastSeenAt; {
		case seen == nil:
			ids[i].BridgeFreshness = "unknown"
		case now.Sub(*seen) > PresenceOnlineWindow:
			ids[i].BridgeFreshness = "stale"
		default:
			ids[i].BridgeFreshness = "fresh"
		}
	}
}

func EffectiveBindingStatus(ctx context.Context, binding *models.IdentityProject, now time.Time) string {
	if binding == nil || (binding.Identity != nil && binding.Identity.IsArchived) {
		return "offline"
	}
	if hasSession(ctx, binding.IdentityID, &binding.ProjectID) {
		return "online"
	}
	return presenceStatus(binding.Status, binding.LastSeenAt, now)
}

func SubscribeInbox(ctx context.Context, identityID int64, filter inboxhub.SubscriptionFilter) (<-chan inboxhub.InboxPushEvent, func()) {
	var hub *inboxhub.Hub
	if svcs := services.From(ctx); svcs != nil {
		hub = svcs.InboxHub
	}
	events, unsubscribe := hub.SubscribeWithFilter(identityID, filter)
	return events, sync.OnceFunc(func() {
		unsubscribe()
		if hub == nil {
			return
		}
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		if err := disconnectPresence(cleanup, identityID, filter); err != nil {
			slog.Warn("Could not update disconnected agent", "identity", identityID, "error", err)
		}
	})
}

func disconnectPresence(ctx context.Context, identityID int64, filter inboxhub.SubscriptionFilter) error {
	if !hasSession(ctx, identityID, nil) {
		if _, err := db.Table("identities").WhereEq("id", identityID).Update(ctx, db.Values{"status": "offline"}); err != nil {
			return err
		}
	}
	bindings, err := model.Query[models.IdentityProject]().WhereEq("identity_id", identityID).Get(ctx)
	if err != nil {
		return err
	}
	var ids []int64
	for _, b := range bindings {
		if _, ok := filter.ProjectIDs[b.ProjectID]; len(filter.ProjectIDs) > 0 && !ok {
			continue
		}
		if !hasSession(ctx, identityID, &b.ProjectID) {
			ids = append(ids, b.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	_, err = db.Table("identity_projects").WhereIn("id", ids).Update(ctx, db.Values{"status": "offline"})
	return err
}

func SweepPresence(ctx context.Context, now time.Time) error {
	now = now.UTC()
	for _, table := range []string{"identities", "identity_projects"} {
		for _, step := range []struct {
			status string
			window time.Duration
		}{{"offline", PresenceIdleWindow}, {"idle", PresenceOnlineWindow}} {
			query := db.Table(table).Where("last_seen_at", "<", now.Add(-step.window))
			if step.status == "idle" {
				query = query.WhereEq("status", "online")
			} else {
				query = query.WhereIn("status", []string{"online", "idle"})
			}
			if _, err := query.Update(ctx, db.Values{"status": step.status}); err != nil {
				return err
			}
		}
		if _, err := db.Table(table).WhereNull("last_seen_at").WhereIn("status", []string{"online", "idle"}).Update(ctx, db.Values{"status": "offline"}); err != nil {
			return err
		}
	}
	return nil
}
