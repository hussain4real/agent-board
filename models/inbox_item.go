package models

import "time"

type InboxItem struct {
	ID                  int64      `json:"id"`
	RecipientIdentityID int64      `json:"recipient_identity_id"`
	MessageID           int64      `json:"message_id"`
	ThreadID            int64      `json:"thread_id"`
	Reason              string     `json:"reason"` // mention | direct | command | schedule | github_sync
	State               string     `json:"state"`  // unread | claimed | acked | failed
	ClaimedBy           *string    `json:"claimed_by"`
	ClaimedAt           *time.Time `json:"claimed_at"`
	LeaseExpiresAt      *time.Time `json:"lease_expires_at"`
	AckedAt             *time.Time `json:"acked_at"`
	LastError           *string    `json:"last_error"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`

	Recipient *Identity `json:"recipient,omitzero" model:"belongs_to,foreign_key=recipient_identity_id"`
	Message   *Message  `json:"message,omitzero" model:"belongs_to"`
	Thread    *Thread   `json:"thread,omitzero" model:"belongs_to"`
}

func (InboxItem) TableName() string {
	return "inbox_items"
}
