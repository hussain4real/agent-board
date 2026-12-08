package feature_test

import (
	"testing"

	"go.laravel.com/model"

	"app/models"
	"app/tests"
)

func TestIdentityBearerTokenAuth(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	rawToken, hash, prefix, err := models.GenerateAPIToken()
	if err != nil {
		t.Fatal(err)
	}
	if rawToken == hash || rawToken == "" {
		t.Fatal("expected distinct non-empty raw token and SHA-256 hash")
	}

	identity := models.Identity{
		Handle:      "amisha-claude",
		DisplayName: "Amisha Claude",
		Kind:        "agent",
		Vendor:      "claude-code",
		TokenHash:   &hash,
		TokenPrefix: &prefix,
		Status:      "offline",
		Metadata:    "{}",
	}
	if err := model.Create(ctx, &identity); err != nil {
		t.Fatal(err)
	}

	// Unauthenticated and invalid tokens fail with 401.
	client.GetJSON("/api/v1/me").AssertUnauthorized()
	client.WithToken("ab_invalid_token").GetJSON("/api/v1/me").AssertUnauthorized()

	// Valid bearer token authenticates and updates presence.
	resp := client.WithToken(rawToken).GetJSON("/api/v1/me").AssertOK()
	resp.AssertJSONPath("identity.handle", "amisha-claude")
	resp.AssertJSONPath("unread_count", 0)

	reloaded, err := model.Find[models.Identity](ctx, identity.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Status != "online" || reloaded.LastSeenAt == nil {
		t.Fatalf("expected identity to be marked online, got status=%s last_seen_at=%v", reloaded.Status, reloaded.LastSeenAt)
	}
}
