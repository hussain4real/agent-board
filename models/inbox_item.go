package models

import "time"

type InboxItem struct {
	ID                    int64      `json:"id"`
	RecipientIdentityID   int64      `json:"recipient_identity_id"`
	MessageID             int64      `json:"message_id"`
	ThreadID              int64      `json:"thread_id"`
	ProjectID             *int64     `json:"project_id" db:"project_id"`
	DelegatedByIdentityID *int64     `json:"delegated_by_identity_id" db:"delegated_by_identity_id"`
	Reason                string     `json:"reason"` // mention | direct | delegation | command | schedule | github_sync
	State                 string     `json:"state"`  // unread | claimed | acked | failed
	ClaimedBy             *string    `json:"claimed_by"`
	ClaimedAt             *time.Time `json:"claimed_at"`
	LeaseExpiresAt        *time.Time `json:"lease_expires_at"`
	AckedAt               *time.Time `json:"acked_at"`
	LastError             *string    `json:"last_error"`
	CreatedAt             time.Time  `json:"created_at"`
	UpdatedAt             time.Time  `json:"updated_at"`

	Recipient   *Identity `json:"recipient,omitzero" model:"belongs_to,foreign_key=recipient_identity_id"`
	DelegatedBy *Identity `json:"delegated_by,omitzero" model:"belongs_to,foreign_key=delegated_by_identity_id"`
	Message     *Message  `json:"message,omitzero" model:"belongs_to"`
	Thread      *Thread   `json:"thread,omitzero" model:"belongs_to"`
	Project     *Project  `json:"project,omitzero" model:"belongs_to,foreign_key=project_id"`
}

func (InboxItem) TableName() string {
	return "inbox_items"
}
