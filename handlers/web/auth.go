package webhandlers

import (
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
)

func ShowLogin(r *web.Request) *web.Response {
	return inertia.Render("Auth/Login")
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
	return inertia.Render("Auth/Register")
}

type registerForm struct {
	Name                 string `json:"name"`
	Email                string `json:"email"`
	Password             string `json:"password"`
	PasswordConfirmation string `json:"password_confirmation"`
}

func (f *registerForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(120)),
		rule.Field(&f.Email, rule.Required, rule.Email, rule.Unique("users", "email")),
		rule.Field(&f.Password, rule.Required, rule.Min(8), rule.Same(&f.PasswordConfirmation)),
	)
}

func Register(r *web.Request) *web.Response {
	form, err := r.Validate[registerForm]()
	if err != nil {
		return web.Fail(err)
	}

	rounds := config.From(r).Hashing.Rounds
	if rounds < bcrypt.MinCost {
		rounds = bcrypt.DefaultCost
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(form.Password), rounds)
	if err != nil {
		return web.Fail(err)
	}

	now := time.Now().UTC()
	user := models.User{
		Name:            form.Name,
		Email:           form.Email,
		EmailVerifiedAt: &now,
		Password:        string(hash),
	}
	if err := model.Create(r, &user); err != nil {
		return web.Fail(err)
	}

	if err := seeders.BoardDefaults(r); err != nil {
		return web.Fail(err)
	}
	if _, err := models.EnsureHumanIdentity(r, &user); err != nil {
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
