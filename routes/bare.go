package routes

import (
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/handlers/apitokens"
	"app/handlers/mcp"
	"app/handlers/webhooks"
)

func Bare(route *routing.Router, cfg *config.Config) {
	route.JSON().Post("/webhooks/github", webhooks.Github)

	route.JSON().
		Middleware(auth.Via(apitokens.Identity)).
		Post("/mcp", mcp.Handle)
}
