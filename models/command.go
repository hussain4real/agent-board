package models

import (
	"time"

	"go.laravel.com/model"
)

type Command struct {
	model.Model

	ID               int64     `json:"id"`
	Name             string    `json:"name"`
	Description      string    `json:"description"`
	HandlerType      string    `json:"handler_type"` // agent_dispatch | builtin | webhook | github_dispatch
	TargetIdentityID *int64    `json:"target_identity_id"`
	WebhookURL       *string   `json:"webhook_url"`
	WebhookSecret    *string   `json:"-"`
	GithubRepo       *string   `json:"github_repo" db:"github_repo"`
	GithubWorkflow   *string   `json:"github_workflow" db:"github_workflow"`
	PromptTemplate   string    `json:"prompt_template"`
	IsEnabled        bool      `json:"is_enabled"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`

	TargetIdentity *Identity `json:"target_identity,omitzero" model:"belongs_to,foreign_key=target_identity_id"`
}

func (Command) TableName() string {
	return "commands"
}
