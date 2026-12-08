package feature_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/auth/social"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/tests"
)

func TestOpenRegistrationDisabledInProductionMode(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"APP_ENV":                  "production",
		"APP_URL":                  "http://example.com",
		"BOARD_ALLOW_REGISTRATION": "false",
	}))

	client.Get("/login").
		AssertOK().
		AssertInertia("Auth/Login").
		AssertProp("registrationEnabled", false)

	client.Get("/register").
		AssertOK().
		AssertInertia("Auth/Register").
		AssertProp("registrationEnabled", false)

	client.Post("/register", url.Values{
		"name":                  {"Outsider"},
		"email":                 {"outsider@example.com"},
		"password":              {"secret1234"},
		"password_confirmation": {"secret1234"},
	}).AssertForbidden()

	client.AssertDatabaseMissing("users", db.Values{"email": "outsider@example.com"})
}

func TestInviteCodeGatesRegistration(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"APP_ENV":           "production",
		"APP_URL":           "http://example.com",
		"BOARD_INVITE_CODE": "rozine-invite-2026",
	}))

	client.Get("/register").
		AssertOK().
		AssertInertia("Auth/Register").
		AssertProp("registrationEnabled", true).
		AssertProp("inviteCodeRequired", true)

	// Wrong invite code fails validation without creating user.
	client.Post("/register", url.Values{
		"name":                  {"Teammate"},
		"email":                 {"teammate@rozine.rw"},
		"invite_code":           {"wrong-code"},
		"password":              {"secret1234"},
		"password_confirmation": {"secret1234"},
	}).AssertInvalid("invite_code")
	client.AssertDatabaseMissing("users", db.Values{"email": "teammate@rozine.rw"})

	// Matching invite code creates user + human identity and logs in.
	client.Post("/register", url.Values{
		"name":                  {"Teammate"},
		"email":                 {"teammate@rozine.rw"},
		"invite_code":           {"rozine-invite-2026"},
		"password":              {"secret1234"},
		"password_confirmation": {"secret1234"},
	}).AssertRedirect("/")

	client.AssertDatabaseHas("users", db.Values{"email": "teammate@rozine.rw"})
	client.AssertDatabaseHas("identities", db.Values{"handle": "teammate", "kind": "human"})
}

func TestGithubOAuthRestrictsLoginToOrganizationMembers(t *testing.T) {
	orgMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/user/memberships/orgs/rozine-rw" && r.Header.Get("Authorization") == "Bearer gh_member_token" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"state":"active","role":"member"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer orgMock.Close()

	client := tests.New(t, laraveltest.Env(map[string]string{
		"APP_ENV":              "production",
		"APP_URL":              "http://example.com",
		"GITHUB_CLIENT_ID":     "gh_client",
		"GITHUB_CLIENT_SECRET": "gh_secret",
		"GITHUB_ALLOWED_ORG":   "rozine-rw",
		"GITHUB_API_URL":       orgMock.URL,
	}))

	// Outsider without active org membership is rejected and no user row is created.
	outsider := client.FakeSocial(social.GitHub, &social.Profile{
		ID:            "gh-outsider-1",
		Name:          "Random Dev",
		Nickname:      "randomdev",
		Email:         "random@example.com",
		EmailVerified: true,
		Token:         social.Token{Access: "gh_outsider_token"},
	})
	outsider.Get("/auth/github/callback").AssertRedirect("/login")
	client.AssertDatabaseMissing("users", db.Values{"email": "random@example.com"})

	// Cancelled OAuth flow (guest) redirects cleanly to /login.
	client.FakeSocialDenied(social.GitHub).Get("/auth/github/callback").AssertRedirect("/login")

	// Active org member is allowed, gets @nickname identity, and signs in.
	member := client.FakeSocial(social.GitHub, &social.Profile{
		ID:            "gh-member-42",
		Name:          "Amisha",
		Nickname:      "amisha-gh",
		Email:         "amisha@rozine.rw",
		EmailVerified: true,
		Token:         social.Token{Access: "gh_member_token"},
	})
	member.Get("/auth/github/redirect").AssertRedirect("https://social.fake/github/authorize")
	member.Get("/auth/github/callback").AssertRedirect("/")

	client.AssertDatabaseHas("users", db.Values{"email": "amisha@rozine.rw", "provider_id": "gh-member-42"})
	client.AssertDatabaseHas("identities", db.Values{"handle": "amisha-gh", "kind": "human"})
}

func TestOperatorCommandsProvisionUserAndMintAgentToken(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"APP_ENV":                  "production",
		"APP_URL":                  "http://example.com",
		"BOARD_ALLOW_REGISTRATION": "false",
	}))

	client.Command("board:create-user --email=dev@rozine.rw --name='Rozine Dev' --password=supersecret --handle=rozine-dev").
		AssertSuccessful()

	client.AssertDatabaseHas("users", db.Values{"email": "dev@rozine.rw"})
	client.AssertDatabaseHas("identities", db.Values{"handle": "rozine-dev", "kind": "human"})

	// Verify created user can sign in on web login.
	client.Post("/login", url.Values{
		"email":    {"dev@rozine.rw"},
		"password": {"supersecret"},
	}).AssertRedirect("/")

	// Mint an agent token and authenticate against /api/v1/me.
	res := client.Command("board:mint-agent --handle=ci-codex --vendor=codex --name='CI Codex'").
		AssertSuccessful()
	rawToken := strings.TrimSpace(res.Stdout)
	if !strings.HasPrefix(rawToken, "ab_") {
		t.Fatalf("expected minted token starting with ab_, got %q", rawToken)
	}

	client.WithToken(rawToken).
		GetJSON("/api/v1/me").
		AssertOK().
		AssertJSONPath("identity.handle", "ci-codex")
}
