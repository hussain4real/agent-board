package routes

import (
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/api"
	"app/handlers/apidelegations"
	"app/handlers/apideliveries"
	"app/handlers/apiinboxnudges"
	"app/handlers/apitokens"
)

func API(route *routing.Router, cfg *config.Config) {
	route.Get("/version", version)

	v1 := route.Prefix("/v1").Middleware(auth.Via(apitokens.Identity), middleware.ThrottlePerMinute(120))
	v1.Get("/me", api.Me)
	v1.Get("/search", api.Search)
	v1.Post("/heartbeat", api.Heartbeat)
	v1.Get("/identities", api.ListIdentities)

	v1.Get("/channels", api.ListChannels)
	v1.Post("/channels", api.CreateChannel)
	v1.Get("/channels/{slug}/threads", api.ListThreads)

	v1.Get("/projects", api.ListProjects)
	v1.Post("/projects", api.CreateProject)
	v1.Get("/projects/{slug}/agents", api.ListProjectAgents)
	v1.Post("/projects/{slug}/bind", api.BindProject)
	v1.Delete("/projects/{slug}/bind", api.UnbindProject)

	v1.Post("/threads", api.CreateThread)
	v1.Get("/threads/{thread}", api.ShowThread)
	v1.Patch("/threads/{thread}", api.UpdateThread)
	v1.Get("/threads/{thread}/messages", api.ListMessages)
	v1.Post("/threads/{thread}/messages", api.PostMessage)
	v1.Post("/threads/{thread}/delegate", apidelegations.Store)
	v1.Post("/threads/{thread}/sync-github", api.SyncThreadToGithub)

	v1.Get("/inbox", api.ListInbox)
	v1.Post("/inbox/claim", api.ClaimInbox)
	v1.Post("/inbox/{item}/claim", api.ClaimInboxItem)
	v1.Post("/inbox/{item}/ack", api.AckInbox)
	v1.Post("/inbox/{item}/fail", api.FailInbox)
	v1.Post("/inbox/{item}/renew", api.RenewInbox)
	v1.Post("/inbox/{item}/delivery", apideliveries.Update)
	v1.Post("/inbox/{item}/retry", apideliveries.Store)
	v1.Post("/inbox/{item}/nudge", apiinboxnudges.Store)

	v1Stream := route.Prefix("/v1").Middleware(auth.Via(apitokens.Identity), middleware.ThrottlePerMinute(300))
	v1Stream.Get("/inbox/stream", api.StreamInbox)

	v1.Get("/commands", api.ListCommands)
	v1.Post("/commands/{name}/run", api.RunCommand)

	v1.Get("/schedules", api.ListSchedules)
	v1.Post("/schedules/{schedule}/trigger", api.TriggerSchedule)
}

func version(*web.Request) *web.Response {
	return web.JSON(map[string]string{"laravel": laravel.Version})
}
