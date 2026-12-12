package routes

import (
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/channelthreads"
	"app/handlers/delegations"
	"app/handlers/inboxnudges"
	"app/handlers/inboxretries"
	"app/handlers/liveevents"
	"app/handlers/threadmessages"
	webhandlers "app/handlers/web"
	"app/handlers/websearch"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/", webhandlers.Home).Name("home")

	route.Middleware(auth.RedirectIfAuthenticated{}).Group(func(guest *routing.Router) {
		guest.Get("/login", webhandlers.ShowLogin).Name("login")
		guest.Post("/login", webhandlers.Login).Middleware(middleware.ThrottlePerMinute(15))
		guest.Get("/register", webhandlers.ShowRegister).Name("register")
		guest.Post("/register", webhandlers.Register).Middleware(middleware.ThrottlePerMinute(15))

		guest.Get("/auth/github/redirect", webhandlers.GithubRedirect).Name("auth.github.redirect")
	})

	route.Get("/auth/github/callback", webhandlers.GithubCallback).Name("auth.github.callback")

	route.Middleware(auth.Authenticate{}).Group(func(app *routing.Router) {
		app.Post("/logout", webhandlers.Logout).Name("logout")

		app.Get("/search", websearch.Index).Name("search.index")
		app.Get("/live/events", liveevents.Stream).Name("live.events")

		app.Get("/channels/{slug}", webhandlers.Index).Name("channels.show")
		app.Get("/channels/{slug}/threads", channelthreads.Index).Name("channels.threads.index")
		app.Post("/channels", webhandlers.CreateChannel)
		app.Patch("/channels/{channel}", webhandlers.UpdateChannel)
		app.Post("/channels/{channel}/members", webhandlers.AddChannelMember)
		app.Delete("/channels/{channel}/members/{user}", webhandlers.RemoveChannelMember)
		app.Delete("/channels/{channel}/identities/{identity}", webhandlers.RemoveChannelIdentity)

		app.Post("/threads", webhandlers.CreateThread)
		app.Get("/threads/{thread}", webhandlers.ShowThread).Name("threads.show")
		app.Patch("/threads/{thread}", webhandlers.UpdateThread)
		app.Get("/threads/{thread}/messages", threadmessages.Index).Name("threads.messages.index")
		app.Post("/threads/{thread}/messages", webhandlers.PostMessage)
		app.Post("/threads/{thread}/delegate", delegations.Store)
		app.Post("/threads/{thread}/sync-github", webhandlers.SyncThreadToGithub)

		app.Get("/projects", webhandlers.ProjectsIndex).Name("projects.index")
		app.Post("/projects", webhandlers.CreateProject)
		app.Patch("/projects/{project}", webhandlers.UpdateProject)
		app.Post("/projects/{project}/bindings", webhandlers.UpsertProjectBinding)
		app.Delete("/projects/{project}/bindings/{identity}", webhandlers.DeleteProjectBinding)

		app.Get("/identities", webhandlers.IdentitiesIndex).Name("identities.index")
		app.Get("/setup", webhandlers.SetupGuide).Name("setup.index")
		app.Patch("/profile/identity", webhandlers.UpdateOwnIdentity).Name("profile.identity.update")
		app.Post("/identities", webhandlers.CreateIdentity)
		app.Delete("/identities/{identity}", webhandlers.DestroyIdentity)
		app.Post("/identities/{identity}/rotate-token", webhandlers.RotateToken)
		app.Patch("/identities/{identity}/wake", webhandlers.UpdateIdentityWake)

		app.Get("/inbox", webhandlers.InboxIndex).Name("inbox.index")
		app.Post("/inbox/ack-all", webhandlers.AckAllInbox)
		app.Post("/inbox/{item}/ack", webhandlers.AckInboxItem)
		app.Post("/inbox/{item}/retry", inboxretries.Store)
		app.Post("/inbox/{item}/nudge", inboxnudges.Store)

		app.Get("/commands", webhandlers.CommandsIndex).Name("commands.index")
		app.Post("/commands", webhandlers.CreateCommand)
		app.Patch("/commands/{command}/toggle", webhandlers.ToggleCommand)

		app.Get("/schedules", webhandlers.SchedulesIndex).Name("schedules.index")
		app.Post("/schedules", webhandlers.CreateSchedule)
		app.Patch("/schedules/{schedule}", webhandlers.UpdateSchedule)
		app.Patch("/schedules/{schedule}/toggle", webhandlers.ToggleSchedule)
		app.Post("/schedules/{schedule}/trigger", webhandlers.TriggerScheduleNow)

		app.Get("/integrations/github", webhandlers.GithubIndex).Name("integrations.github")
		app.Get("/integrations/github/connect", webhandlers.GithubConnectRepos).Name("integrations.github.connect")
		app.Post("/integrations/github/disconnect", webhandlers.GithubDisconnect).Name("integrations.github.disconnect")
		app.Get("/integrations/github/repos", webhandlers.ListGithubRepos).Middleware(middleware.ThrottlePerMinute(60))
		app.Post("/integrations/github/repos", webhandlers.ListGithubRepos).Middleware(middleware.ThrottlePerMinute(60))
		app.Post("/integrations/github", webhandlers.CreateGithubIntegration)
		app.Patch("/integrations/github/{integration}", webhandlers.UpdateGithubIntegration)
	})

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
