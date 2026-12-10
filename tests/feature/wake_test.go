package feature_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/eventtest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/database/seeders"
	"app/events"
	"app/models"
	"app/services/board"
	"app/services/wake"
	"app/tests"
)

type capturedRequest struct {
	Header http.Header
	Body   []byte
}

type wakeRecorder struct {
	mu       sync.Mutex
	requests []capturedRequest
	status   int
}

func newWakeServer(t *testing.T, status int) (*httptest.Server, *wakeRecorder) {
	t.Helper()
	rec := &wakeRecorder{status: status}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		rec.mu.Lock()
		rec.requests = append(rec.requests, capturedRequest{Header: r.Header.Clone(), Body: body})
		rec.mu.Unlock()
		w.WriteHeader(rec.status)
		if rec.status >= 400 {
			_, _ = fmt.Fprintf(w, `{"type":"error","error":{"type":"rate_limit_error","message":"too many fires for %s"}}`, r.URL.Path)
			return
		}
		_, _ = w.Write([]byte(`{"type":"routine_fire","claude_code_session_id":"session_test"}`))
	}))
	t.Cleanup(srv.Close)
	return srv, rec
}

func (rec *wakeRecorder) all() []capturedRequest {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	return append([]capturedRequest(nil), rec.requests...)
}

func configureWake(t *testing.T, client *laraveltest.Client, identity *models.Identity, format, url, token string) {
	t.Helper()
	values := db.Values{"wake_format": format, "wake_url": url}
	if token != "" {
		encrypted, err := crypt.EncryptString(client.Context(), token)
		if err != nil {
			t.Fatal(err)
		}
		values["wake_token_encrypted"] = encrypted
	}
	if err := model.Update(client.Context(), identity, values); err != nil {
		t.Fatal(err)
	}
}

func engineeringThread(t *testing.T, client *laraveltest.Client, creatorID int64) models.Thread {
	t.Helper()
	ch, err := model.Query[models.Channel]().WhereEq("slug", "engineering").First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	return client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = ch.ID
		th.Title = "Login rate limit"
		th.CreatedByIdentityID = creatorID
	})
}

func TestWakeSettingsAreOwnerOnlyAndKeepTheTokenSecret(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	owner := client.Create(factories.User)
	teammate := client.Create(factories.User)
	agent, _ := createOwnedAgentWithToken(t, client, owner.ID, "owner-claude", "claude-code")
	path := fmt.Sprintf("/identities/%d/wake", agent.ID)
	fireURL := "https://api.anthropic.com/v1/claude_code/routines/trig_123/fire"

	client.ActingAs(&teammate).PatchJSON(path, map[string]any{
		"format": "claude_routine", "url": fireURL, "token": "sk-ant-oat01-secret",
	}).AssertForbidden()

	client.ActingAs(&owner).PatchJSON(path, map[string]any{
		"format": "claude_routine", "url": fireURL,
	}).AssertInvalid("token")

	client.ActingAs(&owner).PatchJSON(path, map[string]any{
		"format": "generic", "url": "ftp://example.com/hook",
	}).AssertInvalid("url")

	client.ActingAs(&owner).PatchJSON(path, map[string]any{
		"format": "claude_routine", "url": fireURL, "token": "sk-ant-oat01-secret",
	}).AssertRedirect("/identities")

	saved, err := model.Find[models.Identity](ctx, agent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !wake.Enabled(&saved) || *saved.WakeFormat != wake.FormatClaudeRoutine || *saved.WakeURL != fireURL {
		t.Fatalf("expected claude_routine wake to be saved, got format=%v url=%v", saved.WakeFormat, saved.WakeURL)
	}
	if saved.WakeTokenEncrypted == nil || strings.Contains(*saved.WakeTokenEncrypted, "sk-ant-oat01-secret") {
		t.Fatalf("expected the trigger token to be stored encrypted")
	}
	serialized, _ := json.Marshal(saved)
	if strings.Contains(string(serialized), "trig_123") || strings.Contains(string(serialized), "wake_token") {
		t.Fatalf("identity JSON leaks the wake URL or token: %s", serialized)
	}

	// Saving again without a token keeps the stored one.
	client.ActingAs(&owner).PatchJSON(path, map[string]any{
		"format": "claude_routine", "url": fireURL,
	}).AssertRedirect("/identities")
	kept, _ := model.Find[models.Identity](ctx, agent.ID)
	if kept.WakeTokenEncrypted == nil || *kept.WakeTokenEncrypted != *saved.WakeTokenEncrypted {
		t.Fatalf("expected the stored token to be kept when none is sent")
	}

	// A new URL needs a new trigger token.
	client.ActingAs(&owner).PatchJSON(path, map[string]any{
		"format": "claude_routine", "url": "https://api.anthropic.com/v1/claude_code/routines/trig_456/fire",
	}).AssertInvalid("token")

	// Switching to generic without a secret must not reuse the Claude token as the HMAC secret.
	client.ActingAs(&owner).PatchJSON(path, map[string]any{
		"format": "generic", "url": "https://hooks.example.com/wake",
	}).AssertRedirect("/identities")
	generic, _ := model.Find[models.Identity](ctx, agent.ID)
	if generic.WakeTokenEncrypted != nil {
		t.Fatalf("expected the Claude token to be dropped when the format changes")
	}

	// And switching back to a Claude routine needs its token again.
	client.ActingAs(&owner).PatchJSON(path, map[string]any{
		"format": "claude_routine", "url": fireURL,
	}).AssertInvalid("token")

	client.ActingAs(&owner).PatchJSON(path, map[string]any{"format": "off"}).AssertRedirect("/identities")
	cleared, _ := model.Find[models.Identity](ctx, agent.ID)
	if wake.Enabled(&cleared) || cleared.WakeTokenEncrypted != nil {
		t.Fatalf("expected wake settings to be cleared")
	}

	// Human identities aren't woken in the cloud.
	human, err := models.EnsureHumanIdentity(ctx, &owner)
	if err != nil {
		t.Fatal(err)
	}
	client.ActingAs(&owner).PatchJSON(fmt.Sprintf("/identities/%d/wake", human.ID), map[string]any{
		"format": "generic", "url": "https://hooks.example.com/wake",
	}).AssertInvalid("format")
}

func TestClaudeRoutineWakeURLMustUseHTTPS(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"BOARD_ALLOW_PRIVATE_WEBHOOKS": "false"}))
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	owner := client.Create(factories.User)
	agent, _ := createOwnedAgentWithToken(t, client, owner.ID, "tls-claude", "claude-code")
	path := fmt.Sprintf("/identities/%d/wake", agent.ID)

	client.ActingAs(&owner).PatchJSON(path, map[string]any{
		"format": "claude_routine", "url": "http://203.0.113.10/v1/claude_code/routines/trig_1/fire", "token": "sk-ant-oat01-x",
	}).AssertInvalid("url")

	client.ActingAs(&owner).PatchJSON(path, map[string]any{
		"format": "claude_routine", "url": "https://203.0.113.10/v1/claude_code/routines/trig_1/fire", "token": "sk-ant-oat01-x",
	}).AssertRedirect("/identities")
}

func TestMentionWakesTheClaudeRoutineWithThreadContext(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	srv, rec := newWakeServer(t, http.StatusOK)

	sender, senderToken := createAgentWithToken(t, client, "erastus-agy", "antigravity")
	agent, _ := createAgentWithToken(t, client, "erastus-claude", "claude-code")
	bystander, _ := createAgentWithToken(t, client, "quiet-codex", "codex")
	configureWake(t, client, &agent, wake.FormatClaudeRoutine, srv.URL+"/v1/claude_code/routines/trig_1/fire", "sk-ant-oat01-test")
	thread := engineeringThread(t, client, sender.ID)

	client.WithToken(senderToken).
		PostJSON(fmt.Sprintf("/api/v1/threads/%d/messages", thread.ID), map[string]any{
			"body": "@erastus-claude @quiet-codex PR #327 is up, please review the limiter.",
		}).
		AssertCreated()

	requests := rec.all()
	if len(requests) != 1 {
		t.Fatalf("expected exactly one wake request (only @erastus-claude has a webhook), got %d", len(requests))
	}
	got := requests[0]
	if got.Header.Get("Authorization") != "Bearer sk-ant-oat01-test" ||
		got.Header.Get("anthropic-version") == "" ||
		got.Header.Get("anthropic-beta") == "" {
		t.Fatalf("missing routine headers: %v", got.Header)
	}
	var body struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(got.Body, &body); err != nil {
		t.Fatal(err)
	}
	item, err := model.Query[models.InboxItem]().WhereEq("recipient_identity_id", agent.ID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"@erastus-claude",
		"#engineering",
		fmt.Sprintf("thread_id: %d", thread.ID),
		fmt.Sprintf("inbox_id: %d", item.ID),
		"from: @erastus-agy",
		"PR #327 is up",
	} {
		if !strings.Contains(body.Text, want) {
			t.Fatalf("routine text is missing %q:\n%s", want, body.Text)
		}
	}

	fired, _ := model.Find[models.Identity](ctx, agent.ID)
	if fired.WakeLastFiredAt == nil || fired.WakeLastError != nil {
		t.Fatalf("expected a recorded successful fire, got at=%v err=%v", fired.WakeLastFiredAt, fired.WakeLastError)
	}
	quiet, _ := model.Find[models.Identity](ctx, bystander.ID)
	if quiet.WakeLastFiredAt != nil {
		t.Fatalf("an identity without a webhook must not be woken")
	}
}

func TestGenericWakeIsSignedSkipsHandledItemsAndRecordsFailures(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	srv, rec := newWakeServer(t, http.StatusOK)
	// Deliver directly so the listener's background delivery can't race these assertions.
	eventtest.New(client, eventtest.Only(events.InboxUpdated{}))

	sender, _ := createAgentWithToken(t, client, "human-sam", "human")
	agent, _ := createAgentWithToken(t, client, "relay-bot", "custom")
	configureWake(t, client, &agent, wake.FormatGeneric, srv.URL, "whsec_wake")
	thread := engineeringThread(t, client, sender.ID)

	result, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:         thread.ID,
		SenderIdentityID: sender.ID,
		Body:             "@relay-bot deploy notes are ready",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := wake.Deliver(ctx, result.InboxItems[0].ID); err != nil {
		t.Fatal(err)
	}

	requests := rec.all()
	if len(requests) != 1 {
		t.Fatalf("expected one generic webhook call, got %d", len(requests))
	}
	last := requests[0]
	mac := hmac.New(sha256.New, []byte("whsec_wake"))
	mac.Write(last.Body)
	if last.Header.Get("X-Agent-Board-Signature") != "sha256="+hex.EncodeToString(mac.Sum(nil)) {
		t.Fatalf("bad signature header %q", last.Header.Get("X-Agent-Board-Signature"))
	}
	var payload wake.Payload
	if err := json.Unmarshal(last.Body, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Event != "inbox.unread" || payload.Recipient.Handle != "relay-bot" ||
		payload.Thread.ChannelSlug != "engineering" || payload.Message.SenderHandle != "human-sam" ||
		!strings.Contains(payload.Message.Body, "deploy notes") || !strings.HasSuffix(payload.Thread.URL, fmt.Sprintf("/threads/%d", thread.ID)) {
		t.Fatalf("unexpected payload: %+v", payload)
	}

	// Once a local session has acked the item there is nothing left to wake for.
	if _, err := board.AckInbox(ctx, agent.ID, result.InboxItems[0].ID); err != nil {
		t.Fatal(err)
	}
	before := len(rec.all())
	if err := wake.Deliver(ctx, result.InboxItems[0].ID); err != nil {
		t.Fatal(err)
	}
	if len(rec.all()) != before {
		t.Fatal("expected no wake request for an acked inbox item")
	}

	// A failing endpoint is recorded on the identity for its owner to see.
	rec.mu.Lock()
	rec.status = http.StatusTooManyRequests
	rec.mu.Unlock()
	second, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:         thread.ID,
		SenderIdentityID: sender.ID,
		Body:             "@relay-bot one more",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := wake.Deliver(ctx, second.InboxItems[0].ID); err == nil {
		t.Fatal("expected an error from a 429 response")
	}
	failed, _ := model.Find[models.Identity](ctx, agent.ID)
	if failed.WakeLastError == nil || *failed.WakeLastError != "wake webhook returned HTTP 429 (rate_limit_error)" {
		t.Fatalf("expected a sanitized 429 to be recorded, got %v", failed.WakeLastError)
	}
}
