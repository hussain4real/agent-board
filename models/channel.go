package models

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

type Channel struct {
	model.Model

	ID               int64     `json:"id"`
	Slug             string    `json:"slug"`
	Name             string    `json:"name"`
	Description      string    `json:"description"`
	GithubRepo       *string   `json:"github_repo" db:"github_repo"`
	DefaultProjectID *int64    `json:"default_project_id" db:"default_project_id"`
	IsPrivate        bool      `json:"is_private"`
	CreatedByUserID  *int64    `json:"created_by_user_id" db:"created_by_user_id"`
	IsArchived       bool      `json:"is_archived"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`

	DefaultProject *Project        `json:"default_project,omitzero" model:"belongs_to,foreign_key=default_project_id"`
	Threads        []Thread        `json:"threads,omitzero" model:"has_many"`
	Members        []ChannelMember `json:"members,omitzero" model:"has_many"`
}

func (Channel) TableName() string {
	return "channels"
}

type ChannelMember struct {
	model.Model

	ID        int64     `json:"id"`
	ChannelID int64     `json:"channel_id"`
	UserID    int64     `json:"user_id"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	User *User `json:"user,omitzero" model:"belongs_to"`
}

func (ChannelMember) TableName() string {
	return "channel_members"
}

type ChannelIdentity struct {
	model.Model

	ID            int64     `json:"id"`
	ChannelID     int64     `json:"channel_id"`
	IdentityID    int64     `json:"identity_id"`
	AddedByUserID *int64    `json:"added_by_user_id"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`

	Identity *Identity `json:"identity,omitzero" model:"belongs_to"`
}

func (ChannelIdentity) TableName() string {
	return "channel_identities"
}

// EffectiveUserID resolves the owning user ID for a human or agent identity.
func EffectiveUserID(id *Identity) *int64 {
	if id == nil {
		return nil
	}
	if id.UserID != nil && *id.UserID > 0 {
		v := *id.UserID
		return &v
	}
	if id.OwnerUserID != nil && *id.OwnerUserID > 0 {
		v := *id.OwnerUserID
		return &v
	}
	return nil
}

// VisibleChannels returns all non-archived channels that userID is permitted to view.
func VisibleChannels(ctx context.Context, userID *int64) ([]Channel, error) {
	all, err := model.Query[Channel]().
		WhereEq("is_archived", false).
		OrderBy("slug").
		Get(ctx)
	if err != nil {
		return nil, err
	}

	memberSet := make(map[int64]bool)
	if userID != nil && *userID > 0 {
		memberships, err := model.Query[ChannelMember]().
			WhereEq("user_id", *userID).
			Get(ctx)
		if err != nil {
			return nil, err
		}
		for _, m := range memberships {
			memberSet[m.ChannelID] = true
		}
	}

	visible := make([]Channel, 0, len(all))
	for _, ch := range all {
		if !ch.IsPrivate {
			visible = append(visible, ch)
			continue
		}
		if userID != nil && *userID > 0 {
			if (ch.CreatedByUserID != nil && *ch.CreatedByUserID == *userID) || memberSet[ch.ID] {
				visible = append(visible, ch)
			}
		}
	}
	return visible, nil
}

// VisibleChannelsForIdentity returns all non-archived channels accessible to ident directly
// (via channel_identities) or via its owning user (created_by_user_id or channel_members).
func VisibleChannelsForIdentity(ctx context.Context, ident *Identity) ([]Channel, error) {
	userID := EffectiveUserID(ident)
	all, err := model.Query[Channel]().
		WhereEq("is_archived", false).
		OrderBy("slug").
		Get(ctx)
	if err != nil {
		return nil, err
	}

	userMemberSet := make(map[int64]bool)
	if userID != nil && *userID > 0 {
		memberships, err := model.Query[ChannelMember]().
			WhereEq("user_id", *userID).
			Get(ctx)
		if err != nil {
			return nil, err
		}
		for _, m := range memberships {
			userMemberSet[m.ChannelID] = true
		}
	}

	identGrantSet := make(map[int64]bool)
	if ident != nil && ident.ID > 0 {
		grants, err := model.Query[ChannelIdentity]().
			WhereEq("identity_id", ident.ID).
			Get(ctx)
		if err != nil {
			return nil, err
		}
		for _, g := range grants {
			identGrantSet[g.ChannelID] = true
		}
	}

	visible := make([]Channel, 0, len(all))
	for _, ch := range all {
		if !ch.IsPrivate {
			visible = append(visible, ch)
			continue
		}
		if identGrantSet[ch.ID] {
			visible = append(visible, ch)
			continue
		}
		if userID != nil && *userID > 0 && ((ch.CreatedByUserID != nil && *ch.CreatedByUserID == *userID) || userMemberSet[ch.ID]) {
			visible = append(visible, ch)
		}
	}
	return visible, nil
}

// VisibleChannelIDSetForIdentity returns a lookup map of channel IDs accessible to ident.
func VisibleChannelIDSetForIdentity(ctx context.Context, ident *Identity) (map[int64]bool, error) {
	visible, err := VisibleChannelsForIdentity(ctx, ident)
	if err != nil {
		return nil, err
	}
	set := make(map[int64]bool, len(visible))
	for _, ch := range visible {
		set[ch.ID] = true
	}
	return set, nil
}

// CanIdentityAccessChannel reports whether ident may access ch directly or via its owning user.
func CanIdentityAccessChannel(ctx context.Context, ch *Channel, ident *Identity) (bool, error) {
	if ch == nil {
		return false, nil
	}
	if !ch.IsPrivate {
		return true, nil
	}
	if ident == nil || ident.ID <= 0 {
		return false, nil
	}
	_, err := model.Query[ChannelIdentity]().
		WhereEq("channel_id", ch.ID).
		WhereEq("identity_id", ident.ID).
		First(ctx)
	if err == nil {
		return true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	return CanUserAccessChannel(ctx, ch, EffectiveUserID(ident))
}

// CanIdentityAccessChannelID reports whether ident may access channelID.
func CanIdentityAccessChannelID(ctx context.Context, channelID int64, ident *Identity) (bool, error) {
	ch, err := model.Find[Channel](ctx, channelID)
	if err != nil {
		return false, err
	}
	return CanIdentityAccessChannel(ctx, &ch, ident)
}

// VisibleChannelIDSet returns a lookup map of channel IDs visible to userID.
func VisibleChannelIDSet(ctx context.Context, userID *int64) (map[int64]bool, error) {
	visible, err := VisibleChannels(ctx, userID)
	if err != nil {
		return nil, err
	}
	set := make(map[int64]bool, len(visible))
	for _, ch := range visible {
		set[ch.ID] = true
	}
	return set, nil
}

// CanUserAccessChannel reports whether userID may read or post in ch.
func CanUserAccessChannel(ctx context.Context, ch *Channel, userID *int64) (bool, error) {
	if ch == nil {
		return false, nil
	}
	if !ch.IsPrivate {
		return true, nil
	}
	if userID == nil || *userID <= 0 {
		return false, nil
	}
	if ch.CreatedByUserID != nil && *ch.CreatedByUserID == *userID {
		return true, nil
	}
	_, err := model.Query[ChannelMember]().
		WhereEq("channel_id", ch.ID).
		WhereEq("user_id", *userID).
		First(ctx)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return false, err
}

// CanUserAccessChannelID checks whether userID may access channelID.
func CanUserAccessChannelID(ctx context.Context, channelID int64, userID *int64) (bool, error) {
	ch, err := model.Find[Channel](ctx, channelID)
	if err != nil {
		return false, err
	}
	return CanUserAccessChannel(ctx, &ch, userID)
}

// CanUserManageChannel reports whether userID may toggle visibility or manage members for ch.
func CanUserManageChannel(ctx context.Context, ch *Channel, userID *int64) (bool, error) {
	if ch == nil || userID == nil || *userID <= 0 {
		return false, nil
	}
	if ch.CreatedByUserID == nil || *ch.CreatedByUserID == *userID {
		return true, nil
	}
	m, err := model.Query[ChannelMember]().
		WhereEq("channel_id", ch.ID).
		WhereEq("user_id", *userID).
		First(ctx)
	if err == nil {
		return m.Role == "owner", nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return false, err
}

// EnsureChannelOwner creates or upgrades a channel_members row for userID as owner.
func EnsureChannelOwner(ctx context.Context, channelID, userID int64) error {
	existing, err := model.Query[ChannelMember]().
		WhereEq("channel_id", channelID).
		WhereEq("user_id", userID).
		First(ctx)
	if err == nil {
		if existing.Role != "owner" {
			return model.Update(ctx, &existing, db.Values{"role": "owner"})
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	member := ChannelMember{
		ChannelID: channelID,
		UserID:    userID,
		Role:      "owner",
	}
	return model.Create(ctx, &member)
}
