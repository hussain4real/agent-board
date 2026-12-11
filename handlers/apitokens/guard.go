package apitokens

import (
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
)

// Identity authenticates API and MCP requests using an Authorization: Bearer <token> header.
func Identity(r *web.Request) (*models.Identity, error) {
	token := r.BearerToken()
	if token == "" {
		return nil, nil
	}

	hash := models.HashAPIToken(token)
	identity, err := model.Query[models.Identity]().
		WhereEq("token_hash", hash).
		WhereEq("is_archived", false).
		First(r)
	found, err := auth.Found(&identity, err)
	if err != nil || found == nil {
		return found, err
	}

	now := time.Now().UTC()
	if found.Status != "online" || found.LastSeenAt == nil || now.Sub(*found.LastSeenAt) > 30*time.Second {
		_ = model.Update(r, found, db.Values{
			"status":       "online",
			"last_seen_at": now,
		})
		found.Status = "online"
		found.LastSeenAt = &now
	}

	return found, nil
}
