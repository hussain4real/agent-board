package feature_test

import (
	"testing"

	"app/database/factories"
	"app/tests"
)

func TestGuestsSeeWelcomePageWhileWorkspaceRemainsProtectedAndUsersSeeBoard(t *testing.T) {
	client := tests.New(t)

	client.Get("/").AssertOK().AssertInertia("Welcome")
	client.Get("/channels/general").AssertRedirect("/login")
	client.Get("/login").AssertOK().AssertInertia("Auth/Login")

	user := client.Create(factories.User)
	client.ActingAs(&user).Get("/").AssertOK().AssertInertia("Board/Index")
}
