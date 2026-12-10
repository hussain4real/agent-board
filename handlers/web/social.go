package webhandlers

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/auth/social"
	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/database/seeders"
	"app/models"
	"app/services"
	"app/services/githubclient"
)

func GithubRedirect(r *web.Request) *web.Response {
	policy := authPolicy(r)
	scopes := []string{"user:email"}
	if policy.GithubAllowedOrg != "" {
		scopes = append(scopes, "read:org")
	}
	return social.RedirectWith(r, social.GitHub, social.Options{Scopes: scopes})
}

func GithubConnectRepos(r *web.Request) *web.Response {
	policy := authPolicy(r)
	if !policy.GithubOAuthEnabled {
		inertia.Flash(r, "error", "GitHub OAuth is not configured on this workspace.")
		return web.Redirect("/integrations/github")
	}
	r.Session().Put("github_oauth_connect", true)
	scopes := []string{"repo", "user:email"}
	if policy.GithubAllowedOrg != "" {
		scopes = append(scopes, "read:org")
	}
	return social.RedirectWith(r, social.GitHub, social.Options{Scopes: scopes})
}

func GithubCallback(r *web.Request) *web.Response {
	if currentUser := models.CurrentUser(r); currentUser != nil {
		profile, err := social.User(r, social.GitHub)
		r.Session().Forget("github_oauth_connect")
		if errors.Is(err, social.ErrDenied) {
			inertia.Flash(r, "error", "GitHub repository access was cancelled.")
			return web.Redirect("/integrations/github")
		}
		if err != nil {
			return web.Fail(err)
		}
		cleanToken := strings.TrimSpace(profile.Token.Access)
		if cleanToken == "" {
			inertia.Flash(r, "error", "GitHub did not return an access token.")
			return web.Redirect("/integrations/github")
		}
		enc, err := crypt.EncryptString(r, cleanToken)
		if err != nil {
			return web.Fail(err)
		}
		scopes := strings.Join(profile.Token.Scopes, ",")
		if strings.TrimSpace(scopes) == "" {
			scopes = "repo"
		}
		if err := model.Update(r, currentUser, db.Values{
			"github_token_encrypted": enc,
			"github_token_scopes":    scopes,
		}); err != nil {
			return web.Fail(err)
		}
		inertia.Flash(r, "success", "Connected GitHub account — your repositories are now available in the dropdown.")
		return web.Redirect("/integrations/github")
	}

	profile, err := social.User(r, social.GitHub)
	if errors.Is(err, social.ErrDenied) {
		inertia.Flash(r, "error", "GitHub sign-in was cancelled.")
		return web.Redirect("/login")
	}
	if err != nil {
		return web.Fail(err)
	}

	policy := authPolicy(r)
	allowed, err := authorizeGithubProfile(r, policy, profile)
	if err != nil {
		return web.Fail(err)
	}
	if !allowed {
		inertia.Flash(r, "error", "Access restricted to authorized organization members.")
		return web.Redirect("/login")
	}

	user, err := findOrCreateSocialUser(r, profile)
	if err != nil {
		return web.Fail(err)
	}
	if user == nil {
		inertia.Flash(r, "error", "We couldn't confirm a verified email address on your GitHub account.")
		return web.Redirect("/login")
	}

	if cleanToken := strings.TrimSpace(profile.Token.Access); cleanToken != "" {
		scopes := strings.Join(profile.Token.Scopes, ",")
		hasNewRepoScope := models.HasGithubRepoScope(scopes)
		if user.GithubTokenEncrypted == nil || (len(profile.Token.Scopes) > 0 && (hasNewRepoScope || !user.HasGithubRepoAccess())) {
			if enc, encErr := crypt.EncryptString(r, cleanToken); encErr == nil {
				_ = model.Update(r, user, db.Values{
					"github_token_encrypted": enc,
					"github_token_scopes":    scopes,
				})
			}
		}
	}

	if err := seeders.BoardDefaults(r); err != nil {
		return web.Fail(err)
	}
	if _, err := models.EnsureHumanIdentityWithPreferredHandle(r, user, profile.Nickname); err != nil {
		return web.Fail(err)
	}
	if err := auth.Login(r, user, true); err != nil {
		return web.Fail(err)
	}

	return auth.RedirectIntended("/")
}

func authorizeGithubProfile(ctx context.Context, policy services.AuthPolicy, profile *social.Profile) (bool, error) {
	if policy.GithubAllowedOrg == "" && len(policy.GithubAllowedUsers) == 0 {
		return policy.RegistrationEnabled, nil
	}
	if policy.IsGithubUserAllowlisted(profile.Nickname, profile.VerifiedEmail()) {
		return true, nil
	}
	if policy.GithubAllowedOrg == "" {
		return false, nil
	}
	if strings.TrimSpace(profile.Token.Access) == "" {
		return false, nil
	}

	baseURL := githubclient.DefaultAPIBaseURL
	httpClient := &http.Client{Timeout: 10 * time.Second}
	if svcs := services.From(ctx); svcs != nil && svcs.Github != nil {
		if strings.TrimSpace(svcs.Github.BaseURL) != "" {
			baseURL = strings.TrimRight(svcs.Github.BaseURL, "/")
		}
		if svcs.Github.HTTP != nil {
			httpClient = svcs.Github.HTTP
		}
	}

	endpoint := fmt.Sprintf("%s/user/memberships/orgs/%s", baseURL, url.PathEscape(policy.GithubAllowedOrg))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("Authorization", "Bearer "+profile.Token.Access)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "agent-board-go")

	resp, err := httpClient.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized {
		return false, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return false, fmt.Errorf("github org membership check returned HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return false, err
	}
	var membership struct {
		State string `json:"state"`
	}
	if err := json.Unmarshal(body, &membership); err != nil {
		return false, err
	}
	return strings.EqualFold(membership.State, "active"), nil
}

func findOrCreateSocialUser(ctx context.Context, profile *social.Profile) (*models.User, error) {
	linked, err := model.Query[models.User]().
		Where("provider", "=", profile.Provider).
		Where("provider_id", "=", profile.ID).
		First(ctx)
	if err == nil {
		return &linked, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	email := profile.VerifiedEmail()
	if email == "" {
		return nil, nil
	}

	user, err := model.Query[models.User]().Where("email", "=", email).First(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		now := date.Now(ctx)
		displayName := cmp.Or(profile.Name, profile.Nickname, email)
		user = models.User{
			Name:            displayName,
			Email:           email,
			EmailVerifiedAt: &now,
			Provider:        &profile.Provider,
			ProviderID:      &profile.ID,
		}
		return &user, model.Create(ctx, &user)
	}
	if err != nil {
		return nil, err
	}

	if user.EmailVerifiedAt == nil {
		if err := model.Update(ctx, &user, db.Values{
			"password":          nil,
			"email_verified_at": date.Now(ctx),
		}); err != nil {
			return nil, err
		}
	}
	if user.Provider == nil {
		if err := model.Update(ctx, &user, db.Values{
			"provider":    profile.Provider,
			"provider_id": profile.ID,
		}); err != nil {
			return nil, err
		}
	}

	return &user, nil
}
