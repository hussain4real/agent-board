package routes

import (
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"

	"app/handlers/apitokens"
	"app/handlers/mcp"
	"app/handlers/webhooks"
)

func Bare(route *routing.Router, cfg *config.Config) {
	route.JSON().
		Middleware(middleware.ThrottlePerMinute(120)).
		Post("/webhooks/github", webhooks.Github)

	route.JSON().
		Middleware(auth.Via(apitokens.Identity), middleware.ThrottlePerMinute(120)).
		Post("/mcp", mcp.Handle)

	route.JSON().
		Middleware(auth.Via(apitokens.Identity), middleware.ThrottlePerMinute(300)).
		Get("/mcp", mcp.Stream)

	route.JSON().
		Middleware(auth.Via(apitokens.Identity), middleware.ThrottlePerMinute(300)).
		Delete("/mcp", mcp.CloseSession)
}
