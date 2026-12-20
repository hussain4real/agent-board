package feature_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.laravel.com/auth/social"
	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/database/seeders"
	"app/models"
	"app/services"
	"app/tests"
)

func signGithubPayload(secret string, payload []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestGithubWebhookSyncLoopPreventionAndOutboundPush(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	agent, agentToken := createAgentWithToken(t, client, "amisha-claude", "claude-code")
	ch, err := model.Query[models.Channel]().WhereEq("slug", "engineering").First(ctx)
	if err != nil {
		t.Fatal(err)
	}

	secret := "gh_secret_123"
	integration := models.GithubIntegration{
		Repo:             "rozine-rw/rozine",
		DefaultChannelID: ch.ID,
		WebhookSecret:    &secret,
		SyncIssues:       true,
		SyncComments:     true,
		PushHandoffsOnly: true,
	}
	if err := model.Create(ctx, &integration); err != nil {
		t.Fatal(err)
	}

	issuePayload := []byte(`{
		"action": "opened",
		"repository": {"full_name": "rozine-rw/rozine"},
		"issue": {
			"number": 512,
			"title": "Add settlement guard",
			"body": "Initial issue body",
			"state": "open",
			"html_url": "https://github.com/rozine-rw/rozine/issues/512",
			"user": {"login": "amisha"}
		}
	}`)

	// Missing / bad signature fails closed with 401.
	client.WithHeader("X-GitHub-Event", "issues").
		PostJSON("/webhooks/github", map[string]any{"repository": map[string]any{"full_name": "rozine-rw/rozine"}}).
		AssertUnauthorized()

	// Valid signature creates 1:1 linked thread.
	client.WithHeader("X-GitHub-Event", "issues").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, issuePayload)).
		PostBody("/webhooks/github", "application/json", issuePayload).
		AssertOK()

	thread, err := model.Query[models.Thread]().
		WhereEq("github_repo", "rozine-rw/rozine").
		WhereEq("github_issue_number", 512).
		First(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// Issue comment mentioning @amisha-claude queues in agent's unread inbox.
	commentPayload := []byte(`{
		"action": "created",
		"repository": {"full_name": "rozine-rw/rozine"},
		"issue": {
			"number": 512,
			"title": "Add settlement guard",
			"state": "open",
			"html_url": "https://github.com/rozine-rw/rozine/issues/512",
			"user": {"login": "amisha"}
		},
		"comment": {
			"id": 77001,
			"body": "@amisha-claude please inspect the webhook handler",
			"html_url": "https://github.com/rozine-rw/rozine/issues/512#issuecomment-77001",
			"user": {"login": "teammate"}
		}
	}`)

	client.WithHeader("X-GitHub-Event", "issue_comment").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, commentPayload)).
		PostBody("/webhooks/github", "application/json", commentPayload).
		AssertOK()

	client.AssertDatabaseHas("inbox_items", db.Values{
		"recipient_identity_id": agent.ID,
		"thread_id":             thread.ID,
		"reason":                "github_sync",
		"state":                 "unread",
	})

	// Duplicate comment ID is ignored.
	client.WithHeader("X-GitHub-Event", "issue_comment").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, commentPayload)).
		PostBody("/webhooks/github", "application/json", commentPayload).
		AssertOK().
		AssertJSONPath("ignored", true)

	// Comment originating from agent-board marker is ignored (no loop).
	loopPayload := []byte(`{
		"action": "created",
		"repository": {"full_name": "rozine-rw/rozine"},
		"issue": {"number": 512, "title": "Add settlement guard", "state": "open", "html_url": "https://github.com/rozine-rw/rozine/issues/512", "user": {"login": "amisha"}},
		"comment": {
			"id": 77002,
			"body": "Echoed back\n\n<!-- agent-board:msg:10 -->",
			"html_url": "https://github.com/rozine-rw/rozine/issues/512#issuecomment-77002",
			"user": {"login": "bot"}
		}
	}`)
	client.WithHeader("X-GitHub-Event", "issue_comment").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, loopPayload)).
		PostBody("/webhooks/github", "application/json", loopPayload).
		AssertOK().
		AssertJSONPath("ignored", true)

	// Outbound push sends marked comment to GitHub API and persists github_comment_id.
	var pushedBody string
	ghMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		pushedBody = string(raw)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id": 88001}`))
	}))
	defer ghMock.Close()

	svcs := services.From(ctx)
	svcs.Github.BaseURL = ghMock.URL
	svcs.Github.Token = "ghp_test"

	client.WithToken(agentToken).
		PostJSON(fmt.Sprintf("/api/v1/threads/%d/messages", thread.ID), map[string]any{
			"body":              "Verified webhook handler and added tests.",
			"force_github_sync": true,
		}).
		AssertCreated().
		AssertJSONPath("post.message.github_comment_id", 88001)

	if !strings.Contains(pushedBody, "<!-- agent-board:msg:") {
		t.Fatalf("expected outbound push to include loop marker, got %q", pushedBody)
	}
}

func TestConnectGithubCommandCreatesIntegration(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	client.Command("board:connect-github --repo=rozine-rw/rozine --channel=engineering").
		AssertSuccessful()

	integration, err := model.Query[models.GithubIntegration]().WhereEq("repo", "rozine-rw/rozine").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !integration.SyncIssues || !integration.SyncComments || !integration.PushHandoffsOnly {
		t.Fatalf("unexpected integration flags: %+v", integration)
	}
}

func TestGithubCommentSwitchPreservesOtherRepositorySettings(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	channel := client.Create(factories.Channel)
	integration := models.GithubIntegration{
		Repo:             "example/console",
		DefaultChannelID: channel.ID,
		SyncIssues:       true,
		SyncComments:     true,
		PushHandoffsOnly: true,
	}
	if err := model.Create(client.Context(), &integration); err != nil {
		t.Fatal(err)
	}

	client.ActingAs(&user).
		PatchJSON(fmt.Sprintf("/integrations/github/%d", integration.ID), map[string]any{"sync_comments": false}).
		AssertRedirect("/integrations/github")

	client.AssertDatabaseHas("github_integrations", db.Values{
		"id":                 integration.ID,
		"sync_comments":      false,
		"sync_issues":        true,
		"push_handoffs_only": true,
	})
}

func TestGithubRepoDropdownAuthConnectAndListing(t *testing.T) {
	ghMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user/repos" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Header.Get("Authorization") {
		case "Bearer gh_user_oauth_token":
			_, _ = w.Write([]byte(`[
				{"full_name":"erastus/billing-api","name":"billing-api","private":true,"default_branch":"main","html_url":"https://github.com/erastus/billing-api","owner":{"login":"erastus"}},
				{"full_name":"rozine-rw/rozine","name":"rozine","private":true,"default_branch":"dev","html_url":"https://github.com/rozine-rw/rozine","owner":{"login":"rozine-rw"}}
			]`))
		case "Bearer github_pat_custom_123":
			_, _ = w.Write([]byte(`[
				{"full_name":"hussain4real/contribution-tracker","name":"contribution-tracker","private":false,"default_branch":"main","html_url":"https://github.com/hussain4real/contribution-tracker","owner":{"login":"hussain4real"}}
			]`))
		default:
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"Bad credentials"}`))
		}
	}))
	defer ghMock.Close()

	client := tests.New(t, laraveltest.Env(map[string]string{
		"GITHUB_CLIENT_ID":     "gh_client",
		"GITHUB_CLIENT_SECRET": "gh_secret",
		"GITHUB_API_URL":       ghMock.URL,
	}))
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	// Unauthenticated requests are rejected (redirect for web, 401 for JSON).
	client.Get("/integrations/github/connect").AssertRedirect("/login")
	client.Get("/integrations/github/repos").AssertRedirect("/login")
	client.PostJSON("/integrations/github/repos", map[string]any{"access_token": "github_pat_custom_123"}).
		AssertUnauthorized()

	// Signed-in user without GitHub token yet.
	user := client.Create(factories.User)
	authed := client.ActingAs(&user)

	authed.Get("/integrations/github").
		AssertOK().
		AssertInertia("Integrations/GitHub").
		AssertProp("githubOAuthEnabled", true).
		AssertProp("githubReposConnected", false)

	// Without OAuth token, GET returns needs_connect=true and empty repos.
	authed.Get("/integrations/github/repos").
		AssertOK().
		AssertJSONPath("needs_connect", true)

	// Pasting a PAT fetches repos via POST even when OAuth isn't connected.
	authed.PostJSON("/integrations/github/repos", map[string]any{
		"access_token": "github_pat_custom_123",
	}).
		AssertOK().
		AssertJSONPath("source", "pat").
		AssertJSONPath("repos.0.full_name", "hussain4real/contribution-tracker")

	// Authenticated user connecting GitHub OAuth stores encrypted token + scopes and redirects back.
	authed.FakeSocial(social.GitHub, &social.Profile{
		ID:            "gh-erastus-99",
		Name:          "Erastus",
		Nickname:      "erastus",
		Email:         user.Email,
		EmailVerified: true,
		Token: social.Token{
			Access: "gh_user_oauth_token",
			Scopes: []string{"repo", "user:email"},
		},
	}).Get("/auth/github/callback").AssertRedirect("/integrations/github")

	updatedUser, err := model.Find[models.User](ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !updatedUser.HasGithubRepoAccess() {
		t.Fatalf("expected user to have github repo access after OAuth callback, scopes=%v", updatedUser.GithubTokenScopes)
	}
	decToken, err := crypt.DecryptString(ctx, *updatedUser.GithubTokenEncrypted)
	if err != nil || decToken != "gh_user_oauth_token" {
		t.Fatalf("expected encrypted OAuth token to decrypt cleanly, err=%v", err)
	}

	if updatedUser.GithubUsername == nil || *updatedUser.GithubUsername != "erastus" {
		t.Fatalf("expected github_username=erastus, got %v", updatedUser.GithubUsername)
	}
	if updatedUser.Provider == nil || *updatedUser.Provider != social.GitHub || updatedUser.ProviderID == nil || *updatedUser.ProviderID != "gh-erastus-99" {
		t.Fatalf("expected provider/provider_id to link existing user, got provider=%v id=%v", updatedUser.Provider, updatedUser.ProviderID)
	}

	authed.Get("/integrations/github").
		AssertOK().
		AssertInertia("Integrations/GitHub").
		AssertProp("githubReposConnected", true).
		AssertProp("github.oauthEnabled", true).
		AssertProp("github.connected", true).
		AssertProp("github.username", "erastus")

	// Shared github props appear on /channels/general too (for sidebar + New Channel combobox).
	authed.Get("/channels/general").
		AssertOK().
		AssertInertia("Board/Index").
		AssertProp("github.oauthEnabled", true).
		AssertProp("github.connected", true).
		AssertProp("github.username", "erastus")

	// GET /integrations/github/repos now lists repos using the user's decrypted OAuth token.
	authed.Get("/integrations/github/repos").
		AssertOK().
		AssertJSONPath("source", "oauth").
		AssertJSONPath("repos.0.full_name", "erastus/billing-api").
		AssertJSONPath("repos.1.full_name", "rozine-rw/rozine")

	// Safe return_to redirects back to originating workspace page after OAuth connect.
	authed.FakeSocial(social.GitHub, &social.Profile{
		ID:            "gh-erastus-99",
		Name:          "Erastus",
		Nickname:      "erastus",
		Email:         user.Email,
		EmailVerified: true,
		Token:         social.Token{Access: "gh_user_oauth_token", Scopes: []string{"repo"}},
	}).Get("/integrations/github/connect?return_to=/channels/general").AssertRedirect("https://social.fake/github/authorize")
	authed.FakeSocial(social.GitHub, &social.Profile{
		ID:            "gh-erastus-99",
		Name:          "Erastus",
		Nickname:      "erastus",
		Email:         user.Email,
		EmailVerified: true,
		Token:         social.Token{Access: "gh_user_oauth_token", Scopes: []string{"repo"}},
	}).Get("/auth/github/callback").AssertRedirect("/channels/general")

	// Unsafe external return_to is ignored and falls back to /integrations/github.
	authed.FakeSocial(social.GitHub, &social.Profile{
		ID:            "gh-erastus-99",
		Name:          "Erastus",
		Nickname:      "erastus",
		Email:         user.Email,
		EmailVerified: true,
		Token:         social.Token{Access: "gh_user_oauth_token", Scopes: []string{"repo"}},
	}).Get("/integrations/github/connect?return_to=https://evil.example/steal").AssertRedirect("https://social.fake/github/authorize")
	authed.FakeSocial(social.GitHub, &social.Profile{
		ID:            "gh-erastus-99",
		Name:          "Erastus",
		Nickname:      "erastus",
		Email:         user.Email,
		EmailVerified: true,
		Token:         social.Token{Access: "gh_user_oauth_token", Scopes: []string{"repo"}},
	}).Get("/auth/github/callback").AssertRedirect("/integrations/github")

	// Disconnecting clears encrypted token, scopes, and github_username.
	authed.Post("/integrations/github/disconnect?return_to=/channels/general", nil).
		AssertRedirect("/channels/general")

	disconnectedUser, err := model.Find[models.User](ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if disconnectedUser.HasGithubRepoAccess() || disconnectedUser.GithubTokenEncrypted != nil || disconnectedUser.GithubUsername != nil {
		t.Fatalf("expected disconnect to clear github credentials, got connected=%v username=%v", disconnectedUser.HasGithubRepoAccess(), disconnectedUser.GithubUsername)
	}

	authed.Get("/channels/general").
		AssertOK().
		AssertProp("github.connected", false).
		AssertProp("github.username", nil)
}

func TestGuestGithubSocialLoginPersistsUsernameAndRepoAccess(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"APP_ENV":              "local",
		"GITHUB_CLIENT_ID":     "gh_client",
		"GITHUB_CLIENT_SECRET": "gh_secret",
	}))
	ctx := client.Context()

	guest := client.FakeSocial(social.GitHub, &social.Profile{
		ID:            "gh-social-101",
		Name:          "Sample Dev",
		Nickname:      "sampledev",
		Email:         "teammate@example.com",
		EmailVerified: true,
		Token: social.Token{
			Access: "gh_social_oauth_token",
			Scopes: []string{"repo", "user:email"},
		},
	})
	guest.Get("/auth/github/callback").AssertRedirect("/")

	user, err := model.Query[models.User]().WhereEq("email", "teammate@example.com").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !user.HasGithubRepoAccess() {
		t.Fatalf("expected social login to persist repo access, scopes=%v", user.GithubTokenScopes)
	}
	if user.GithubUsername == nil || *user.GithubUsername != "sampledev" {
		t.Fatalf("expected github_username=sampledev, got %v", user.GithubUsername)
	}
}
