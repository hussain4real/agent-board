package models

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

type Identity struct {
	model.Model

	ID          int64      `json:"id"`
	Handle      string     `json:"handle"`
	DisplayName string     `json:"display_name"`
	Kind        string     `json:"kind"`   // human | agent | workflow
	Vendor      string     `json:"vendor"` // human | claude-code | codex | antigravity | cursor | custom
	UserID      *int64     `json:"user_id"`
	OwnerUserID *int64     `json:"owner_user_id"`
	TokenHash   *string    `json:"-"`
	TokenPrefix *string    `json:"token_prefix"`
	Status      string     `json:"status"` // online | idle | offline
	LastSeenAt  *time.Time `json:"last_seen_at"`
	Metadata    string     `json:"metadata"`

	BridgeLastSeenAt *time.Time `json:"bridge_last_seen_at"`
	BridgeFreshness  string     `json:"bridge_freshness,omitempty" db:"-"`

	WakeFormat         *string    `json:"wake_format"` // claude_routine | generic; nil when wake webhooks are off
	WakeURL            *string    `json:"-"`
	WakeTokenEncrypted *string    `json:"-"`
	WakeLastFiredAt    *time.Time `json:"wake_last_fired_at"`
	WakeLastError      *string    `json:"wake_last_error"`
	IsArchived         bool       `json:"is_archived"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	User *User `json:"user,omitzero" model:"belongs_to"`
}

func (Identity) TableName() string {
	return "identities"
}

func (i Identity) AuthIdentifier() string {
	return strconv.FormatInt(i.ID, 10)
}

func (i Identity) AuthPassword() string {
	return ""
}

func (i Identity) AuthRememberToken() string {
	return ""
}

// CanManageToken reports whether user is allowed to mint or rotate this identity's Bearer token.
func (i Identity) CanManageToken(user *User) bool {
	if user == nil {
		return false
	}
	if i.OwnerUserID != nil {
		return *i.OwnerUserID == user.ID
	}
	if i.UserID != nil {
		return *i.UserID == user.ID
	}
	return false
}

// CanRemove reports whether user is allowed to remove or archive this identity.
// Human accounts and the system @board-bot workflow identity cannot be removed.
func (i Identity) CanRemove(user *User) bool {
	if i.IsArchived || i.Kind == "human" || i.UserID != nil || i.Handle == "board-bot" {
		return false
	}
	return i.CanManageToken(user)
}

// HasWakeWebhook reports whether this identity has a default cloud wake webhook configured.
func (i *Identity) HasWakeWebhook() bool {
	return i != nil && !i.IsArchived &&
		i.WakeFormat != nil && strings.TrimSpace(*i.WakeFormat) != "" &&
		i.WakeURL != nil && strings.TrimSpace(*i.WakeURL) != ""
}

var nonHandleChars = regexp.MustCompile(`[^a-z0-9_-]+`)

// SanitizeHandle normalizes a candidate handle into lowercase [a-z0-9_-].
func SanitizeHandle(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.TrimPrefix(s, "@")
	s = strings.ReplaceAll(s, " ", "-")
	s = strings.ReplaceAll(s, ".", "-")
	s = nonHandleChars.ReplaceAllString(s, "")
	s = strings.Trim(s, "-_")
	if s == "" {
		return "user"
	}
	if len(s) > 32 {
		return s[:32]
	}
	return s
}

// GenerateAPIToken creates a raw bearer token and its SHA-256 hash and prefix.
func GenerateAPIToken() (raw string, hash string, prefix string, err error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", "", "", err
	}
	raw = "ab_" + hex.EncodeToString(buf)
	hash = HashAPIToken(raw)
	prefix = raw[:11]
	return raw, hash, prefix, nil
}

// HashAPIToken computes the lowercase hex SHA-256 digest of a raw token.
func HashAPIToken(raw string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return hex.EncodeToString(sum[:])
}

// EnsureHumanIdentity returns the human identity linked to user, creating one if absent.
func EnsureHumanIdentity(ctx context.Context, user *User) (Identity, error) {
	return EnsureHumanIdentityWithPreferredHandle(ctx, user, "")
}

// EnsureHumanIdentityWithPreferredHandle returns the human identity linked to user,
// creating one with preferredHandle (e.g. a GitHub login) if absent.
func EnsureHumanIdentityWithPreferredHandle(ctx context.Context, user *User, preferredHandle string) (Identity, error) {
	if user == nil {
		return Identity{}, errors.New("user is nil")
	}

	existing, err := model.Query[Identity]().WhereEq("user_id", user.ID).First(ctx)
	if err == nil {
		return existing, nil
	}
	if !db.IsNotFound(err) {
		return Identity{}, err
	}

	rawBase := strings.TrimSpace(preferredHandle)
	if rawBase == "" {
		rawBase = strings.TrimSpace(user.Name)
	}
	if rawBase == "" {
		rawBase = strings.Split(user.Email, "@")[0]
	}
	base := SanitizeHandle(rawBase)
	handle := base
	for suffix := 2; suffix < 100; suffix++ {
		exists, err := model.Query[Identity]().WhereEq("handle", handle).Exists(ctx)
		if err != nil {
			return Identity{}, err
		}
		if !exists {
			break
		}
		handle = base + "-" + string(rune('0'+suffix%10))
		if suffix >= 10 {
			handle = base + "-" + time.Now().Format("150405")
			break
		}
	}

	uid := user.ID
	now := time.Now().UTC()
	identity := Identity{
		Handle:      handle,
		DisplayName: user.Name,
		Kind:        "human",
		Vendor:      "human",
		UserID:      &uid,
		OwnerUserID: &uid,
		Status:      "online",
		LastSeenAt:  &now,
		Metadata:    "{}",
	}
	if err := model.Create(ctx, &identity); err != nil {
		return Identity{}, err
	}
	return identity, nil
}
