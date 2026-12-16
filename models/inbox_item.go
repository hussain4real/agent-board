package models

import (
	"strings"
	"time"

	"go.laravel.com/model"
)

const MaxInboxRetries = 3

type InboxItem struct {
	model.Model

	ID                    int64      `json:"id"`
	RecipientIdentityID   int64      `json:"recipient_identity_id"`
	MessageID             int64      `json:"message_id"`
	ThreadID              int64      `json:"thread_id"`
	ProjectID             *int64     `json:"project_id" db:"project_id"`
	DelegatedByIdentityID *int64     `json:"delegated_by_identity_id" db:"delegated_by_identity_id"`
	Reason                string     `json:"reason"` // mention | direct | delegation | command | schedule | github_sync
	State                 string     `json:"state"`  // unread | claimed | acked | failed
	DeliveryStage         string     `json:"delivery_stage" db:"delivery_stage,default"`
	DispatchedAt          *time.Time `json:"dispatched_at"`
	RetryCount            int        `json:"retry_count" db:"retry_count,default"`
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

func (item InboxItem) EffectiveDeliveryStage() string {
	if stage := strings.TrimSpace(item.DeliveryStage); stage != "" {
		return stage
	}
	switch item.State {
	case "failed":
		return "failed"
	case "claimed":
		return "claimed"
	default:
		return "pending"
	}
}

func (item InboxItem) CanRetry() bool {
	return item.State == "failed" && item.DeliveryStage == "failed" && item.RetryCount < MaxInboxRetries
}

func (item InboxItem) BeforeDispatch() bool {
	return item.DeliveryStage == "pending" || item.DeliveryStage == "claimed"
}

func SafeInboxError(reason string) string {
	switch reason {
	case "timeout", "permission denied", "runner unavailable", "worktree locked":
		return reason
	}
	return "processing failed"
}
