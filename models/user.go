package models

import (
	"context"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/auth/social"
	"go.laravel.com/model"
)

type User struct {
	model.Model

	ID                   int64            `json:"id"`
	Name                 string           `json:"name"`
	Email                string           `json:"email"`
	EmailVerifiedAt      *time.Time       `json:"email_verified_at"`
	Password             *string          `json:"-"`
	RememberToken        *string          `json:"-"`
	Provider             *social.Provider `json:"provider"`
	ProviderID           *string          `json:"-"`
	GithubUsername       *string          `json:"github_username"`
	GithubTokenEncrypted *string          `json:"-"`
	GithubTokenScopes    *string          `json:"-"`
	CreatedAt            time.Time        `json:"created_at"`
	UpdatedAt            time.Time        `json:"updated_at"`
}

func (u User) AuthIdentifier() string {
	return strconv.FormatInt(u.ID, 10)
}

func (u User) AuthPassword() string {
	if u.Password == nil {
		return ""
	}
	return *u.Password
}

func (u User) AuthRememberToken() string {
	if u.RememberToken == nil {
		return ""
	}
	return *u.RememberToken
}

func (u User) HasVerifiedEmail() bool {
	return u.EmailVerifiedAt != nil
}

func (u User) EmailForVerification() string {
	return u.Email
}

func CurrentUser(ctx context.Context) *User {
	return auth.User[User](ctx)
}

// HasGithubRepoScope reports whether a comma/whitespace-separated scope list grants repo read access.
func HasGithubRepoScope(scopes string) bool {
	parts := strings.FieldsFunc(scopes, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r'
	})
	for _, scope := range parts {
		if strings.EqualFold(scope, "repo") || strings.EqualFold(scope, "public_repo") {
			return true
		}
	}
	return false
}

// HasGithubRepoAccess reports whether the user has an encrypted GitHub OAuth
// token with repository listing scope ("repo" or "public_repo").
func (u User) HasGithubRepoAccess() bool {
	if u.GithubTokenEncrypted == nil || strings.TrimSpace(*u.GithubTokenEncrypted) == "" || u.GithubTokenScopes == nil {
		return false
	}
	return HasGithubRepoScope(*u.GithubTokenScopes)
}
