package webhandlers

import (
	"net/http"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
	"golang.org/x/crypto/bcrypt"

	"app/database/seeders"
	"app/models"
	"app/services"
)

func authPolicy(r *web.Request) services.AuthPolicy {
	if svcs := services.From(r); svcs != nil {
		return svcs.Auth
	}
	return services.AuthPolicy{}
}

func ShowLogin(r *web.Request) *web.Response {
	policy := authPolicy(r)
	return inertia.Render("Auth/Login", inertia.Props{
		"githubOAuthEnabled":  policy.GithubOAuthEnabled,
		"registrationEnabled": policy.RegistrationEnabled,
	})
}

type loginForm struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Remember bool   `json:"remember"`
}

func (f *loginForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rule.Required, rule.Email),
		rule.Field(&f.Password, rule.Required),
	)
}

func Login(r *web.Request) *web.Response {
	form, err := r.Validate[loginForm]()
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Attempt(r, form.Email, form.Password, form.Remember); err != nil {
		return web.Fail(err)
	}
	if user := models.CurrentUser(r); user != nil {
		_, _ = models.EnsureHumanIdentity(r, user)
	}
	return auth.RedirectIntended("/")
}

func ShowRegister(r *web.Request) *web.Response {
	policy := authPolicy(r)
	return inertia.Render("Auth/Register", inertia.Props{
		"githubOAuthEnabled":  policy.GithubOAuthEnabled,
		"registrationEnabled": policy.RegistrationEnabled,
		"inviteCodeRequired":  policy.InviteCodeRequired,
	})
}

type registerForm struct {
	Name                 string `json:"name"`
	Handle               string `json:"handle"`
	Email                string `json:"email"`
	Password             string `json:"password"`
	PasswordConfirmation string `json:"password_confirmation"`
	InviteCode           string `json:"invite_code"`
}

func (f *registerForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(120)),
		rule.Field(&f.Handle, rule.Max(40)),
		rule.Field(&f.Email, rule.Required, rule.Email, rule.Unique("users", "email")),
		rule.Field(&f.Password, rule.Required, rule.Min(8), rule.Same(&f.PasswordConfirmation)),
	)
}

func Register(r *web.Request) *web.Response {
	policy := authPolicy(r)
	if !policy.RegistrationEnabled {
		return web.Abort(http.StatusForbidden)
	}

	form, err := r.Validate[registerForm]()
	if err != nil {
		return web.Fail(err)
	}
	if policy.InviteCodeRequired && !policy.MatchesInviteCode(form.InviteCode) {
		return web.Invalid("invite_code", "Invalid invite code.")
	}

	rounds := config.From(r).Hashing.Rounds
	if rounds < bcrypt.MinCost {
		rounds = bcrypt.DefaultCost
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(form.Password), rounds)
	if err != nil {
		return web.Fail(err)
	}
	hashed := string(hash)

	now := time.Now().UTC()
	user := models.User{
		Name:            form.Name,
		Email:           form.Email,
		EmailVerifiedAt: &now,
		Password:        &hashed,
	}
	if err := model.Create(r, &user); err != nil {
		return web.Fail(err)
	}

	if err := seeders.BoardDefaults(r); err != nil {
		return web.Fail(err)
	}
	if _, err := models.EnsureHumanIdentityWithPreferredHandle(r, &user, form.Handle); err != nil {
		return web.Fail(err)
	}
	if err := auth.Login(r, &user, true); err != nil {
		return web.Fail(err)
	}
	return web.Redirect("/")
}

func Logout(r *web.Request) *web.Response {
	if err := auth.Logout(r); err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("login")
}
