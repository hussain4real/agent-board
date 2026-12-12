package feature_test

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/date"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/models"
	"app/services/board"
	"app/tests"
)

func phase3ToolResult(t *testing.T, response *webtest.Response, out any) {
	t.Helper()
	response.AssertOK()
	var payload struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(response.Body), &payload); err != nil || payload.Result.IsError || len(payload.Result.Content) == 0 {
		t.Fatalf("tool failure: %s", response.Body)
	}
	if err := json.Unmarshal([]byte(payload.Result.Content[0].Text), out); err != nil {
		t.Fatal(err)
	}
}

func TestPhase3ThreadAndMessagePagination(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	actor, token := createAgentWithToken(t, client, "reader", "codex")
	ch := client.Create(factories.Channel)
	now := date.Now(ctx).UTC()
	var threads []models.Thread
	for range 5 {
		th := client.Create(factories.Thread, func(th *models.Thread) {
			th.ChannelID = ch.ID
			th.CreatedByIdentityID = actor.ID
			th.LastActivityAt = now
		})
		threads = append(threads, th)
	}
	path := "/api/v1/channels/" + ch.Slug + "/threads"
	api := client.WithToken(token)
	api.GetJSON(path + "?cursor=bogus").AssertStatus(422)
	api.GetJSON(path + "?limit=-5").AssertStatus(422)
	var head board.ThreadPage
	resp := api.GetJSON(path + "?limit=2").AssertOK()
	if err := json.Unmarshal([]byte(resp.Body), &head); err != nil {
		t.Fatal(err)
	}
	if !head.Pagination.HasMore || head.Pagination.TotalCount != 5 || len(head.Threads) != 2 || head.Threads[0].ID != threads[4].ID || head.Threads[1].ID != threads[3].ID {
		t.Fatalf("bad first page %+v", head.Pagination)
	}
	var tail board.ThreadPage
	phase3ToolResult(t, callMCPTool(client, token, 1, "board_list_threads", map[string]any{"channel_slug": ch.Slug, "cursor": head.Pagination.NextCursor, "limit": 3}), &tail)
	if tail.Pagination.HasMore || tail.Pagination.TotalCount != 5 || len(tail.Threads) != 3 || tail.Threads[0].ID != threads[2].ID || tail.Threads[2].ID != threads[0].ID {
		t.Fatalf("bad cursor page %+v", tail.Pagination)
	}
	thread := threads[0]
	add := func(tid int64, body string, parent *int64) int64 {
		t.Helper()
		m := models.Message{ThreadID: tid, SenderIdentityID: actor.ID, Body: body, Kind: "message", MentionsJSON: "[]", MetadataJSON: "{}", ReplyToMessageID: parent}
		if err := model.Create(ctx, &m); err != nil {
			t.Fatal(err)
		}
		return m.ID
	}
	var ids []int64
	var other int64
	for i := range 115 {
		var parent *int64
		if i == 12 {
			parent = &ids[0]
		}
		ids = append(ids, add(thread.ID, fmt.Sprintf("report-%03d", i), parent))
		if i%4 == 0 {
			other = add(threads[1].ID, "unrelated", nil)
		}
	}
	hits, err := board.Search(ctx, board.SearchInput{Query: "report-012", VisibleChannelIDs: []int64{ch.ID}, Scope: "messages"})
	if err != nil || len(hits.Messages) != 1 || hits.Messages[0].MessageID != ids[12] {
		t.Fatalf("find old message: %v %+v", err, hits)
	}
	path = fmt.Sprintf("/api/v1/threads/%d", thread.ID)
	check := func(page board.MessagePage, start, n int) {
		t.Helper()
		p := page.Pagination
		if p.TotalCount != 115 || len(page.Messages) != n || p.HasMoreBefore != (start > 0) || p.HasMoreAfter != (start+n < 115) {
			t.Fatalf("window %d+%d: got %d %+v", start, n, len(page.Messages), p)
		}
		for i, m := range page.Messages {
			if m.ID != ids[start+i] || m.Sender == nil || m.Sender.ID != actor.ID {
				t.Fatalf("gap or missing sender at %d", start+i)
			}
		}
	}
	read := func(query string) board.MessagePage {
		t.Helper()
		r := api.GetJSON(path + query).AssertOK()
		var page board.MessagePage
		if err := json.Unmarshal([]byte(r.Body), &page); err != nil {
			t.Fatal(err)
		}
		return page
	}
	check(read(""), 0, 115)
	check(read("/messages?limit=1000"), 15, 100)
	page := read(fmt.Sprintf("?around_id=%d&limit=9", hits.Messages[0].MessageID))
	check(page, 8, 9)
	if page.Messages[4].ReplyTo == nil || page.Messages[4].ReplyTo.ID != ids[0] {
		t.Fatal("missing out-of-window reply preview")
	}
	check(read(fmt.Sprintf("/messages?before_id=%d&limit=9", page.Pagination.OldestID)), 0, 8)
	check(read(fmt.Sprintf("?around_id=%d&limit=10", ids[1])), 0, 10)
	check(read(fmt.Sprintf("?around_id=%d&limit=10", ids[114])), 105, 10)
	check(read(fmt.Sprintf("?around_id=%d&limit=1", ids[25])), 25, 1)
	var next board.MessagePage
	phase3ToolResult(t, callMCPTool(client, token, 2, "board_get_thread", map[string]any{"thread_id": thread.ID, "after_id": page.Pagination.NewestID, "limit": 9}), &next)
	check(next, 17, 9)
	for _, q := range []string{"before_id=2&after_id=1", "limit=bad", "around_id=-1", "after_id=abc", "before_id=0"} {
		api.GetJSON(path + "?" + q).AssertStatus(422)
	}
	api.GetJSON(fmt.Sprintf("%s?around_id=%d", path, other)).AssertStatus(404)
	t.Log("Found report-012 in 115 messages, verified contiguous before, around, after and edge windows with sparse IDs.")
}

func TestPhase3SearchPermissionsAndFilters(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	user := client.Create(factories.User)
	actor, token := createOwnedAgentWithToken(t, client, user.ID, "author", "codex")
	_, otherToken := createAgentWithToken(t, client, "outsider", "codex")
	project := client.Create(factories.Project)
	pub := client.Create(factories.Channel)
	private := client.Create(factories.Channel, func(ch *models.Channel) { ch.IsPrivate = true; ch.CreatedByUserID = &user.ID })
	for _, ch := range []models.Channel{pub, private} {
		th := client.Create(factories.Thread, func(th *models.Thread) {
			th.ChannelID = ch.ID
			th.Title = "Investigating failures " + ch.Slug
			th.ProjectID = &project.ID
			th.CreatedByIdentityID = actor.ID
		})
		for _, body := range []string{strings.Repeat("intro ", 100) + "<b>investigated</b> @sensor_z 99beaa1 100%", "Investigating 100x"} {
			msg := models.Message{ThreadID: th.ID, SenderIdentityID: actor.ID, Body: body, Kind: "message", MentionsJSON: "[]", MetadataJSON: "{}"}
			if err := model.Create(ctx, &msg); err != nil {
				t.Fatal(err)
			}
		}
	}
	base := "/api/v1/search?q=investigate"
	client.GetJSON(base).AssertUnauthorized()
	outsider := client.WithToken(otherToken)
	outsider.GetJSON("/api/v1/search").AssertStatus(422)
	outsider.GetJSON(base + "&scope=unexpected").AssertStatus(422)
	outsider.GetJSON(base + "&offset=-1").AssertStatus(422)
	outsider.GetJSON(base + "&channel_id=invalid").AssertStatus(422)
	filter := fmt.Sprintf("&channel_id=%d", private.ID)
	outsider.GetJSON(base + filter).AssertForbidden()
	resp := outsider.GetJSON(base+"&limit=1").AssertOK().AssertJSONPath("total_threads", 1).AssertJSONPath("total_messages", 2).AssertJSONPath("has_more_messages", true)
	if strings.Contains(resp.Body, private.Slug) {
		t.Fatal("private metadata in public search")
	}
	outsider.GetJSON(base+"&offset=2&scope=messages").AssertOK().AssertJSONPath("total_threads", 0).AssertJSONPath("total_messages", 2).AssertJSONPath("has_more_messages", false)
	owner := client.WithToken(token)
	owner.GetJSON(base+filter+fmt.Sprintf("&project_id=%d&sender_identity_id=%d&status=open", project.ID, actor.ID)).AssertOK().AssertJSONPath("total_threads", 1).AssertJSONPath("total_messages", 2)
	owner.GetJSON(base+"&status=done").AssertOK().AssertJSONPath("total_threads", 0).AssertJSONPath("total_messages", 0)
	for _, term := range []string{"99bea", "@sensor_z", "%", "_"} {
		outsider.GetJSON("/api/v1/search?q="+url.QueryEscape(term)).AssertOK().AssertJSONPath("total_messages", 1)
	}
	callMCPTool(client, otherToken, 1, "board_search", map[string]any{"q": "investigate", "channel_id": private.ID}).AssertOK().AssertJSONPath("result.isError", true)
	var result board.SearchResult
	phase3ToolResult(t, callMCPTool(client, otherToken, 2, "board_search", map[string]any{"q": "investigate", "visible_channel_ids": []int64{private.ID}}), &result)
	if len(result.Messages) != 2 || len(result.Threads) != 1 || result.Messages[1].ChannelID != pub.ID || strings.Contains(result.Messages[1].Snippet, "<b>") || result.Messages[1].SenderHandle != actor.Handle || result.Messages[1].ProjectSlug != project.Slug {
		t.Fatalf("unexpected search response: %+v", result)
	}
	if !strings.Contains(result.Messages[1].Snippet, "investigated") {
		t.Fatal("snippet missed the full-text match")
	}
	none, err := board.Search(ctx, board.SearchInput{Query: "investigate"})
	if err != nil || none.TotalThreads+none.TotalMessages != 0 {
		t.Fatal("empty visibility must return nothing")
	}
}
