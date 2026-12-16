package bootstrap

import (
	"context"
	"os"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/inertia"
	"go.laravel.com/middleware"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/commands"
	"app/database/migrations"
	"app/database/schema"
	"app/database/seeders"
	"app/jobs"
	"app/listeners"
	"app/models"
	"app/resources"
	"app/routes"
	"app/services"
	"app/services/board"
)

func Options() laravel.Options {
	return laravel.Options{
		Routes: laravel.Routes{
			Web:      routes.Web,
			API:      routes.API,
			Bare:     routes.Bare,
			Channels: routes.Channels,
			Health:   "/up",
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			if rawProxies := strings.TrimSpace(os.Getenv("TRUSTED_PROXIES")); rawProxies != "" {
				var proxies []string
				for _, p := range strings.Split(rawProxies, ",") {
					if trimmed := strings.TrimSpace(p); trimmed != "" {
						proxies = append(proxies, trimmed)
					}
				}
				if len(proxies) > 0 {
					m.Proxies = proxies
				}
			} else if strings.EqualFold(string(cfg.App.Env), "production") {
				m.Proxies = []string{"*"}
			}

			// MCP uses an explicit empty handle to unassign a thread.
			m.Replace(middleware.ConvertEmptyStrings{Except: []string{"params.arguments.assignee_handle"}})

			m.Web.Append(auth.Session[models.User]{})
			m.Web.Append(web.MiddlewareFunc(touchHumanPresence))

			m.Web.Append(inertia.Middleware{
				Share:     share,
				ErrorPage: "Error",
			})
		},
		Views: resources.Views,

		Drivers:    []db.Driver{postgres.Driver},
		Migrations: migrations.All,
		Schema:     schema.Dumps,
		Seeders:    seeders.All,

		Commands:  commands.All,
		Schedule:  commands.Schedule,
		Listeners: listeners.All,
		Jobs:      jobs.All,

		Services: laravel.BuildServices(services.New),
	}
}

const humanPresenceRefreshInterval = 30 * time.Second

func refreshHumanIdentityPresence(ctx context.Context, identity *models.Identity, now time.Time) {
	if identity == nil || identity.Kind != "human" || identity.IsArchived {
		return
	}
	stale := identity.LastSeenAt == nil || now.Sub(*identity.LastSeenAt) >= humanPresenceRefreshInterval || now.Before(*identity.LastSeenAt)
	if identity.Status != "online" || stale {
		if err := model.Update(ctx, identity, db.Values{
			"status":       "online",
			"last_seen_at": now,
		}); err == nil {
			identity.Status = "online"
			seenAt := now
			identity.LastSeenAt = &seenAt
		}
	}
}

func touchHumanPresence(r *web.Request, next web.Next) *web.Response {
	if r.URL.Path != "/logout" {
		if user := models.CurrentUser(r); user != nil {
			if identity, err := model.Query[models.Identity]().WhereEq("user_id", user.ID).First(r); err == nil {
				refreshHumanIdentityPresence(r, &identity, date.Now(r).UTC())
			}
		}
	}
	return next(r)
}

func share(r *web.Request) (inertia.Props, error) {
	svcs := services.From(r)
	oauthEnabled := svcs != nil && svcs.Auth.GithubOAuthEnabled

	props := inertia.Props{
		"name":   config.From(r).App.Name,
		"status": r.Session().Get("status"),
	}

	user := models.CurrentUser(r)
	if user == nil {
		props["auth"] = map[string]any{"user": nil, "identity": nil}
		props["github"] = map[string]any{
			"oauthEnabled": oauthEnabled,
			"connected":    false,
			"username":     nil,
		}
		props["sidebar"] = map[string]any{
			"channels":     []models.Channel{},
			"projects":     []models.Project{},
			"identities":   []models.Identity{},
			"unreadCounts": map[int64]int{},
		}
		return props, nil
	}

	freshUser := user
	if loaded, loadErr := model.Find[models.User](r, user.ID); loadErr == nil {
		freshUser = &loaded
	}

	identity, err := models.EnsureHumanIdentity(r, freshUser)
	if err != nil {
		return nil, err
	}
	now := date.Now(r).UTC()
	if r.URL.Path != "/logout" {
		refreshHumanIdentityPresence(r, &identity, now)
	}
	identity.Status = board.EffectiveIdentityStatus(r, &identity, now)

	props["auth"] = map[string]any{
		"user":     freshUser,
		"identity": identity,
	}
	props["github"] = map[string]any{
		"oauthEnabled": oauthEnabled,
		"connected":    freshUser.HasGithubRepoAccess(),
		"username":     freshUser.GithubUsername,
	}
	userID := freshUser.ID
	props["sidebar"] = inertia.Lazy(func(ctx context.Context) (map[string]any, error) {
		channels, err := models.VisibleChannels(ctx, &userID)
		if err != nil {
			return nil, err
		}
		visibleChannelIDs := make([]int64, 0, len(channels))
		for _, ch := range channels {
			visibleChannelIDs = append(visibleChannelIDs, ch.ID)
		}

		projects, err := model.Query[models.Project]().
			WhereEq("is_archived", false).
			OrderBy("slug").
			Get(ctx)
		if err != nil {
			return nil, err
		}

		identities, err := model.Query[models.Identity]().
			WhereEq("is_archived", false).
			OrderBy("kind").
			OrderBy("handle").
			Get(ctx)
		if err != nil {
			return nil, err
		}
		board.ApplyIdentityPresence(ctx, identities, date.Now(ctx).UTC())

		unreadCounts := make(map[int64]int)
		if len(visibleChannelIDs) > 0 {
			type unreadCountRow struct {
				RecipientIdentityID int64 `db:"recipient_identity_id"`
				UnreadCount         int   `db:"unread_count"`
			}
			rows, countErr := db.Table("inbox_items").
				Join("threads", "threads.id", "=", "inbox_items.thread_id").
				Select("inbox_items.recipient_identity_id").
				SelectRaw("count(*) as unread_count").
				WhereEq("inbox_items.state", "unread").
				WhereIn("threads.channel_id", visibleChannelIDs).
				GroupBy("inbox_items.recipient_identity_id").
				Get[unreadCountRow](ctx)
			if countErr == nil {
				for _, row := range rows {
					unreadCounts[row.RecipientIdentityID] = row.UnreadCount
				}
			}
		}

		return map[string]any{
			"channels":     channels,
			"projects":     projects,
			"identities":   identities,
			"unreadCounts": unreadCounts,
		}, nil
	})
	return props, nil
}
