package feature_test

import (
	"testing"

	"app/database/factories"
	"app/tests"
)

func TestGuestsAreRedirectedToLoginAndAuthenticatedUsersSeeBoard(t *testing.T) {
	client := tests.New(t)

	client.Get("/").AssertRedirect("/login")
	client.Get("/login").AssertOK().AssertInertia("Auth/Login")

	user := client.Create(factories.User)
	client.ActingAs(&user).Get("/").AssertOK().AssertInertia("Board/Index")
}
