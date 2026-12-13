package feature_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/database/seeders"
	"app/models"
	"app/services"
	"app/services/board"
	"app/services/inboxhub"
	"app/services/livehub"
	"app/tests"
)

func startAuthedWebStream(t *testing.T, client *laraveltest.Client, user *models.User, path string) (context.CancelFunc, <-chan *webtest.Response) {
	t.Helper()
	streamCtx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(streamCtx, http.MethodGet, path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept", "text/event-stream")
	resCh := make(chan *webtest.Response, 1)
	authed := client.ActingAs(user)
	go func() {
		resCh <- authed.Do(req)
	}()
	return cancel, resCh
}

func TestWebChannelThreadsAndThreadMessagesPaginationAndAroundContext(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	owner := client.Create(factories.User)
	outsider := client.Create(factories.User)
	ownerHuman, err := models.EnsureHumanIdentity(ctx, &owner)
	if err != nil {
		t.Fatal(err)
	}
	replierAgent, _ := createOwnedAgentWithToken(t, client, owner.ID, "p3-replier", "codex")
	pendingAgent, _ := createOwnedAgentWithToken(t, client, owner.ID, "p3-pending", "antigravity")

	pubCh, err := model.Query[models.Channel]().WhereEq("slug", "engineering").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	privCh := models.Channel{
		Slug:            "p3-private-pag",
		Name:            "Phase 3 Private Pagination",
		IsPrivate:       true,
		CreatedByUserID: &owner.ID,
	}
	if err := model.Create(ctx, &privCh); err != nil {
		t.Fatal(err)
	}
	if err := models.EnsureChannelOwner(ctx, privCh.ID, owner.ID); err != nil {
		t.Fatal(err)
	}

	// Create 55 threads in public channel to test default page of 50 + cursor pagination.
	baseTime := time.Now().UTC().Add(-2 * time.Hour)
	for i := 0; i < 55; i++ {
		ts := baseTime.Add(time.Duration(i) * time.Minute)
		th := models.Thread{
			ChannelID:           pubCh.ID,
			Title:               fmt.Sprintf("Paginated thread %02d", i+1),
			Status:              "open",
			CreatedByIdentityID: ownerHuman.ID,
			LastActivityAt:      ts,
		}
		if err := model.Create(ctx, &th); err != nil {
			t.Fatal(err)
		}
	}

	privThread := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = privCh.ID
		th.Title = "Private thread"
		th.CreatedByIdentityID = ownerHuman.ID
	})
	privMsgRes, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:         privThread.ID,
		SenderIdentityID: ownerHuman.ID,
		Body:             fmt.Sprintf("@%s private unread check", pendingAgent.Handle),
		SkipGitHubSync:   true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Unauthenticated checks.
	client.Get("/channels/engineering/threads").AssertRedirect("/login")
	client.GetJSON("/channels/engineering/threads").AssertUnauthorized()
	client.GetJSON(fmt.Sprintf("/threads/%d/messages", privThread.ID)).AssertUnauthorized()

	// Private channel access enforcement.
	outsiderClient := client.ActingAs(&outsider)
	outsiderClient.GetJSON("/channels/p3-private-pag/threads").AssertForbidden()
	outsiderClient.GetJSON(fmt.Sprintf("/threads/%d/messages", privThread.ID)).AssertForbidden()
	outsiderClient.Get(fmt.Sprintf("/threads/%d?around=%d", privThread.ID, privMsgRes.Message.ID)).AssertForbidden()

	// Scoped GROUP BY unread count in shared sidebar props must NOT include private channel unreads for outsider.
	outsiderBoard := outsiderClient.Get("/channels/engineering").AssertOK().AssertInertia("Board/Index")
	type sidebarProp struct {
		UnreadCounts map[string]int `json:"unreadCounts"`
	}
	outsiderSidebar := outsiderBoard.Prop[sidebarProp]("sidebar")
	outsiderThreads := outsiderBoard.Prop[[]models.Thread]("threads")
	outsiderThreadPag := outsiderBoard.Prop[board.ThreadPagination]("threadPagination")
	if got := outsiderSidebar.UnreadCounts[fmt.Sprintf("%d", pendingAgent.ID)]; got != 0 {
		t.Fatalf("expected 0 visible unread count for outsider on private channel item, got %d", got)
	}
	if len(outsiderThreads) != 50 {
		t.Fatalf("expected initial web thread page to return 50 threads, got %d", len(outsiderThreads))
	}
	if !outsiderThreadPag.HasMore || outsiderThreadPag.NextCursor == "" {
		t.Fatalf("expected threadPagination.has_more=true with next_cursor, got %+v", outsiderThreadPag)
	}
	if outsiderThreadPag.TotalCount < 55 {
		t.Fatalf("expected total_count >= 55, got %d", outsiderThreadPag.TotalCount)
	}

	// Fetch page 2 via JSON endpoint and verify zero overlap and exact remaining count.
	page2Res := outsiderClient.GetJSON("/channels/engineering/threads?limit=50&cursor=" + url.QueryEscape(outsiderThreadPag.NextCursor)).AssertOK()
	var page2 board.ThreadPage
	if err := json.Unmarshal([]byte(page2Res.Body), &page2); err != nil {
		t.Fatal(err)
	}
	seenThreads := make(map[int64]bool, len(outsiderThreads))
	for _, th := range outsiderThreads {
		seenThreads[th.ID] = true
	}
	for _, th := range page2.Threads {
		if seenThreads[th.ID] {
			t.Fatalf("duplicate thread ID %d across thread cursor pages", th.ID)
		}
	}
	if int64(len(outsiderThreads)+len(page2.Threads)) != outsiderThreadPag.TotalCount {
		t.Fatalf("expected %d total threads across 2 pages, got %d", outsiderThreadPag.TotalCount, len(outsiderThreads)+len(page2.Threads))
	}
	if page2.Pagination.HasMore {
		t.Fatalf("expected has_more=false on final thread page")
	}

	preview := func(id int64) *models.Thread {
		res := outsiderClient.WithHeader("X-Board-Preview", fmt.Sprint(id)).
			Get("/channels/engineering").ReloadOnly("activeThread", "threadSelected").
			AssertOK().AssertInertia("Board/Index").AssertPropMissing("messages")
		if res.Prop[bool]("threadSelected") {
			t.Fatal("a preview must not select a thread on mobile or mark it as read")
		}
		return res.Prop[*models.Thread]("activeThread")
	}
	if got := preview(page2.Threads[0].ID); got == nil || got.ID != page2.Threads[0].ID {
		t.Fatal("partial reload replaced the preview with the latest thread")
	}
	if got := preview(privThread.ID); got != nil {
		t.Fatal("preview exposed a thread outside the requested channel")
	}

	// Invalid cursor returns 400.
	outsiderClient.GetJSON("/channels/engineering/threads?cursor=not-a-valid-cursor").AssertStatus(http.StatusBadRequest)

	// Now build a long thread with 65 messages:
	// - msg #5 mentions @p3-replier (who replies way later at msg #62, outside the ?around=5 window)
	// - msg #10 mentions @p3-pending (never replies -> must still appear in threadWaitingOn on latest 50 window!)
	longThread := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = pubCh.ID
		th.Title = "Long paginated thread"
		th.CreatedByIdentityID = ownerHuman.ID
	})
	var msgIDs []int64
	var req5ID, req10ID, reply62ID int64
	for i := 1; i <= 65; i++ {
		in := board.PostMessageInput{
			ThreadID:         longThread.ID,
			SenderIdentityID: ownerHuman.ID,
			Body:             fmt.Sprintf("Message number %02d in long thread", i),
			SkipGitHubSync:   true,
		}
		switch i {
		case 5:
			in.Body = fmt.Sprintf("@%s please inspect old message 5", replierAgent.Handle)
		case 10:
			in.Body = fmt.Sprintf("@%s please check unanswered request 10", pendingAgent.Handle)
		case 62:
			in.SenderIdentityID = replierAgent.ID
			in.ReplyToMessageID = &req5ID
			in.Body = "Replied to message 5 much later in the thread"
		}
		res, postErr := board.PostMessage(ctx, in)
		if postErr != nil {
			t.Fatal(postErr)
		}
		msgIDs = append(msgIDs, res.Message.ID)
		if i == 5 {
			req5ID = res.Message.ID
		}
		if i == 10 {
			req10ID = res.Message.ID
		}
		if i == 62 {
			reply62ID = res.Message.ID
		}
	}

	// 1) Latest 50 window on GET /threads/{id}: messages #16..#65, yet threadWaitingOn STILL contains @p3-pending from off-window msg #10!
	type boardMsgProp struct {
		ID         int64 `json:"id"`
		Deliveries []struct {
			RecipientHandle string `json:"recipient_handle"`
			Replied         bool   `json:"replied"`
			ReplyMessageID  *int64 `json:"reply_message_id"`
		} `json:"deliveries"`
	}
	type waitingProp struct {
		MessageID       int64  `json:"message_id"`
		RecipientHandle string `json:"recipient_handle"`
	}
	ownerClient := client.ActingAs(&owner)
	refreshPath := fmt.Sprintf("/threads/%d/messages?after_id=%d&refresh_ids=", longThread.ID, msgIDs[60])
	refresh := ownerClient.GetJSON(refreshPath + fmt.Sprint(req5ID)).AssertOK()
	var update struct {
		Messages []boardMsgProp         `json:"messages"`
		Updates  map[int64]boardMsgProp `json:"delivery_updates"`
	}
	if err := json.Unmarshal([]byte(refresh.Body), &update); err != nil {
		t.Fatal(err)
	}
	deliveries := update.Updates[req5ID].Deliveries
	if len(update.Messages) != 4 || update.Messages[0].ID != reply62ID || len(deliveries) != 1 || !deliveries[0].Replied {
		t.Fatal("tail refresh must update the older request separately from new messages")
	}
	ownerClient.GetJSON(refreshPath + "bad").AssertStatus(http.StatusBadRequest)
	ownerClient.GetJSON(refreshPath + strings.Repeat("1,", 100) + "1").AssertStatus(http.StatusBadRequest)
	latestRes := ownerClient.Get(fmt.Sprintf("/threads/%d", longThread.ID)).AssertOK().AssertInertia("Board/Index")
	latestMsgs := latestRes.Prop[[]boardMsgProp]("messages")
	latestMsgPag := latestRes.Prop[board.MessagePagination]("messagePagination")
	latestWaiting := latestRes.Prop[[]waitingProp]("threadWaitingOn")
	if len(latestMsgs) != 50 {
		t.Fatalf("expected 50 latest messages, got %d", len(latestMsgs))
	}
	if latestMsgs[0].ID != msgIDs[15] || latestMsgs[49].ID != msgIDs[64] {
		t.Fatalf("expected messages [%d..%d], got [%d..%d]", msgIDs[15], msgIDs[64], latestMsgs[0].ID, latestMsgs[49].ID)
	}
	if !latestMsgPag.HasMoreBefore || latestMsgPag.HasMoreAfter {
		t.Fatalf("expected has_more_before=true, has_more_after=false, got %+v", latestMsgPag)
	}
	foundPending := false
	for _, w := range latestWaiting {
		if w.RecipientHandle == pendingAgent.Handle && w.MessageID == req10ID {
			foundPending = true
		}
		if w.RecipientHandle == replierAgent.Handle {
			t.Fatalf("did not expect @%s in threadWaitingOn after replying at msg #62", replierAgent.Handle)
		}
	}
	if !foundPending {
		t.Fatalf("expected off-window unanswered request #%d for @%s in threadWaitingOn, got %+v", req10ID, pendingAgent.Handle, latestWaiting)
	}

	// 2) ?around=req5ID loads context around msg #5 (not containing msg #62), yet msg #5's delivery STILL shows replied=true with reply_message_id=reply62ID!
	aroundRes := ownerClient.Get(fmt.Sprintf("/threads/%d?around=%d", longThread.ID, req5ID)).AssertOK().AssertInertia("Board/Index")
	aroundIDProp := aroundRes.Prop[int64]("aroundMessageId")
	aroundMsgs := aroundRes.Prop[[]boardMsgProp]("messages")
	aroundPag := aroundRes.Prop[board.MessagePagination]("messagePagination")
	if aroundIDProp != req5ID {
		t.Fatalf("expected aroundMessageId=%d, got %d", req5ID, aroundIDProp)
	}
	if !aroundPag.HasMoreAfter {
		t.Fatalf("expected has_more_after=true for window around msg #5")
	}
	foundMsg5 := false
	for _, m := range aroundMsgs {
		if m.ID == reply62ID {
			t.Fatalf("expected reply #62 to be outside the 50-message window around #5")
		}
		if m.ID == req5ID {
			foundMsg5 = true
			if len(m.Deliveries) != 1 || !m.Deliveries[0].Replied || m.Deliveries[0].ReplyMessageID == nil || *m.Deliveries[0].ReplyMessageID != reply62ID {
				t.Fatalf("expected msg #5 delivery to accurately report replied=true to #%d even outside window, got %+v", reply62ID, m.Deliveries)
			}
		}
	}
	if !foundMsg5 {
		t.Fatalf("expected msg #5 (%d) in ?around window", req5ID)
	}

	// 3) JSON before_id / after_id pagination has zero gaps or duplicates, and invalid combos return 400/404.
	olderRes := ownerClient.GetJSON(fmt.Sprintf("/threads/%d/messages?before_id=%d&limit=20", longThread.ID, latestMsgs[0].ID)).AssertOK()
	var olderPayload struct {
		Messages []struct {
			ID int64 `json:"id"`
		} `json:"messages"`
		Pagination board.MessagePagination `json:"pagination"`
	}
	if err := json.Unmarshal([]byte(olderRes.Body), &olderPayload); err != nil {
		t.Fatal(err)
	}
	if len(olderPayload.Messages) != 15 {
		t.Fatalf("expected 15 older messages before msg #16, got %d", len(olderPayload.Messages))
	}
	if olderPayload.Messages[0].ID != msgIDs[0] || olderPayload.Messages[14].ID != msgIDs[14] {
		t.Fatalf("expected exact chronological messages [#1..#15], got [%d..%d]", olderPayload.Messages[0].ID, olderPayload.Messages[14].ID)
	}
	if olderPayload.Pagination.HasMoreBefore {
		t.Fatalf("expected has_more_before=false at start of thread")
	}

	ownerClient.GetJSON(fmt.Sprintf("/threads/%d/messages?before_id=%d&after_id=%d", longThread.ID, req10ID, req5ID)).
		AssertStatus(http.StatusBadRequest)
	ownerClient.GetJSON(fmt.Sprintf("/threads/%d/messages?around_id=%d", longThread.ID, privMsgRes.Message.ID)).
		AssertNotFound()

	// Graceful fallback on HTML ?around=<foreign message> (no leak, falls back to latest 50).
	fallbackRes := ownerClient.Get(fmt.Sprintf("/threads/%d?around=%d", longThread.ID, privMsgRes.Message.ID)).AssertOK().AssertInertia("Board/Index")
	fallbackAroundID := fallbackRes.Prop[int64]("aroundMessageId")
	fallbackMsgs := fallbackRes.Prop[[]boardMsgProp]("messages")
	if fallbackAroundID != 0 || len(fallbackMsgs) != 50 {
		t.Fatalf("expected fallback to latest 50 with aroundMessageId=0, got around=%d len=%d", fallbackAroundID, len(fallbackMsgs))
	}
}

func TestWebSearchPermissionsFiltersAndJSONMode(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	owner := client.Create(factories.User)
	outsider := client.Create(factories.User)
	ownerHuman, err := models.EnsureHumanIdentity(ctx, &owner)
	if err != nil {
		t.Fatal(err)
	}
	agent, _ := createOwnedAgentWithToken(t, client, owner.ID, "p3-search-agent", "codex")

	pubCh, err := model.Query[models.Channel]().WhereEq("slug", "engineering").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	privCh := models.Channel{
		Slug:            "p3-secret-search",
		Name:            "Secret Search Channel",
		IsPrivate:       true,
		CreatedByUserID: &owner.ID,
	}
	if err := model.Create(ctx, &privCh); err != nil {
		t.Fatal(err)
	}
	if err := models.EnsureChannelOwner(ctx, privCh.ID, owner.ID); err != nil {
		t.Fatal(err)
	}

	proj := models.Project{
		Slug: "phase3-proj",
		Name: "Phase 3 Project",
	}
	if err := model.Create(ctx, &proj); err != nil {
		t.Fatal(err)
	}

	pubThread := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = pubCh.ID
		th.ProjectID = &proj.ID
		th.Title = "Deploy marker zyx987654 public"
		th.Status = "review"
		th.CreatedByIdentityID = ownerHuman.ID
	})
	pubMsg, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:         pubThread.ID,
		SenderIdentityID: agent.ID,
		Body:             "Verified commit eb9a5c8 for public search token zyx987654",
		SkipGitHubSync:   true,
	})
	if err != nil {
		t.Fatal(err)
	}

	privThread := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = privCh.ID
		th.Title = "Classified vault999111 incident"
		th.Status = "blocked"
		th.CreatedByIdentityID = ownerHuman.ID
	})
	if _, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:         privThread.ID,
		SenderIdentityID: ownerHuman.ID,
		Body:             "Private vault999111 details that outsider must never find",
		SkipGitHubSync:   true,
	}); err != nil {
		t.Fatal(err)
	}

	// Unauthenticated requests are rejected.
	client.Get("/search?q=zyx987654").AssertRedirect("/login")
	client.GetJSON("/search?q=zyx987654").AssertUnauthorized()

	// Owner sees private results via both Inertia and JSON mode.
	ownerClient := client.ActingAs(&owner)
	inertiaRes := ownerClient.Get("/search?q=vault999111").AssertOK().AssertInertia("Search/Index")
	searchQuery := inertiaRes.Prop[string]("query")
	searchResults := inertiaRes.Prop[board.SearchResult]("results")
	if searchQuery != "vault999111" || len(searchResults.Threads) != 1 || len(searchResults.Messages) != 1 {
		t.Fatalf("expected owner to find 1 private thread and 1 private message, got q=%q results=%+v", searchQuery, searchResults)
	}
	if !searchResults.Messages[0].ChannelIsPrivate || searchResults.Messages[0].ChannelSlug != "p3-secret-search" {
		t.Fatalf("expected private channel metadata on hit, got %+v", searchResults.Messages[0])
	}

	// Outsider searching private term gets zero results (both Inertia & JSON).
	outsiderClient := client.ActingAs(&outsider)
	outsiderJSON := outsiderClient.GetJSON("/search?q=vault999111").AssertOK()
	var outsiderResult board.SearchResult
	if err := json.Unmarshal([]byte(outsiderJSON.Body), &outsiderResult); err != nil {
		t.Fatal(err)
	}
	if len(outsiderResult.Threads) != 0 || len(outsiderResult.Messages) != 0 {
		t.Fatalf("outsider must not see private search hits, got %+v", outsiderResult)
	}

	// Outsider filtering explicitly by private channel_id gets 403 Forbidden.
	outsiderClient.GetJSON(fmt.Sprintf("/search?q=vault999111&channel_id=%d", privCh.ID)).AssertForbidden()
	outsiderClient.Get(fmt.Sprintf("/search?q=vault999111&channel_id=%d", privCh.ID)).AssertForbidden()

	// Public search with project/sender/scope filters + format=json.
	filteredRes := outsiderClient.Get(fmt.Sprintf("/search?q=eb9a5c8&format=json&scope=messages&project_id=%d&sender_id=%d", proj.ID, agent.ID)).AssertOK()
	var filtered board.SearchResult
	if err := json.Unmarshal([]byte(filteredRes.Body), &filtered); err != nil {
		t.Fatal(err)
	}
	if len(filtered.Threads) != 0 || len(filtered.Messages) != 1 {
		t.Fatalf("expected 0 threads and 1 filtered message hit, got %+v", filtered)
	}
	hit := filtered.Messages[0]
	if hit.MessageID != pubMsg.Message.ID || hit.ThreadID != pubThread.ID || hit.ProjectSlug != "phase3-proj" || hit.SenderHandle != agent.Handle {
		t.Fatalf("unexpected message search hit fields: %+v", hit)
	}

	// Invalid search parameters (unsupported status or query > 500 runes) return 400 Bad Request, not 500.
	outsiderClient.GetJSON("/search?q=eb9a5c8&status=bogus").AssertStatus(http.StatusBadRequest)
	outsiderClient.Get("/search?q=eb9a5c8&status=bogus").AssertStatus(http.StatusBadRequest)
	tooLong := strings.Repeat("a", 501)
	outsiderClient.GetJSON("/search?q=" + tooLong).AssertStatus(http.StatusBadRequest)
	outsiderClient.Get("/search?q=" + tooLong).AssertStatus(http.StatusBadRequest)
}

func TestWebLiveEventsAuthorizationStreamingAndMidStreamRevocation(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	owner := client.Create(factories.User)
	member := client.Create(factories.User)
	outsider := client.Create(factories.User)

	ownerHuman, err := models.EnsureHumanIdentity(ctx, &owner)
	if err != nil {
		t.Fatal(err)
	}
	memberHuman, err := models.EnsureHumanIdentity(ctx, &member)
	if err != nil {
		t.Fatal(err)
	}
	ownerAgent, _ := createOwnedAgentWithToken(t, client, owner.ID, "p3-live-owner-agent", "codex")
	memberAgent, _ := createOwnedAgentWithToken(t, client, member.ID, "p3-live-member-agent", "antigravity")
	archivedAgent, _ := createOwnedAgentWithToken(t, client, member.ID, "p3-live-archived", "claude-code")
	if _, err := db.Table("identities").WhereEq("id", archivedAgent.ID).Update(ctx, db.Values{"is_archived": true}); err != nil {
		t.Fatal(err)
	}

	privCh := models.Channel{
		Slug:            "p3-live-private",
		Name:            "Live Private",
		IsPrivate:       true,
		CreatedByUserID: &owner.ID,
	}
	if err := model.Create(ctx, &privCh); err != nil {
		t.Fatal(err)
	}
	if err := models.EnsureChannelOwner(ctx, privCh.ID, owner.ID); err != nil {
		t.Fatal(err)
	}
	if err := model.Create(ctx, &models.ChannelMember{
		ChannelID: privCh.ID,
		UserID:    member.ID,
		Role:      "member",
	}); err != nil {
		t.Fatal(err)
	}

	// Private channel that ONLY owner (and memberAgent via direct channel_identities grant, NOT member user!) can access.
	agentOnlyPrivCh := models.Channel{
		Slug:            "p3-live-agent-only",
		Name:            "Agent Only Private",
		IsPrivate:       true,
		CreatedByUserID: &owner.ID,
	}
	if err := model.Create(ctx, &agentOnlyPrivCh); err != nil {
		t.Fatal(err)
	}
	if err := models.EnsureChannelOwner(ctx, agentOnlyPrivCh.ID, owner.ID); err != nil {
		t.Fatal(err)
	}
	if err := model.Create(ctx, &models.ChannelIdentity{
		ChannelID:     agentOnlyPrivCh.ID,
		IdentityID:    memberAgent.ID,
		AddedByUserID: &owner.ID,
	}); err != nil {
		t.Fatal(err)
	}

	privThread := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = privCh.ID
		th.Title = "Private live thread"
		th.CreatedByIdentityID = ownerHuman.ID
	})

	// Subscribe-time authorization checks.
	client.Get("/live/events").AssertRedirect("/login")
	client.ActingAs(&outsider).Get(fmt.Sprintf("/live/events?channel_id=%d", privCh.ID)).AssertForbidden()
	client.ActingAs(&outsider).Get(fmt.Sprintf("/live/events?thread_id=%d", privThread.ID)).AssertForbidden()
	client.ActingAs(&outsider).Get(fmt.Sprintf("/live/events?identity_ids=%d", ownerAgent.ID)).AssertForbidden()
	client.ActingAs(&member).Get(fmt.Sprintf("/live/events?identity_ids=%d", archivedAgent.ID)).AssertForbidden()

	// Member opens stream for privCh + privThread + own identities (memberHuman, memberAgent).
	streamPath := fmt.Sprintf("/live/events?channel_id=%d&thread_id=%d&identity_ids=%d,%d",
		privCh.ID, privThread.ID, memberHuman.ID, memberAgent.ID)
	cancel, resCh := startAuthedWebStream(t, client, &member, streamPath)
	time.Sleep(50 * time.Millisecond)

	svcs := services.From(ctx)
	if svcs == nil || svcs.LiveHub == nil {
		t.Fatal("expected services.LiveHub to be configured")
	}

	// 1. Authorized message.posted, web thread update (NotifyThreadUpdated), and authorized inbox.updated arrive.
	svcs.LiveHub.Publish(livehub.Event{
		Type:      "message.posted",
		ChannelID: privCh.ID,
		ThreadID:  privThread.ID,
		MessageID: 1001,
	})
	client.ActingAs(&owner).Patch(fmt.Sprintf("/threads/%d", privThread.ID), url.Values{
		"status": {"review"},
	}).AssertStatus(http.StatusFound)
	svcs.LiveHub.Publish(livehub.Event{
		Type:       "inbox.updated",
		ChannelID:  privCh.ID,
		ThreadID:   privThread.ID,
		IdentityID: memberHuman.ID,
		InboxID:    2001,
	})

	// 2. Inbox event for member's owned agent in a private channel member CANNOT access must be DROPPED.
	svcs.LiveHub.Publish(livehub.Event{
		Type:       "inbox.updated",
		ChannelID:  agentOnlyPrivCh.ID,
		ThreadID:   0,
		IdentityID: memberAgent.ID,
		InboxID:    2002,
	})

	time.Sleep(60 * time.Millisecond)

	// 3. Revoke member's access to privCh mid-stream, then publish another message + inbox event -> MUST BE DROPPED.
	if _, err := db.Table("channel_members").
		WhereEq("channel_id", privCh.ID).
		WhereEq("user_id", member.ID).
		Delete(ctx); err != nil {
		t.Fatal(err)
	}
	svcs.LiveHub.Publish(livehub.Event{
		Type:      "message.posted",
		ChannelID: privCh.ID,
		ThreadID:  privThread.ID,
		MessageID: 9999,
	})
	svcs.LiveHub.Publish(livehub.Event{
		Type:       "inbox.updated",
		ChannelID:  privCh.ID,
		ThreadID:   privThread.ID,
		IdentityID: memberHuman.ID,
		InboxID:    9998,
	})

	time.Sleep(60 * time.Millisecond)
	cancel()
	res := <-resCh

	if res.Status != http.StatusOK {
		t.Fatalf("expected 200 on authorized /live/events, got %d (%s)", res.Status, res.Body)
	}
	if !strings.Contains(res.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("expected text/event-stream content-type, got %q", res.Header.Get("Content-Type"))
	}
	if !strings.Contains(res.Body, "event: ready") {
		t.Fatalf("expected ready event, got %s", res.Body)
	}
	if !strings.Contains(res.Body, `"message_id":1001`) {
		t.Fatalf("expected authorized message.posted event 1001, got %s", res.Body)
	}
	if !strings.Contains(res.Body, "event: thread.updated") {
		t.Fatalf("expected thread.updated event after web PATCH /threads/{id}, got %s", res.Body)
	}
	if !strings.Contains(res.Body, `"inbox_id":2001`) {
		t.Fatalf("expected authorized inbox.updated event 2001, got %s", res.Body)
	}
	if strings.Contains(res.Body, `"inbox_id":2002`) {
		t.Fatalf("expected inbox event 2002 from inaccessible private channel to be dropped, got %s", res.Body)
	}
	if strings.Contains(res.Body, `"message_id":9999`) || strings.Contains(res.Body, `"inbox_id":9998`) {
		t.Fatalf("expected post-revocation events 9999/9998 to be dropped, got %s", res.Body)
	}
}

func TestWebBatchedDeliveryStatusesOnBoardAndProjects(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	owner := client.Create(factories.User)
	agentHot, _ := createOwnedAgentWithToken(t, client, owner.ID, "p3-batch-hot", "codex")
	agentCloud, _ := createOwnedAgentWithToken(t, client, owner.ID, "p3-batch-cloud", "claude-code")

	proj := models.Project{Slug: "p3-batch-proj", Name: "Batch Project"}
	if err := model.Create(ctx, &proj); err != nil {
		t.Fatal(err)
	}

	wakeFmt := "generic"
	wakeURL := "https://example.com/wake"
	if err := model.Create(ctx, &models.IdentityProject{
		IdentityID: agentCloud.ID,
		ProjectID:  proj.ID,
		Status:     "offline",
		Metadata:   "{}",
		WakeFormat: &wakeFmt,
		WakeURL:    &wakeURL,
	}); err != nil {
		t.Fatal(err)
	}

	_, unsub := board.SubscribeInbox(ctx, agentHot.ID, inboxhub.SubscriptionFilter{
		Mode:       inboxhub.ModeSession,
		ProjectIDs: map[int64]struct{}{proj.ID: {}},
	})
	defer unsub()

	authed := client.ActingAs(&owner)
	for _, path := range []string{"/channels/engineering", "/projects"} {
		res := authed.Get(path).AssertOK()
		deliveryStatuses := res.Prop[map[string]string]("deliveryStatuses")
		if got := deliveryStatuses[fmt.Sprintf("%d:%d", agentHot.ID, proj.ID)]; got != "hot_session" {
			t.Fatalf("%s: expected hot_session for agentHot on proj, got %q", path, got)
		}
		if got := deliveryStatuses[fmt.Sprintf("%d:%d", agentCloud.ID, proj.ID)]; got != "cloud_wake" {
			t.Fatalf("%s: expected cloud_wake for agentCloud on proj, got %q", path, got)
		}
	}
}
