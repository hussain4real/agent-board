package feature_test

import (
	"fmt"
	"net/url"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/database/factories"
	"app/database/seeders"
	"app/models"
	"app/tests"
)

func TestSetupGuideRequiresAuth(t *testing.T) {
	client := tests.New(t)
	client.Get("/setup").AssertRedirect("/login")
}

func TestSetupGuideRendersAndSupportsIdentityMintRedirect(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	user := client.Create(factories.User)
	authed := client.ActingAs(&user)

	authed.Get("/setup").AssertOK().AssertInertia("Setup/Index")

	// Mint identity from /setup redirects back to /setup.
	authed.Post("/identities", url.Values{
		"handle":       {"erastus-claude"},
		"display_name": {"Erastus Claude"},
		"kind":         {"agent"},
		"vendor":       {"claude-code"},
		"redirect_to":  {"/setup"},
	}).AssertRedirect("/setup")

	client.AssertDatabaseHas("identities", db.Values{
		"handle": "erastus-claude",
		"vendor": "claude-code",
		"kind":   "agent",
	})

	ident, err := model.Query[models.Identity]().WhereEq("handle", "erastus-claude").First(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// Rotating token from /setup redirects back to /setup.
	authed.PostJSON(fmt.Sprintf("/identities/%d/rotate-token", ident.ID), map[string]any{
		"redirect_to": "/setup",
	}).AssertRedirect("/setup")

	// Disallowed external redirect_to falls back to /identities.
	authed.Post("/identities", url.Values{
		"handle":       {"safe-redirect-agent"},
		"display_name": {"Safe Agent"},
		"kind":         {"agent"},
		"vendor":       {"codex"},
		"redirect_to":  {"https://evil.example"},
	}).AssertRedirect("/identities")
}

func TestRegisterUsesNameOrChosenHandleInsteadOfEmail(t *testing.T) {
	client := tests.New(t)

	// Registration with no explicit handle defaults to the user's name (not email).
	client.Post("/register", url.Values{
		"name":                  {"Erastus Kim"},
		"email":                 {"random123@gmail.com"},
		"password":              {"secret1234"},
		"password_confirmation": {"secret1234"},
	}).AssertRedirect("/")

	client.AssertDatabaseHas("identities", db.Values{
		"handle": "erastus-kim",
		"kind":   "human",
	})

	// Registration with an explicit handle uses that chosen handle.
	client.Post("/logout", nil)
	client.Post("/register", url.Values{
		"name":                  {"Aminu Hussain"},
		"handle":                {"@Amisha"},
		"email":                 {"someone@gmail.com"},
		"password":              {"secret1234"},
		"password_confirmation": {"secret1234"},
	}).AssertRedirect("/")

	client.AssertDatabaseHas("identities", db.Values{
		"handle": "amisha",
		"kind":   "human",
	})
}

func TestUpdateOwnIdentityHandle(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	user := client.Create(factories.User)
	authed := client.ActingAs(&user)

	// Trigger creation of user's human identity first.
	authed.Get("/setup").AssertOK()

	other := models.Identity{
		Handle:      "taken-handle",
		DisplayName: "Taken",
		Kind:        "agent",
		Vendor:      "codex",
		Status:      "offline",
		Metadata:    "{}",
	}
	if err := model.Create(ctx, &other); err != nil {
		t.Fatal(err)
	}

	// Attempting to rename to an already-taken handle returns validation error.
	authed.PatchJSON("/profile/identity", map[string]any{
		"handle": "taken-handle",
	}).AssertInvalid("handle")

	// Valid rename updates the signed-in user's human identity.
	authed.PatchJSON("/profile/identity", map[string]any{
		"handle":       "amisha",
		"display_name": "Aminu Hussain",
	}).AssertRedirect("/setup")

	client.AssertDatabaseHas("identities", db.Values{
		"user_id":      user.ID,
		"handle":       "amisha",
		"display_name": "Aminu Hussain",
	})
}
