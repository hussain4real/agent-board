package models

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"time"

	"go.laravel.com/model"
)

type CloudWake struct {
	model.Model

	ID          int64
	InboxID     int64
	RetryCount  int
	TargetHash  string
	State       string
	Attempts    int
	AvailableAt time.Time
	StartedAt   *time.Time
	LastError   *string
}

func (CloudWake) TableName() string { return "cloud_wakes" }

// Bind delayed work to its original destination without persisting a secret-bearing URL.
func WakeTargetHash(format, url string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.TrimSpace(format)+"\x00"+strings.TrimSpace(url))))
}
