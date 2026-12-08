package services

import (
	"crypto/subtle"
	"strings"

	"go.laravel.com/config"
)

type AuthPolicy struct {
	RegistrationEnabled bool
	InviteCodeRequired  bool
	InviteCode          string
	GithubOAuthEnabled  bool
	GithubAllowedOrg    string
	GithubAllowedUsers  []string
}

func ParseAuthPolicy(env *config.Env) AuthPolicy {
	appEnv := strings.ToLower(strings.TrimSpace(env.String("APP_ENV", "local")))
	defaultAllow := appEnv == "local" || appEnv == "testing"

	allowReg := env.Bool("BOARD_ALLOW_REGISTRATION", defaultAllow)
	inviteCode := strings.TrimSpace(env.String("BOARD_INVITE_CODE", ""))
	if inviteCode != "" {
		// When an invite code is explicitly configured, registration stays open
		// for invited teammates unless BOARD_ALLOW_REGISTRATION=false explicitly disables it.
		if _, explicit := env.Lookup("BOARD_ALLOW_REGISTRATION"); !explicit {
			allowReg = true
		}
	}

	ghID := strings.TrimSpace(env.String("GITHUB_CLIENT_ID", ""))
	ghSecret := strings.TrimSpace(env.String("GITHUB_CLIENT_SECRET", ""))

	rawAllowedUsers := env.List("GITHUB_ALLOWED_USERS")
	allowedUsers := make([]string, 0, len(rawAllowedUsers))
	for _, u := range rawAllowedUsers {
		u = strings.ToLower(strings.TrimSpace(u))
		if u != "" {
			allowedUsers = append(allowedUsers, u)
		}
	}

	return AuthPolicy{
		RegistrationEnabled: allowReg,
		InviteCodeRequired:  inviteCode != "",
		InviteCode:          inviteCode,
		GithubOAuthEnabled:  ghID != "" && ghSecret != "",
		GithubAllowedOrg:    strings.TrimSpace(env.String("GITHUB_ALLOWED_ORG", "")),
		GithubAllowedUsers:  allowedUsers,
	}
}

func (p AuthPolicy) MatchesInviteCode(candidate string) bool {
	if !p.InviteCodeRequired {
		return true
	}
	a := []byte(strings.TrimSpace(candidate))
	b := []byte(p.InviteCode)
	return len(a) == len(b) && subtle.ConstantTimeCompare(a, b) == 1
}

func (p AuthPolicy) IsGithubUserAllowlisted(nickname, verifiedEmail string) bool {
	if len(p.GithubAllowedUsers) == 0 {
		return false
	}
	nick := strings.ToLower(strings.TrimSpace(nickname))
	email := strings.ToLower(strings.TrimSpace(verifiedEmail))
	for _, allowed := range p.GithubAllowedUsers {
		if (nick != "" && allowed == nick) || (email != "" && allowed == email) {
			return true
		}
	}
	return false
}
