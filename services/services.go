package services

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/services/githubclient"
	"app/services/inboxhub"
	"app/services/livehub"
)

type Services struct {
	Github               *githubclient.Client
	Webhook              *http.Client
	InboxHub             *inboxhub.Hub
	LiveHub              *livehub.Hub
	Auth                 AuthPolicy
	AllowPrivateWebhooks bool
	WakeGraceDelay       time.Duration
}

func New(env *config.Env, app *laravel.App) Services {
	baseURL := strings.TrimRight(env.String("GITHUB_API_URL", githubclient.DefaultAPIBaseURL), "/")
	if baseURL == "" {
		baseURL = githubclient.DefaultAPIBaseURL
	}
	isTesting := strings.EqualFold(env.String("APP_ENV", ""), "testing")
	allowPrivateWebhooks := isTesting &&
		!strings.EqualFold(env.String("BOARD_ALLOW_PRIVATE_WEBHOOKS", ""), "false")

	wakeGrace := 4 * time.Second
	if isTesting {
		wakeGrace = 100 * time.Millisecond
	}
	if raw := strings.TrimSpace(env.String("BOARD_WAKE_GRACE_MS", "")); raw != "" {
		if ms, err := strconv.Atoi(raw); err == nil && ms >= 0 {
			wakeGrace = time.Duration(ms) * time.Millisecond
		}
	}

	return Services{
		Github: &githubclient.Client{
			BaseURL:       baseURL,
			Token:         strings.TrimSpace(env.String("GITHUB_TOKEN", "")),
			WebhookSecret: strings.TrimSpace(env.String("GITHUB_WEBHOOK_SECRET", "")),
			HTTP:          &http.Client{Timeout: 15 * time.Second},
		},
		Webhook:              &http.Client{Timeout: 15 * time.Second},
		InboxHub:             inboxhub.New(),
		LiveHub:              livehub.New(),
		Auth:                 ParseAuthPolicy(env),
		AllowPrivateWebhooks: allowPrivateWebhooks,
		WakeGraceDelay:       wakeGrace,
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
