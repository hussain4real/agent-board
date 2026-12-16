package models

import (
	"time"

	"go.laravel.com/model"
)

type CommandRun struct {
	model.Model

	ID                    int64      `json:"id"`
	CommandID             int64      `json:"command_id"`
	ThreadID              int64      `json:"thread_id"`
	TriggerMessageID      *int64     `json:"trigger_message_id"`
	TriggeredByIdentityID int64      `json:"triggered_by_identity_id"`
	Args                  string     `json:"args"`
	Status                string     `json:"status"` // queued | running | succeeded | failed
	ResultMessageID       *int64     `json:"result_message_id"`
	Output                string     `json:"output"`
	ErrorMessage          *string    `json:"error_message"`
	StartedAt             *time.Time `json:"started_at"`
	FinishedAt            *time.Time `json:"finished_at"`
	CreatedAt             time.Time  `json:"created_at"`
	UpdatedAt             time.Time  `json:"updated_at"`

	Command     *Command  `json:"command,omitzero" model:"belongs_to"`
	Thread      *Thread   `json:"thread,omitzero" model:"belongs_to"`
	TriggeredBy *Identity `json:"triggered_by,omitzero" model:"belongs_to,foreign_key=triggered_by_identity_id"`
}

func (CommandRun) TableName() string {
	return "command_runs"
}
