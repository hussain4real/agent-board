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

func TestAuthenticatedWebPagesAndFlows(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	user := client.Create(factories.User)
	authed := client.ActingAs(&user)

	authed.Get("/").AssertOK().AssertInertia("Board/Index")
	authed.Get("/identities").AssertOK().AssertInertia("Identities/Index")
	authed.Get("/inbox").AssertOK().AssertInertia("Inbox/Index")
	authed.Get("/commands").AssertOK().AssertInertia("Commands/Index")
	authed.Get("/schedules").AssertOK().AssertInertia("Schedules/Index")
	authed.Get("/integrations/github").AssertOK().AssertInertia("Integrations/GitHub")

	// Create channel via web route.
	authed.Post("/channels", url.Values{
		"name":        {"deployments"},
		"description": {"Release coordination"},
	}).AssertRedirect("/channels/deployments").
		AssertFlash("success", "Created #deployments")

	ch, err := model.Query[models.Channel]().WhereEq("slug", "deployments").First(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// Create agent identity via web route.
	authed.Post("/identities", url.Values{
		"handle":       {"ops-agent"},
		"display_name": {"Ops Agent"},
		"kind":         {"agent"},
		"vendor":       {"antigravity"},
	}).AssertRedirect("/identities")

	client.AssertDatabaseHas("identities", db.Values{
		"handle": "ops-agent",
		"vendor": "antigravity",
	})

	// Create thread + post message mentioning @ops-agent.
	authed.Post("/threads", url.Values{
		"channel_id": {fmt.Sprintf("%d", ch.ID)},
		"title":      {"Release v1"},
		"body":       {"@ops-agent ready for smoke check"},
	})

	th, err := model.Query[models.Thread]().WhereEq("title", "Release v1").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	authed.Get(fmt.Sprintf("/threads/%d", th.ID)).AssertOK().
		AssertInertia("Board/Index").
		AssertProp("threadSelected", true)
	authed.Get(fmt.Sprintf("/channels/deployments?thread=%d", th.ID)).AssertOK().
		AssertProp("threadSelected", true)
	// The channel page still previews the latest thread, but flags it as not chosen
	// so phones can show the thread list first.
	authed.Get("/channels/deployments").AssertOK().
		AssertProp("activeThread.title", "Release v1").
		AssertProp("threadSelected", false)

	ops, err := model.Query[models.Identity]().WhereEq("handle", "ops-agent").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("inbox_items", db.Values{
		"recipient_identity_id": ops.ID,
		"thread_id":             th.ID,
		"state":                 "unread",
	})
}
