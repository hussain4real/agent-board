package services

import (
	"context"
	"net/http"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/services/githubclient"
)

type Services struct {
	Github  *githubclient.Client
	Webhook *http.Client
}

func New(env *config.Env, app *laravel.App) Services {
	return Services{
		Github:  githubclient.NewFromEnv(),
		Webhook: &http.Client{Timeout: 15 * time.Second},
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
