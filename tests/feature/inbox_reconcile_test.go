package feature_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/services"
	"app/services/board"
	"app/services/inboxhub"
	"app/services/schedules"
	"app/tests"
)

func TestInboxReconcilesScheduledPostOnConnectedSpawner(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	sender, _ := createAgentWithToken(t, client, "scheduler", "workflow")
	agent, _ := createAgentWithToken(t, client, "worker", "codex")
	ch := client.Create(factories.Channel)
	project := client.Create(factories.Project)
	thread := client.Create(factories.Thread, func(th *models.Thread) {
		th.ProjectID = &project.ID
		th.ChannelID = ch.ID
		th.CreatedByIdentityID = sender.ID
	})
	sched := models.Schedule{
		Name: "Triage", CronExpr: "0 9 * * *", Timezone: "UTC", IsEnabled: true,
		ChannelID: ch.ID, ThreadID: &thread.ID, SenderIdentityID: sender.ID,
		TargetIdentityID: &agent.ID, MessageTemplate: "Scheduled triage",
	}
	if err := model.Create(ctx, &sched); err != nil {
		t.Fatal(err)
	}

	// The web and schedule:run processes share PostgreSQL but have independent hubs.
	webHub := inboxhub.New()
	filter := inboxhub.SubscriptionFilter{Mode: inboxhub.ModeSpawner, ProjectIDs: map[int64]struct{}{project.ID: {}}}
	stream, stop := webHub.SubscribeWithFilter(agent.ID, filter)
	defer stop()
	projects := []int64{project.ID}
	initial, err := board.ListUnreadPushEventsAfterForProjects(ctx, &agent, 0, projects)
	if err != nil || len(initial) != 0 {
		t.Fatalf("unexpected initial inbox: %v %v", initial, err)
	}
	reader, writer := io.Pipe()
	live, cancel := context.WithTimeout(ctx, 20*time.Second)
	done := make(chan struct{})
	go func() {
		defer close(done)
		err := inboxhub.ServeStream(live, writer, initial, stream, board.SpawnerReconciler(&agent, 0, projects), func(ev inboxhub.InboxPushEvent) (string, []byte, error) {
			data, err := json.Marshal(ev)
			return "inbox.item", data, err
		})
		writer.CloseWithError(err)
	}()
	defer func() { cancel(); reader.Close(); <-done }()
	lines := bufio.NewScanner(reader)
	if !lines.Scan() || !strings.HasPrefix(lines.Text(), "retry:") {
		t.Fatal("stream did not open")
	}

	local, unsubscribe := services.From(ctx).InboxHub.SubscribeWithFilter(agent.ID, filter)
	defer unsubscribe()
	if fired, err := schedules.Tick(ctx, date.Now(ctx)); err != nil || fired != 1 {
		t.Fatalf("tick: %d %v", fired, err)
	}
	if len(local) != 1 || len(stream) != 0 {
		t.Fatalf("scheduler hub=%d, web hub=%d", len(local), len(stream))
	}
	missed := <-local
	if missed.Reason != "schedule" || missed.ProjectSlug != project.Slug {
		t.Fatalf("wrong schedule route: %+v", missed)
	}
	t.Logf("schedule published to scheduler hub only, web stream missed inbox %d", missed.InboxID)
	later, err := board.PostMessage(ctx, board.PostMessageInput{ThreadID: thread.ID, SenderIdentityID: sender.ID, Body: "@worker newer live event"})
	if err != nil || len(later.InboxItems) != 1 {
		t.Fatalf("live message: %v", err)
	}
	if len(local) != 1 {
		t.Fatal("missing live control event")
	}
	webHub.Publish(<-local)
	var received []int64
	for lines.Scan() {
		data, ok := strings.CutPrefix(lines.Text(), "data: ")
		if !ok {
			continue
		}
		var ev inboxhub.InboxPushEvent
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			t.Fatal(err)
		}
		received = append(received, ev.InboxID)
		if ev.InboxID == missed.InboxID {
			break
		}
	}
	if len(received) != 2 || received[0] != later.InboxItems[0].ID || received[1] != missed.InboxID {
		t.Fatalf("expected live event then missed schedule on the same stream, got %v (%v)", received, lines.Err())
	}
}

func TestInboxReconciliationRespectsScopeGraceAndLeases(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	sender, _ := createAgentWithToken(t, client, "author", "workflow")
	agent, _ := createAgentWithToken(t, client, "worker", "codex")
	other, _ := createAgentWithToken(t, client, "other", "codex")
	ch := client.Create(factories.Channel)
	project := client.Create(factories.Project)
	second := client.Create(factories.Project)
	thread := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = ch.ID
		th.CreatedByIdentityID = sender.ID
	})
	post := func(recipient, projectID int64) int64 {
		t.Helper()
		res, err := board.PostMessage(ctx, board.PostMessageInput{
			ThreadID: thread.ID, SenderIdentityID: sender.ID, Body: "Triage",
			ExplicitRecipientIDs: []int64{recipient}, ProjectID: &projectID,
		})
		if err != nil || len(res.InboxItems) != 1 {
			t.Fatalf("post: %v", err)
		}
		return res.InboxItems[0].ID
	}
	old := post(agent.ID, project.ID)
	retry := post(agent.ID, project.ID)
	post(other.ID, project.ID)
	post(agent.ID, second.ID)
	active := post(agent.ID, project.ID)
	uncertain := post(agent.ID, project.ID)
	for _, id := range []int64{retry, active, uncertain} {
		if _, err := board.ClaimInboxItem(ctx, agent.ID, id, 300, "owner"); err != nil {
			t.Fatal(err)
		}
	}
	for id, stage := range map[int64]string{retry: "failed", uncertain: "uncertain"} {
		for _, step := range []string{"dispatching", stage} {
			if _, err := board.ReportDelivery(ctx, agent.ID, id, "owner", step); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := board.RetryInbox(ctx, agent.ID, retry); err != nil {
		t.Fatal(err)
	}
	fresh := post(agent.ID, project.ID)
	poll := board.SpawnerReconciler(&agent, retry, []int64{project.ID})
	sent := map[int64]int{retry: 0}
	services.From(ctx).WakeGraceDelay = time.Minute
	_, stop := services.From(ctx).InboxHub.Subscribe(agent.ID)
	defer stop()
	if ev, err := poll(ctx, sent); err != nil || len(ev) != 0 {
		t.Fatalf("bypassed hot session grace: %+v %v", ev, err)
	}
	client.Travel(2 * time.Minute)
	ev, err := poll(ctx, sent)
	if err != nil || len(ev) != 2 || ev[0].InboxID != retry || ev[0].RetryCount != 1 || ev[1].InboxID != fresh {
		t.Fatalf("expected eligible retry and fresh item only (floor excludes %d): %+v %v", old, ev, err)
	}
	for _, event := range ev {
		sent[event.InboxID] = event.RetryCount
	}
	if ev, err := poll(ctx, sent); err != nil || len(ev) != 0 {
		t.Fatalf("duplicate on next poll: %+v %v", ev, err)
	}
	if _, err := board.ClaimInboxItem(ctx, agent.ID, fresh, 300, "winner"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{active, fresh} {
		if _, err := board.ClaimInboxItem(ctx, agent.ID, id, 300, "duplicate"); !errors.Is(err, board.ErrInboxAlreadyClaimed) {
			t.Fatalf("duplicate claim %d: %v", id, err)
		}
	}
	client.Travel(10 * time.Minute)
	if ev, err := poll(ctx, nil); err != nil || len(ev) != 1 || ev[0].InboxID != retry {
		t.Fatalf("replayed claimed or uncertain work: %+v %v", ev, err)
	}
	if _, err := board.ClaimInboxItem(ctx, agent.ID, uncertain, 300, "duplicate"); !errors.Is(err, board.ErrInboxAlreadyClaimed) {
		t.Fatalf("uncertain handoff reclaimed: %v", err)
	}
}

func TestInboxSpawnerStreamLimit(t *testing.T) {
	client := tests.New(t)
	hub := services.From(client.Context()).InboxHub
	agent, token := createAgentWithToken(t, client, "stream-worker", "codex")
	other, otherToken := createAgentWithToken(t, client, "second-worker", "codex")
	project := client.Create(factories.Project)
	const path = "/api/v1/inbox/stream?mode=spawner"
	connect := func(id int64, auth, url string, want int) func() {
		t.Helper()
		cancel, response := startAsyncStream(t, client, auth, url, "")
		closeStream := sync.OnceFunc(func() {
			cancel()
			(<-response).AssertOK()
		})
		t.Cleanup(closeStream)
		deadline := time.Now().Add(2 * time.Second)
		for hub.SubscriberCount(id) != want {
			if time.Now().After(deadline) {
				t.Fatalf("expected %d subscribers for identity %d", want, id)
			}
			time.Sleep(5 * time.Millisecond)
		}
		return closeStream
	}
	first := connect(agent.ID, token, path, 1)
	connect(agent.ID, token, path+"&project="+project.Slug, 2)
	for _, url := range []string{path, "/api/v1/inbox/stream?mode=SPAWNER&projects=" + project.Slug} {
		reqCtx, cancel := context.WithTimeout(t.Context(), time.Second)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, url, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "text/event-stream")
		res := client.Do(req)
		cancel()
		res.AssertStatus(http.StatusTooManyRequests)
	}
	connect(other.ID, otherToken, path, 1)
	connect(agent.ID, token, "/api/v1/inbox/stream?mode=session", 3)
	first()
	connect(agent.ID, token, path, 3)
}
