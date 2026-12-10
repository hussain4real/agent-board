package services

import (
	"context"
	"net/http"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/services/githubclient"
	"app/services/inboxhub"
)

type Services struct {
	Github               *githubclient.Client
	Webhook              *http.Client
	InboxHub             *inboxhub.Hub
	Auth                 AuthPolicy
	AllowPrivateWebhooks bool
}

func New(env *config.Env, app *laravel.App) Services {
	baseURL := strings.TrimRight(env.String("GITHUB_API_URL", githubclient.DefaultAPIBaseURL), "/")
	if baseURL == "" {
		baseURL = githubclient.DefaultAPIBaseURL
	}
	allowPrivateWebhooks := strings.EqualFold(env.String("APP_ENV", ""), "testing") &&
		!strings.EqualFold(env.String("BOARD_ALLOW_PRIVATE_WEBHOOKS", ""), "false")
	return Services{
		Github: &githubclient.Client{
			BaseURL:       baseURL,
			Token:         strings.TrimSpace(env.String("GITHUB_TOKEN", "")),
			WebhookSecret: strings.TrimSpace(env.String("GITHUB_WEBHOOK_SECRET", "")),
			HTTP:          &http.Client{Timeout: 15 * time.Second},
		},
		Webhook:              &http.Client{Timeout: 15 * time.Second},
		InboxHub:             inboxhub.New(),
		Auth:                 ParseAuthPolicy(env),
		AllowPrivateWebhooks: allowPrivateWebhooks,
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
