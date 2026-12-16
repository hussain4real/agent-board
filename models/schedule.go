package models

import (
	"time"

	"go.laravel.com/model"
)

type Schedule struct {
	model.Model

	ID               int64      `json:"id"`
	Name             string     `json:"name"`
	CronExpr         string     `json:"cron_expr"`
	Timezone         string     `json:"timezone"`
	ChannelID        int64      `json:"channel_id"`
	ThreadID         *int64     `json:"thread_id"`
	SenderIdentityID int64      `json:"sender_identity_id"`
	TargetIdentityID *int64     `json:"target_identity_id"`
	MessageTemplate  string     `json:"message_template"`
	IsEnabled        bool       `json:"is_enabled"`
	LastRunAt        *time.Time `json:"last_run_at"`
	NextRunAt        *time.Time `json:"next_run_at"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`

	Channel *Channel  `json:"channel,omitzero" model:"belongs_to"`
	Thread  *Thread   `json:"thread,omitzero" model:"belongs_to"`
	Sender  *Identity `json:"sender,omitzero" model:"belongs_to,foreign_key=sender_identity_id"`
	Target  *Identity `json:"target,omitzero" model:"belongs_to,foreign_key=target_identity_id"`
}

func (Schedule) TableName() string {
	return "schedules"
}
