package models

import "time"

type Message struct {
	ID               int64     `json:"id"`
	ThreadID         int64     `json:"thread_id"`
	SenderIdentityID int64     `json:"sender_identity_id"`
	Kind             string    `json:"kind"` // message | command | command_result | schedule | github_sync | system
	Body             string    `json:"body"`
	MentionsJSON     string    `json:"mentions_json"`
	MetadataJSON     string    `json:"metadata_json"`
	GithubCommentID  *int64    `json:"github_comment_id" db:"github_comment_id"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`

	Thread *Thread   `json:"thread,omitzero" model:"belongs_to"`
	Sender *Identity `json:"sender,omitzero" model:"belongs_to,foreign_key=sender_identity_id"`
}

func (Message) TableName() string {
	return "messages"
}
