package models

import "time"

type Channel struct {
	ID          int64     `json:"id"`
	Slug        string    `json:"slug"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	GithubRepo  *string   `json:"github_repo" db:"github_repo"`
	IsArchived  bool      `json:"is_archived"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`

	Threads []Thread `json:"threads,omitzero" model:"has_many"`
}

func (Channel) TableName() string {
	return "channels"
}
