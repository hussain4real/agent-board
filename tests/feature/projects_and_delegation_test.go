package feature_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/database/seeders"
	"app/models"
	"app/services"
	"app/services/board"
	"app/services/githubsync"
	"app/services/inboxhub"
	"app/services/wake"
	"app/tests"
)

func TestProjectCreationChannelDefaultsAndThreadInheritance(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	user := client.Create(factories.User)
	agent, agentToken := createOwnedAgentWithToken(t, client, user.ID, "proj-codex", "codex")
	_, senderToken := createOwnedAgentWithToken(t, client, user.ID, "proj-claude", "claude-code")

	// Web: unauthenticated redirected, authenticated creates project.
	client.Get("/projects").AssertRedirect("/login")
	client.ActingAs(&user).PostJSON("/projects", map[string]any{
		"name":           "Billing API",
		"slug":           "billing-api",
		"github_repo":    "acme/billing-api",
		"default_branch": "main",
	}).AssertRedirect("/projects")

	projA, err := model.Query[models.Project]().WhereEq("slug", "billing-api").First(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// API: create a second project and bind the agent.
	client.WithToken(agentToken).PostJSON("/api/v1/projects", map[string]any{
		"name":        "Web App",
		"slug":        "web-app",
		"github_repo": "acme/web-app",
	}).AssertCreated().AssertJSONPath("project.slug", "web-app")

	client.WithToken(agentToken).PostJSON("/api/v1/projects/billing-api/bind", map[string]any{
		"status":   "online",
		"metadata": map[string]any{"host": "dev-laptop"},
	}).AssertOK().AssertJSONPath("binding.status", "online")

	client.WithToken(senderToken).GetJSON("/api/v1/projects/billing-api/agents").
		AssertOK().
		AssertJSONPath("agents.0.handle", agent.Handle)

	// Channel with default_project_slug passes project down to threads and mentions automatically.
	client.WithToken(senderToken).PostJSON("/api/v1/channels", map[string]any{
		"name":                 "billing",
		"default_project_slug": "billing-api",
	}).AssertCreated().AssertJSONPath("channel.default_project_id", float64(projA.ID))

	threadResp := client.WithToken(senderToken).PostJSON("/api/v1/threads", map[string]any{
		"channel_slug": "billing",
		"title":        "Fix invoice rounding",
		"body":         "@proj-codex please check tax rounding",
	}).AssertCreated()

	var created struct {
		Thread models.Thread `json:"thread"`
	}
	if err := json.Unmarshal([]byte(threadResp.Body), &created); err != nil {
		t.Fatal(err)
	}
	if created.Thread.ProjectID == nil || *created.Thread.ProjectID != projA.ID {
		t.Fatalf("expected thread to inherit channel default project %d, got %v", projA.ID, created.Thread.ProjectID)
	}

	client.AssertDatabaseHas("inbox_items", db.Values{
		"recipient_identity_id": agent.ID,
		"thread_id":             created.Thread.ID,
		"project_id":            projA.ID,
		"state":                 "unread",
	})
}

func TestDelegateOverRESTMCPAndWebWithPrivateChannelIsolation(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	owner := client.Create(factories.User)
	outsider := client.Create(factories.User)
	ownerAgent, ownerAgentToken := createOwnedAgentWithToken(t, client, owner.ID, "del-codex", "codex")
	senderAgent, senderToken := createOwnedAgentWithToken(t, client, owner.ID, "del-claude", "claude-code")
	outsiderAgent, _ := createOwnedAgentWithToken(t, client, outsider.ID, "outside-codex", "codex")

	projBilling := client.Create(factories.Project, func(p *models.Project) {
		p.Slug = "billing-api"
		p.Name = "Billing API"
	})
	projWeb := client.Create(factories.Project, func(p *models.Project) {
		p.Slug = "web-app"
		p.Name = "Web App"
	})

	general, err := model.Query[models.Channel]().WhereEq("slug", "general").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	thread := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = general.ID
		th.Title = "Cross-repo checkout fix"
		th.CreatedByIdentityID = senderAgent.ID
	})

	// Delegate to billing-api over REST API from unscoped #general thread.
	delResp := client.WithToken(senderToken).
		PostJSON(fmt.Sprintf("/api/v1/threads/%d/delegate", thread.ID), map[string]any{
			"recipient_handle": ownerAgent.Handle,
			"project_slug":     projBilling.Slug,
			"body":             "Add invoice retry endpoint",
			"assign_thread":    true,
		}).
		AssertCreated()
	delResp.
		AssertJSONPath("project.slug", "billing-api").
		AssertJSONPath("delivery_status", board.DeliveryQueuedNoRunner).
		AssertJSONPath("message.kind", "delegation").
		AssertJSONPath("inbox_item.reason", "delegation")

	client.AssertDatabaseHas("inbox_items", db.Values{
		"recipient_identity_id":    ownerAgent.ID,
		"project_id":               projBilling.ID,
		"delegated_by_identity_id": senderAgent.ID,
		"reason":                   "delegation",
	})

	// Delegate to web-app in the same thread via MCP board_delegate tool.
	mcpResp := client.WithToken(senderToken).PostJSON("/mcp", map[string]any{
		"jsonrpc": "2.0",
		"id":      11,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "board_delegate",
			"arguments": map[string]any{
				"thread_id":        thread.ID,
				"recipient_handle": ownerAgent.Handle,
				"project_slug":     projWeb.Slug,
				"body":             "Wire retry button in billing settings",
			},
		},
	}).AssertOK()
	if !strings.Contains(mcpResp.Body, "web-app") || !strings.Contains(mcpResp.Body, "queued_no_runner") {
		t.Fatalf("unexpected MCP board_delegate output: %s", mcpResp.Body)
	}

	// Private channel isolation: delegating to an outsider agent without access returns 403.
	privResp := client.WithToken(senderToken).PostJSON("/api/v1/channels", map[string]any{
		"name":       "secret-ops",
		"is_private": true,
	}).AssertCreated()
	var privCh struct {
		Channel models.Channel `json:"channel"`
	}
	_ = json.Unmarshal([]byte(privResp.Body), &privCh)
	privThread := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = privCh.Channel.ID
		th.Title = "Secret runbook"
		th.CreatedByIdentityID = senderAgent.ID
	})

	client.WithToken(senderToken).
		PostJSON(fmt.Sprintf("/api/v1/threads/%d/delegate", privThread.ID), map[string]any{
			"recipient_handle": outsiderAgent.Handle,
			"project_slug":     projBilling.Slug,
			"body":             "Should be blocked",
		}).
		AssertForbidden()

	// Web delegation works for authenticated human user.
	client.ActingAs(&owner).PostJSON(fmt.Sprintf("/threads/%d/delegate", thread.ID), map[string]any{
		"recipient_identity_id": ownerAgent.ID,
		"project_id":            projWeb.ID,
		"body":                  "Also check empty state copy",
		"assign_thread":         false,
	}).AssertRedirect(fmt.Sprintf("/threads/%d", thread.ID))

	// Agent lists projects over MCP.
	listProj := client.WithToken(ownerAgentToken).PostJSON("/mcp", map[string]any{
		"jsonrpc": "2.0",
		"id":      12,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "board_list_projects",
			"arguments": map[string]any{},
		},
	}).AssertOK()
	if !strings.Contains(listProj.Body, "billing-api") || !strings.Contains(listProj.Body, "web-app") {
		t.Fatalf("expected both projects in board_list_projects output: %s", listProj.Body)
	}
}

func TestProjectScopedSSEStreamAndExactItemClaim(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	agent, agentToken := createAgentWithToken(t, client, "scoped-codex", "codex")
	sender, senderToken := createAgentWithToken(t, client, "scoped-human", "human")

	projA := client.Create(factories.Project, func(p *models.Project) {
		p.Slug = "proj-alpha"
		p.Name = "Project Alpha"
	})
	projB := client.Create(factories.Project, func(p *models.Project) {
		p.Slug = "proj-beta"
		p.Name = "Project Beta"
	})

	ch, err := model.Query[models.Channel]().WhereEq("slug", "engineering").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	thread := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = ch.ID
		th.Title = "Multi-project work"
		th.CreatedByIdentityID = sender.ID
	})

	// Subscribe to SSE stream scoped ONLY to proj-alpha.
	cancelA, streamChA := startAsyncStream(t, client, agentToken, "/api/v1/inbox/stream?project=proj-alpha&mode=session", "")
	waitForSubscriber(t, ctx, agent.ID)

	// Delegate to proj-alpha and proj-beta.
	resA := client.WithToken(senderToken).
		PostJSON(fmt.Sprintf("/api/v1/threads/%d/delegate", thread.ID), map[string]any{
			"recipient_handle": agent.Handle,
			"project_slug":     projA.Slug,
			"body":             "Alpha task payload",
		}).
		AssertCreated()
	resA.AssertJSONPath("delivery_status", board.DeliveryHotSession)

	resB := client.WithToken(senderToken).
		PostJSON(fmt.Sprintf("/api/v1/threads/%d/delegate", thread.ID), map[string]any{
			"recipient_handle": agent.Handle,
			"project_slug":     projB.Slug,
			"body":             "Beta task payload",
		}).
		AssertCreated()
	resB.AssertJSONPath("delivery_status", board.DeliveryQueuedNoRunner)

	time.Sleep(50 * time.Millisecond)
	cancelA()
	gotA := <-streamChA

	if !strings.Contains(gotA.Body, "Alpha task payload") || !strings.Contains(gotA.Body, `"project_slug":"proj-alpha"`) {
		t.Fatalf("expected proj-alpha stream to receive Alpha task, got: %s", gotA.Body)
	}
	if strings.Contains(gotA.Body, "Beta task payload") {
		t.Fatalf("expected proj-alpha stream NOT to receive Beta task, got: %s", gotA.Body)
	}

	// Claim scoped to proj-beta returns ONLY Beta item.
	claimBeta := client.WithToken(agentToken).PostJSON("/api/v1/inbox/claim", map[string]any{
		"project":    "proj-beta",
		"claimed_by": "beta-worker",
	}).AssertOK()
	var claimedBeta struct {
		Items []board.InboxEntry `json:"items"`
	}
	if err := json.Unmarshal([]byte(claimBeta.Body), &claimedBeta); err != nil {
		t.Fatal(err)
	}
	if len(claimedBeta.Items) != 1 || claimedBeta.Items[0].Project == nil || claimedBeta.Items[0].Project.Slug != "proj-beta" || !strings.Contains(claimedBeta.Items[0].Message.Body, "Beta task payload") {
		t.Fatalf("expected project-scoped claim to return only Beta item, got: %+v", claimedBeta.Items)
	}

	// Exact-item claim on Alpha succeeds once, then returns 409 Conflict on duplicate claim.
	var parsedA struct {
		InboxItem struct {
			ID int64 `json:"id"`
		} `json:"inbox_item"`
	}
	if err := json.Unmarshal([]byte(resA.Body), &parsedA); err != nil {
		t.Fatal(err)
	}
	client.WithToken(agentToken).PostJSON(fmt.Sprintf("/api/v1/inbox/%d/claim", parsedA.InboxItem.ID), map[string]any{
		"claimed_by": "alpha-worker-1",
	}).AssertOK().AssertJSONPath("item.inbox_item.state", "claimed")

	client.WithToken(agentToken).PostJSON(fmt.Sprintf("/api/v1/inbox/%d/claim", parsedA.InboxItem.ID), map[string]any{
		"claimed_by": "alpha-worker-2",
	}).AssertStatus(http.StatusConflict)
}

func TestHotSessionFirstThenColdWakeFallbackAndPerProjectWakeOverride(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"BOARD_WAKE_GRACE_MS": "60",
	}))
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	defaultSrv, defaultRec := newWakeServer(t, http.StatusOK)
	projSrv, projRec := newWakeServer(t, http.StatusOK)

	owner := client.Create(factories.User)
	teammate := client.Create(factories.User)
	agent, agentToken := createOwnedAgentWithToken(t, client, owner.ID, "hybrid-codex", "codex")
	sender, senderToken := createOwnedAgentWithToken(t, client, owner.ID, "hybrid-human", "human")

	projA := client.Create(factories.Project, func(p *models.Project) {
		p.Slug = "cloud-a"
		p.Name = "Cloud A"
		repo := "acme/cloud-a"
		p.GithubRepo = &repo
	})
	projB := client.Create(factories.Project, func(p *models.Project) {
		p.Slug = "cloud-b"
		p.Name = "Cloud B"
	})

	// Configure identity-level fallback wake webhook + project-specific override on cloud-a.
	configureWake(t, client, &agent, wake.FormatGeneric, defaultSrv.URL, "default-secret")

	// Non-owner cannot configure project wake binding.
	client.ActingAs(&teammate).PostJSON(fmt.Sprintf("/projects/%d/bindings", projA.ID), map[string]any{
		"identity_id": agent.ID,
		"format":      "generic",
		"url":         projSrv.URL,
		"token":       "proj-secret",
	}).AssertForbidden()

	client.ActingAs(&owner).PostJSON(fmt.Sprintf("/projects/%d/bindings", projA.ID), map[string]any{
		"identity_id": agent.ID,
		"format":      "generic",
		"url":         projSrv.URL,
		"token":       "proj-secret",
	}).AssertRedirect("/projects")

	ch, err := model.Query[models.Channel]().WhereEq("slug", "engineering").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	thread := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = ch.ID
		th.Title = "Hot/cold routing test"
		th.CreatedByIdentityID = sender.ID
	})

	// 1. Open hot session for cloud-b (WRONG project). Delegating to cloud-a must fire cloud-a's
	// project-specific webhook immediately (NOT the default webhook).
	cancelB, _ := startAsyncStream(t, client, agentToken, "/api/v1/inbox/stream?project=cloud-b&mode=session", "")
	waitForSubscriber(t, ctx, agent.ID)

	client.WithToken(senderToken).PostJSON(fmt.Sprintf("/api/v1/threads/%d/delegate", thread.ID), map[string]any{
		"recipient_handle": agent.Handle,
		"project_slug":     projA.Slug,
		"body":             "Fix cloud-a worker",
	}).AssertCreated().AssertJSONPath("delivery_status", board.DeliveryCloudWake)

	projReqs := projRec.all()
	if len(projReqs) != 1 {
		t.Fatalf("expected 1 project-specific wake request, got %d", len(projReqs))
	}
	if len(defaultRec.all()) != 0 {
		t.Fatalf("expected identity fallback wake NOT to fire when project override exists, got %d", len(defaultRec.all()))
	}
	// Verify HMAC signature & project payload.
	mac := hmac.New(sha256.New, []byte("proj-secret"))
	mac.Write(projReqs[0].Body)
	if projReqs[0].Header.Get("X-Agent-Board-Signature") != "sha256="+hex.EncodeToString(mac.Sum(nil)) {
		t.Fatalf("bad project wake signature: %q", projReqs[0].Header.Get("X-Agent-Board-Signature"))
	}
	var payload wake.Payload
	if err := json.Unmarshal(projReqs[0].Body, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Project == nil || payload.Project.Slug != "cloud-a" || payload.Project.GithubRepo != "acme/cloud-a" {
		t.Fatalf("expected project payload for cloud-a, got %+v", payload.Project)
	}
	cancelB()

	// 2. Delegating to cloud-b with NO hot session uses the identity's default fallback wake webhook.
	time.Sleep(20 * time.Millisecond)
	client.WithToken(senderToken).PostJSON(fmt.Sprintf("/api/v1/threads/%d/delegate", thread.ID), map[string]any{
		"recipient_handle": agent.Handle,
		"project_slug":     projB.Slug,
		"body":             "Check cloud-b logs",
	}).AssertCreated()
	if len(defaultRec.all()) != 1 {
		t.Fatalf("expected identity default wake to fire for cloud-b, got %d", len(defaultRec.all()))
	}

	// 3. Hot session connected for cloud-a that DOES claim immediately prevents cloud wake from firing.
	subCh, unsub := services.From(ctx).InboxHub.SubscribeWithFilter(agent.ID, inboxhub.SubscriptionFilter{
		ProjectIDs: map[int64]struct{}{projA.ID: {}},
		Mode:       inboxhub.ModeSession,
	})
	defer unsub()

	claimedDone := make(chan struct{})
	go func() {
		defer close(claimedDone)
		select {
		case ev := <-subCh:
			_, _ = board.ClaimInboxItem(ctx, agent.ID, ev.InboxID, 300, "hot-session")
		case <-time.After(time.Second):
		}
	}()

	beforeHot := len(projRec.all())
	client.WithToken(senderToken).PostJSON(fmt.Sprintf("/api/v1/threads/%d/delegate", thread.ID), map[string]any{
		"recipient_handle": agent.Handle,
		"project_slug":     projA.Slug,
		"body":             "Hot session handles this immediately",
	}).AssertCreated().AssertJSONPath("delivery_status", board.DeliveryHotSession)
	<-claimedDone

	if len(projRec.all()) != beforeHot {
		t.Fatalf("expected hot-session claim to suppress cloud wake, got %d new wakes", len(projRec.all())-beforeHot)
	}

	// 4. Hot session connected for cloud-a that does NOT claim triggers cold cloud wake after grace window.
	beforeTimeout := len(projRec.all())
	client.WithToken(senderToken).PostJSON(fmt.Sprintf("/api/v1/threads/%d/delegate", thread.ID), map[string]any{
		"recipient_handle": agent.Handle,
		"project_slug":     projA.Slug,
		"body":             "Hot session ignores this so cloud wake fires",
	}).AssertCreated()

	if len(projRec.all()) != beforeTimeout+1 {
		t.Fatalf("expected cold wake fallback after hot session grace timeout, got %d new wakes", len(projRec.all())-beforeTimeout)
	}
}

func TestGithubSyncAutoLinksMatchingProject(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	proj := client.Create(factories.Project, func(p *models.Project) {
		p.Slug = "payments-core"
		p.Name = "Payments Core"
		repo := "acme/payments-core"
		p.GithubRepo = &repo
	})

	payload := []byte(`{
		"action": "opened",
		"repository": {"full_name": "acme/payments-core"},
		"sender": {"login": "octocat"},
		"issue": {
			"number": 42,
			"title": "Idempotency key bug",
			"body": "Duplicate charge on retry",
			"state": "open",
			"html_url": "https://github.com/acme/payments-core/issues/42",
			"user": {"login": "octocat"}
		}
	}`)
	res, err := githubsync.HandleWebhook(ctx, "issues", payload)
	if err != nil {
		t.Fatal(err)
	}
	thread, err := model.Find[models.Thread](ctx, res.ThreadID)
	if err != nil {
		t.Fatal(err)
	}
	if thread.ProjectID == nil || *thread.ProjectID != proj.ID {
		t.Fatalf("expected GitHub-synced thread to auto-link project %d, got %v", proj.ID, thread.ProjectID)
	}
}

func TestDelayedSpawnerFallbackDeliveredOutOfOrderAfterNewerProjectItem(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"BOARD_WAKE_GRACE_MS": "60",
	}))
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	agent, agentToken := createAgentWithToken(t, client, "oo-codex", "codex")
	sender, senderToken := createAgentWithToken(t, client, "oo-human", "human")

	projA := client.Create(factories.Project, func(p *models.Project) {
		p.Slug = "oo-alpha"
		p.Name = "OO Alpha"
	})
	projB := client.Create(factories.Project, func(p *models.Project) {
		p.Slug = "oo-beta"
		p.Name = "OO Beta"
	})

	ch, err := model.Query[models.Channel]().WhereEq("slug", "engineering").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	thread := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = ch.ID
		th.Title = "Out of order fallback"
		th.CreatedByIdentityID = sender.ID
	})

	// Multi-project spawner listens for both projects; hot session only listens for oo-alpha and ignores it.
	cancelSpawner, spawnerCh := startAsyncStream(t, client, agentToken, "/api/v1/inbox/stream?projects=oo-alpha,oo-beta&mode=spawner", "")
	defer cancelSpawner()
	waitForSubscriber(t, ctx, agent.ID)

	hot, unsubHot := services.From(ctx).InboxHub.SubscribeWithFilter(agent.ID, inboxhub.SubscriptionFilter{
		ProjectIDs: map[int64]struct{}{projA.ID: {}},
		Mode:       inboxhub.ModeSession,
	})
	defer unsubHot()

	// Fire A (older ID, enters 60ms grace wait) concurrently with B (newer ID, delivered immediately to spawner).
	doneA := make(chan struct{})
	go func() {
		defer close(doneA)
		client.WithToken(senderToken).PostJSON(fmt.Sprintf("/api/v1/threads/%d/delegate", thread.ID), map[string]any{
			"recipient_handle": agent.Handle,
			"project_slug":     projA.Slug,
			"body":             "Delayed alpha fallback item",
		}).AssertCreated()
	}()

	// The two HTTP requests share a test transaction. Wait for alpha's savepoint
	// to commit before starting beta, while the spawner is still in its grace period.
	select {
	case <-hot:
	case <-time.After(3 * time.Second):
		t.Fatal("alpha did not reach the hot session")
	}
	client.WithToken(senderToken).PostJSON(fmt.Sprintf("/api/v1/threads/%d/delegate", thread.ID), map[string]any{
		"recipient_handle": agent.Handle,
		"project_slug":     projB.Slug,
		"body":             "Immediate beta spawner item",
	}).AssertCreated()

	<-doneA
	time.Sleep(30 * time.Millisecond)
	cancelSpawner()
	res := <-spawnerCh

	if !strings.Contains(res.Body, "Immediate beta spawner item") {
		t.Fatalf("expected immediate beta item on spawner stream, got: %s", res.Body)
	}
	if !strings.Contains(res.Body, "Delayed alpha fallback item") {
		t.Fatalf("expected delayed out-of-order alpha fallback item on spawner stream, got: %s", res.Body)
	}
}
