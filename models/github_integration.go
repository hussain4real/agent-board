package models

import "time"

type GithubIntegration struct {
	ID               int64     `json:"id"`
	Repo             string    `json:"repo"`
	DefaultChannelID int64     `json:"default_channel_id"`
	WebhookSecret    *string   `json:"-"`
	SyncIssues       bool      `json:"sync_issues"`
	SyncComments     bool      `json:"sync_comments"`
	PushHandoffsOnly bool      `json:"push_handoffs_only"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`

	DefaultChannel *Channel `json:"default_channel,omitzero" model:"belongs_to,foreign_key=default_channel_id"`
}

func (GithubIntegration) TableName() string {
	return "github_integrations"
}
