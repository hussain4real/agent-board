package models

import (
	"strings"
	"time"

	"go.laravel.com/model"
)

type GithubIntegration struct {
	model.Model

	ID                   int64     `json:"id"`
	Repo                 string    `json:"repo"`
	DefaultChannelID     int64     `json:"default_channel_id"`
	WebhookSecret        *string   `json:"-"`
	AccessTokenEncrypted *string   `json:"-"`
	AccessTokenPrefix    *string   `json:"access_token_prefix"`
	SyncIssues           bool      `json:"sync_issues"`
	SyncComments         bool      `json:"sync_comments"`
	PushHandoffsOnly     bool      `json:"push_handoffs_only"`
	CreatedAt            time.Time `json:"created_at"`
	UpdatedAt            time.Time `json:"updated_at"`

	DefaultChannel *Channel `json:"default_channel,omitzero" model:"belongs_to,foreign_key=default_channel_id"`
}

func (GithubIntegration) TableName() string {
	return "github_integrations"
}

type GithubWebhookEvent struct {
	model.Model

	ID         int64     `json:"id"`
	DedupeKey  string    `json:"dedupe_key" db:"dedupe_key"`
	DeliveryID *string   `json:"delivery_id" db:"delivery_id"`
	EventName  string    `json:"event_name" db:"event_name"`
	Repo       string    `json:"repo"`
	ThreadID   *int64    `json:"thread_id" db:"thread_id"`
	MessageID  *int64    `json:"message_id" db:"message_id"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func (GithubWebhookEvent) TableName() string {
	return "github_webhook_events"
}

// GitHubTokenPrefix returns a non-secret display prefix (at most 11 characters) for a PAT.
func GitHubTokenPrefix(raw string) string {
	clean := strings.TrimSpace(raw)
	if len(clean) <= 11 {
		return clean
	}
	return clean[:11]
}
