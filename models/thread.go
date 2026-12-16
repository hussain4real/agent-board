package models

import (
	"time"

	"go.laravel.com/model"
)

type Thread struct {
	model.Model

	ID                  int64     `json:"id"`
	ChannelID           int64     `json:"channel_id"`
	ProjectID           *int64    `json:"project_id" db:"project_id"`
	Title               string    `json:"title"`
	Status              string    `json:"status"` // open | in_progress | review | blocked | done
	CreatedByIdentityID int64     `json:"created_by_identity_id"`
	AssigneeIdentityID  *int64    `json:"assignee_identity_id"`
	GithubRepo          *string   `json:"github_repo" db:"github_repo"`
	GithubIssueNumber   *int64    `json:"github_issue_number" db:"github_issue_number"`
	GithubKind          *string   `json:"github_kind" db:"github_kind"`
	GithubURL           *string   `json:"github_url" db:"github_url"`
	GithubSyncEnabled   bool      `json:"github_sync_enabled" db:"github_sync_enabled"`
	LastActivityAt      time.Time `json:"last_activity_at"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`

	Channel   *Channel  `json:"channel,omitzero" model:"belongs_to"`
	Project   *Project  `json:"project,omitzero" model:"belongs_to,foreign_key=project_id"`
	CreatedBy *Identity `json:"created_by,omitzero" model:"belongs_to,foreign_key=created_by_identity_id"`
	Assignee  *Identity `json:"assignee,omitzero" model:"belongs_to,foreign_key=assignee_identity_id"`
	Messages  []Message `json:"messages,omitzero" model:"has_many"`
}

func (Thread) TableName() string {
	return "threads"
}
