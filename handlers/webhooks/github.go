package webhooks

import (
	"io"
	"net/http"

	"go.laravel.com/web"

	"app/services"
	"app/services/githubclient"
	"app/services/githubsync"
)

func Github(r *web.Request) *web.Response {
	body, err := io.ReadAll(io.LimitReader(r.Body, 5<<20))
	if err != nil {
		return web.Fail(web.Errorf(http.StatusBadRequest, "failed to read webhook body"))
	}

	globalSecret := ""
	if svcs := services.From(r); svcs != nil && svcs.Github != nil {
		globalSecret = svcs.Github.WebhookSecret
	}
	secret := githubsync.ResolveWebhookSecret(r, body, globalSecret)
	sig := r.Header.Get("X-Hub-Signature-256")
	if !githubclient.VerifyWebhookSignature(secret, body, sig) {
		res := web.JSON(map[string]any{"error": "invalid webhook signature"})
		res.Status = http.StatusUnauthorized
		return res
	}

	eventName := r.Header.Get("X-GitHub-Event")
	if eventName == "" {
		res := web.JSON(map[string]any{"error": "missing X-GitHub-Event header"})
		res.Status = http.StatusBadRequest
		return res
	}

	deliveryID := r.Header.Get("X-GitHub-Delivery")
	result, err := githubsync.HandleWebhookDelivery(r, eventName, deliveryID, body)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(result)
}
