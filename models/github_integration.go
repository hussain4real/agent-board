package models

import (
	"strings"
	"time"
)

type GithubIntegration struct {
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

// GitHubTokenPrefix returns a non-secret display prefix (at most 11 characters) for a PAT.
func GitHubTokenPrefix(raw string) string {
	clean := strings.TrimSpace(raw)
	if len(clean) <= 11 {
		return clean
	}
	return clean[:11]
}
