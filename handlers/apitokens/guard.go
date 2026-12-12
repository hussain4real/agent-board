package apitokens

import (
	"net/http"
	"path"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/date"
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
	if isDoctorProbe(r) {
		return found, nil
	}

	now := date.Now(r).UTC()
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

// Checking runner health must not itself signal activity.
func isDoctorProbe(r *web.Request) bool {
	if r.Header.Get("X-Agent-Board-Probe") != "doctor" {
		return false
	}
	if r.Method == http.MethodGet {
		agents, _ := path.Match("/api/v1/projects/*/agents", r.URL.Path)
		return r.URL.Path == "/api/v1/me" || agents
	}
	if r.Method == http.MethodPost && r.URL.Path == "/mcp" {
		var rpc struct {
			Method string `json:"method"`
		}
		return r.JSONInto(&rpc) == nil && rpc.Method == "tools/list"
	}
	return false
}
