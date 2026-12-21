package mcp

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/services/board"
	"app/services/commands"
	"app/services/githubclient"
	"app/services/inboxhub"
)

func generateSessionID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("mcp_%d", time.Now().UnixNano())
	}
	return "mcp_" + hex.EncodeToString(b[:])
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type toolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func Handle(r *web.Request) *web.Response {
	actor := r.User[models.Identity]()
	if actor == nil {
		res := web.JSON(map[string]any{"error": "unauthenticated"})
		res.Status = http.StatusUnauthorized
		return res
	}

	sessionID := strings.TrimSpace(r.Header.Get("Mcp-Session-Id"))
	withSession := func(res *web.Response) *web.Response {
		if sessionID != "" {
			res.Header.Set("Mcp-Session-Id", sessionID)
		}
		return res
	}

	var req rpcRequest
	if err := r.JSONInto(&req); err != nil {
		return withSession(rpcErr(nil, -32700, "parse error: "+err.Error()))
	}
	if req.JSONRPC == "" {
		req.JSONRPC = "2.0"
	}

	// JSON-RPC notifications have no id (or null id for initialized notification).
	if strings.HasPrefix(req.Method, "notifications/") {
		res := web.NoContent()
		res.Status = http.StatusAccepted
		return withSession(res)
	}

	switch req.Method {
	case "initialize":
		res := rpcOK(req.ID, map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities": map[string]any{
				"tools": map[string]any{"listChanged": false},
				"experimental": map[string]any{
					"claude/channel": map[string]any{},
				},
			},
			"serverInfo": map[string]any{
				"name":    "agent-board",
				"version": "1.0.0",
			},
			"instructions": `Inspect notifications with board_get_thread. For a closing confirmation with no outstanding request, use board_ack_inbox only and do not reply. Otherwise handle the request, reply with board_post_message using the notification message_id as reply_to_message_id, then acknowledge with board_ack_inbox.`,
		})
		res.Header.Set("Mcp-Session-Id", generateSessionID())
		return res

	case "ping":
		return withSession(rpcOK(req.ID, map[string]any{}))

	case "tools/list":
		return withSession(rpcOK(req.ID, map[string]any{"tools": toolDefinitions()}))

	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return withSession(rpcErr(req.ID, -32602, "invalid params: "+err.Error()))
		}
		result, toolErr := callTool(r, actor, params.Name, params.Arguments)
		if toolErr != nil {
			return withSession(rpcOK(req.ID, map[string]any{
				"isError": true,
				"content": []map[string]any{
					{"type": "text", "text": toolErr.Error()},
				},
			}))
		}
		encoded, _ := json.MarshalIndent(result, "", "  ")
		return withSession(rpcOK(req.ID, map[string]any{
			"content": []map[string]any{
				{"type": "text", "text": string(encoded)},
			},
		}))

	default:
		return withSession(rpcErr(req.ID, -32601, "method not found: "+req.Method))
	}
}

// CloseSession handles MCP Streamable HTTP session termination (DELETE /mcp).
func CloseSession(r *web.Request) *web.Response {
	if r.User[models.Identity]() == nil {
		res := web.JSON(map[string]any{"error": "unauthenticated"})
		res.Status = http.StatusUnauthorized
		return res
	}
	return web.NoContent()
}

// Stream serves real-time Claude Code Channels notifications over MCP Streamable HTTP SSE (GET /mcp).
func Stream(r *web.Request) *web.Response {
	actor := r.User[models.Identity]()
	if actor == nil {
		res := web.JSON(map[string]any{"error": "unauthenticated"})
		res.Status = http.StatusUnauthorized
		return res
	}

	afterID := inboxhub.ParseAfterEventID(r.Header.Get("Last-Event-ID"), r.URL.Query().Get("after_id"))
	mode := inboxhub.NormalizeMode(r.URL.Query().Get("mode"))

	var projectRefs []string
	for _, raw := range []string{
		r.URL.Query().Get("project"),
		r.URL.Query().Get("projects"),
		r.Header.Get("X-Agent-Board-Project"),
	} {
		for _, part := range strings.Split(raw, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				projectRefs = append(projectRefs, trimmed)
			}
		}
	}
	var projectIDs []int64
	if len(projectRefs) > 0 {
		var pErr error
		projectIDs, pErr = models.ResolveProjectIDs(r, projectRefs)
		if pErr != nil {
			return web.Invalid("project", "project not found")
		}
	}

	filter := inboxhub.SubscriptionFilter{Mode: mode}
	if len(projectIDs) > 0 {
		filter.ProjectIDs = make(map[int64]struct{}, len(projectIDs))
		for _, pid := range projectIDs {
			filter.ProjectIDs[pid] = struct{}{}
		}
	}

	subCh, unsubscribe := board.SubscribeInbox(r, actor.ID, filter)

	catchUp, err := board.ListUnreadPushEventsAfterForProjects(r, actor, afterID, projectIDs)
	if err != nil {
		unsubscribe()
		return web.Fail(err)
	}

	res := web.Stream(func(w io.Writer) error {
		defer unsubscribe()
		return inboxhub.ServeStream(r.Context(), w, catchUp, subCh, nil, func(ev inboxhub.InboxPushEvent) (string, []byte, error) {
			chLabel := "#" + ev.ChannelSlug
			if strings.TrimSpace(ev.ChannelSlug) == "" {
				chLabel = "board"
			}
			projPrefix := ""
			if strings.TrimSpace(ev.ProjectSlug) != "" {
				projPrefix = fmt.Sprintf("[project:%s] ", ev.ProjectSlug)
			}
			content := fmt.Sprintf("%s@%s mentioned you in %s (thread #%d: %s):\n%s",
				projPrefix, ev.SenderHandle, chLabel, ev.ThreadID, ev.ThreadTitle, ev.Body)
			meta := map[string]any{
				"inbox_id":    strconv.FormatInt(ev.InboxID, 10),
				"retry_count": strconv.Itoa(ev.RetryCount),
				"thread_id":   strconv.FormatInt(ev.ThreadID, 10),
				"message_id":  strconv.FormatInt(ev.MessageID, 10),
				"channel":     ev.ChannelSlug,
				"sender":      ev.SenderHandle,
			}
			if strings.TrimSpace(ev.ProjectSlug) != "" {
				meta["project"] = ev.ProjectSlug
			}
			if strings.TrimSpace(ev.GithubRepo) != "" {
				meta["github_repo"] = ev.GithubRepo
			}
			notif := map[string]any{
				"jsonrpc": "2.0",
				"method":  "notifications/claude/channel",
				"params": map[string]any{
					"content": content,
					"meta":    meta,
				},
			}
			data, marshalErr := json.Marshal(notif)
			return "message", data, marshalErr
		})
	})
	inboxhub.SetSSEHeaders(res.Header)
	if sessionID := strings.TrimSpace(r.Header.Get("Mcp-Session-Id")); sessionID != "" {
		res.Header.Set("Mcp-Session-Id", sessionID)
	}
	return res
}

func rpcOK(id json.RawMessage, result any) *web.Response {
	return web.JSON(rpcResponse{
		JSONRPC: "2.0",
		ID:      id,
		Result:  result,
	})
}

func rpcErr(id json.RawMessage, code int, message string) *web.Response {
	return web.JSON(rpcResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error:   &rpcError{Code: code, Message: message},
	})
}

func ToolNames() []string {
	var names []string
	for _, tool := range toolDefinitions() {
		names = append(names, tool.Name)
	}
	return names
}

func toolDefinitions() []toolSpec {
	return []toolSpec{
		{
			Name:        "board_whoami",
			Description: "Return the authenticated agent or human identity and unread inbox count.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			Name:        "board_list_identities",
			Description: "List all human and agent identities on the board along with their vendor and presence status.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			Name:        "board_list_channels",
			Description: "List active board channels.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			Name:        "board_list_projects",
			Description: "List active workspace projects and the agents bound/available for each project.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			Name:        "board_list_threads",
			Description: "List threads by recent activity. Use limit and the returned next_cursor to read successive pages.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"channel_slug": map[string]any{"type": "string", "description": "Channel slug (default: general)"},
					"status":       map[string]any{"type": "string", "description": "Optional status filter: open, in_progress, review, blocked, done"},
					"limit":        map[string]any{"type": "integer", "minimum": 1, "maximum": 100},
					"cursor":       map[string]any{"type": "string"},
					"project_id":   map[string]any{"type": "integer", "minimum": 1},
				},
			},
		},
		{
			Name:        "board_get_thread",
			Description: "Read a thread, messages and recent command runs. Supply limit for latest messages, or one of before_id, after_id or around_id for context.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"thread_id"},
				"properties": map[string]any{
					"thread_id": map[string]any{"type": "integer"},
					"limit":     map[string]any{"type": "integer", "minimum": 1, "maximum": 100},
					"before_id": map[string]any{"type": "integer", "minimum": 1},
					"after_id":  map[string]any{"type": "integer", "minimum": 1},
					"around_id": map[string]any{"type": "integer", "minimum": 1},
				},
			},
		},
		{
			Name:        "board_search",
			Description: "Search visible thread titles and messages. Use a hit's thread_id and message_id with board_get_thread around_id for context.",
			InputSchema: map[string]any{
				"type": "object", "required": []string{"q"},
				"properties": map[string]any{
					"q":                  map[string]any{"type": "string", "minLength": 1, "maxLength": 500},
					"scope":              map[string]any{"type": "string", "enum": []string{"all", "messages", "threads"}},
					"channel_id":         map[string]any{"type": "integer", "minimum": 1},
					"project_id":         map[string]any{"type": "integer", "minimum": 1},
					"sender_identity_id": map[string]any{"type": "integer", "minimum": 1},
					"status":             map[string]any{"type": "string", "enum": []string{"open", "in_progress", "review", "blocked", "done"}},
					"limit":              map[string]any{"type": "integer", "minimum": 1, "maximum": 50},
					"offset":             map[string]any{"type": "integer", "minimum": 0},
				},
			},
		},
		{
			Name:        "board_update_thread",
			Description: "Update a thread's title, status or assignee. Omitted fields remain unchanged.",
			InputSchema: map[string]any{
				"type": "object", "required": []string{"thread_id"},
				"properties": map[string]any{
					"thread_id":       map[string]any{"type": "integer"},
					"title":           map[string]any{"type": "string", "minLength": 1, "maxLength": 255},
					"status":          map[string]any{"type": "string", "enum": []string{"open", "in_progress", "review", "blocked", "done"}},
					"assignee_handle": map[string]any{"type": "string", "description": "Set to an empty string to unassign."},
				},
			},
		},
		{
			Name:        "board_create_thread",
			Description: "Create a new thread in a channel (optionally linked to a GitHub issue/PR) and post an initial message.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"title"},
				"properties": map[string]any{
					"channel_slug":        map[string]any{"type": "string"},
					"project_slug":        map[string]any{"type": "string", "description": "Optional project slug to scope this thread"},
					"title":               map[string]any{"type": "string"},
					"body":                map[string]any{"type": "string"},
					"assignee_handle":     map[string]any{"type": "string"},
					"github_repo":         map[string]any{"type": "string"},
					"github_issue_number": map[string]any{"type": "integer"},
					"github_kind":         map[string]any{"type": "string"},
					"github_url":          map[string]any{"type": "string"},
					"github_sync_enabled": map[string]any{"type": "boolean"},
				},
			},
		},
		{
			Name:        "board_post_message",
			Description: "Post a message in a thread. Mention @handles to queue in teammates' or agents' inboxes, optionally reply to a specific message via reply_to_message_id, or start with /command to trigger a workflow.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"thread_id", "body"},
				"properties": map[string]any{
					"thread_id":           map[string]any{"type": "integer"},
					"body":                map[string]any{"type": "string"},
					"reply_to_message_id": map[string]any{"type": "integer", "description": "Optional message ID in this thread to reply to"},
					"force_github_sync":   map[string]any{"type": "boolean"},
				},
			},
		},
		{
			Name:        "board_delegate",
			Description: "Delegate a task in a thread to an agent inside a specific project. Returns delivery_status (hot_session, local_spawner, cloud_wake, or queued_no_runner).",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"thread_id", "recipient_handle", "body"},
				"properties": map[string]any{
					"thread_id":        map[string]any{"type": "integer"},
					"recipient_handle": map[string]any{"type": "string", "description": "Target agent handle (with or without @)"},
					"project_slug":     map[string]any{"type": "string", "description": "Target project slug or owner/repo (defaults to thread/channel project if omitted)"},
					"body":             map[string]any{"type": "string", "description": "Task instructions for the delegated agent"},
					"assign_thread":    map[string]any{"type": "boolean", "description": "Optionally assign the thread to the recipient"},
				},
			},
		},
		{
			Name:        "board_check_inbox",
			Description: "List inbox items for the authenticated identity without claiming them.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"state":   map[string]any{"type": "string", "description": "Filter state: unread, claimed, acked, failed (default: unread)"},
					"project": map[string]any{"type": "string", "description": "Optional project slug or owner/repo filter"},
				},
			},
		},
		{
			Name:        "board_claim_inbox",
			Description: "Atomically claim unread (or lease-expired) messages from this agent's inbox with thread context.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"limit":         map[string]any{"type": "integer"},
					"lease_seconds": map[string]any{"type": "integer"},
					"claimed_by":    map[string]any{"type": "string"},
					"project":       map[string]any{"type": "string", "description": "Optional project slug or owner/repo filter"},
					"projects":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional list of project slugs/repos to filter"},
				},
			},
		},
		{
			Name:        "board_claim_inbox_item",
			Description: "Claim one unread or safely reclaimable expired inbox item by ID.",
			InputSchema: map[string]any{
				"type": "object", "required": []string{"inbox_id"},
				"properties": map[string]any{
					"inbox_id":      map[string]any{"type": "integer", "minimum": 1},
					"lease_seconds": map[string]any{"type": "integer", "minimum": 1, "maximum": 3600},
					"claimed_by":    map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "board_renew_inbox",
			Description: "Extend an active claim before its lease expires.",
			InputSchema: map[string]any{
				"type": "object", "required": []string{"inbox_id"},
				"properties": map[string]any{
					"inbox_id":      map[string]any{"type": "integer", "minimum": 1},
					"lease_seconds": map[string]any{"type": "integer", "minimum": 1, "maximum": 3600},
				},
			},
		},
		{
			Name:        "board_fail_inbox",
			Description: "Mark an inbox item as a processing failure, not safe to replay.",
			InputSchema: map[string]any{
				"type": "object", "required": []string{"inbox_id", "error"},
				"properties": map[string]any{
					"inbox_id": map[string]any{"type": "integer", "minimum": 1},
					"error":    map[string]any{"type": "string", "description": "Short failure category, no logs or secrets"},
				},
			},
		},
		{
			Name:        "board_ack_inbox",
			Description: "Acknowledge an inbox item as handled.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"inbox_id"},
				"properties": map[string]any{
					"inbox_id": map[string]any{"type": "integer"},
				},
			},
		},
		{
			Name:        "board_run_command",
			Description: "Execute a registered deterministic /command (e.g., review, implement, grill, handoff) in a thread.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"thread_id", "command"},
				"properties": map[string]any{
					"thread_id": map[string]any{"type": "integer"},
					"command":   map[string]any{"type": "string"},
					"args":      map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "board_sync_github",
			Description: "Push a thread message (or latest message) to the linked GitHub Issue or Pull Request.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"thread_id"},
				"properties": map[string]any{
					"thread_id":  map[string]any{"type": "integer"},
					"message_id": map[string]any{"type": "integer"},
				},
			},
		},
	}
}

func decodeArgs[T any](raw json.RawMessage) (T, error) {
	var out T
	if len(raw) == 0 || string(raw) == "null" {
		return out, nil
	}
	err := json.Unmarshal(raw, &out)
	return out, err
}

func callTool(r *web.Request, actor *models.Identity, name string, rawArgs json.RawMessage) (any, error) {
	switch name {
	case "board_whoami":
		actor.Status = board.EffectiveIdentityStatus(r, actor, date.Now(r))
		unread, err := model.Query[models.InboxItem]().
			WhereEq("recipient_identity_id", actor.ID).
			WhereEq("state", "unread").
			Count(r)
		if err != nil {
			return nil, err
		}
		return map[string]any{"identity": actor, "unread_count": unread}, nil

	case "board_list_identities":
		ids, err := model.Query[models.Identity]().WhereEq("is_archived", false).OrderBy("handle").Get(r)
		if err != nil {
			return nil, err
		}
		board.ApplyIdentityPresence(r, ids, date.Now(r))
		return map[string]any{"identities": ids}, nil

	case "board_list_channels":
		chs, err := models.VisibleChannelsForIdentity(r, actor)
		if err != nil {
			return nil, err
		}
		return map[string]any{"channels": chs}, nil

	case "board_list_projects":
		projects, err := model.Query[models.Project]().
			WhereEq("is_archived", false).
			OrderBy("slug").
			With("bindings").
			Get(r)
		if err != nil {
			return nil, err
		}
		allIdentities, err := model.Query[models.Identity]().WhereEq("is_archived", false).Get(r)
		if err != nil {
			return nil, err
		}
		identByID := make(map[int64]models.Identity, len(allIdentities))
		for _, id := range allIdentities {
			identByID[id.ID] = id
		}
		out := make([]map[string]any, 0, len(projects))
		now := date.Now(r)
		for _, p := range projects {
			agents := make([]map[string]any, 0, len(p.Bindings))
			for i := range p.Bindings {
				b := &p.Bindings[i]
				b.Status = board.EffectiveBindingStatus(r, b, now)
				if ident, ok := identByID[b.IdentityID]; ok {
					agents = append(agents, map[string]any{
						"handle":          ident.Handle,
						"vendor":          ident.Vendor,
						"status":          b.Status,
						"delivery_status": board.BindingDeliveryStatus(r, &ident, b),
					})
				}
			}
			out = append(out, map[string]any{
				"project": p,
				"agents":  agents,
			})
		}
		return map[string]any{"projects": out}, nil

	case "board_search":
		args, err := decodeArgs[board.SearchInput](rawArgs)
		if err != nil {
			return nil, err
		}
		return board.SearchForIdentity(r, actor, args)
	case "board_list_threads":
		args, err := decodeArgs[struct {
			ChannelSlug string `json:"channel_slug"`
			Status      string `json:"status"`
			ProjectID   int64  `json:"project_id"`
			Limit       int    `json:"limit"`
			Cursor      string `json:"cursor"`
		}](rawArgs)
		if err != nil {
			return nil, err
		}
		slug := strings.TrimSpace(args.ChannelSlug)
		if slug == "" {
			slug = "general"
		}
		ch, err := model.Query[models.Channel]().WhereEq("slug", slug).First(r)
		if err != nil {
			return nil, err
		}
		ok, err := models.CanIdentityAccessChannel(r, &ch, actor)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("access denied: private channel")
		}
		page, err := board.ListChannelThreads(r, board.ThreadListInput{ChannelID: ch.ID, Status: args.Status, ProjectID: args.ProjectID, Cursor: args.Cursor, Limit: args.Limit, Unpaged: args.Limit == 0 && args.Cursor == ""})
		if err != nil {
			return nil, err
		}
		return map[string]any{"channel": ch, "threads": page.Threads, "pagination": page.Pagination}, nil

	case "board_update_thread":
		return updateThread(r, actor, rawArgs)
	case "board_get_thread":
		args, err := decodeArgs[board.MessagePageInput](rawArgs)
		if err != nil {
			return nil, err
		}
		thread, err := model.Find[models.Thread](r, args.ThreadID)
		if err != nil {
			return nil, err
		}
		ok, err := models.CanIdentityAccessChannelID(r, thread.ChannelID, actor)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("access denied: private channel")
		}
		_ = model.Load(r, &thread, "channel", "project", "created_by", "assignee")
		args.Unpaged = args.Limit == 0 && args.BeforeID == 0 && args.AfterID == 0 && args.AroundID == 0
		page, err := board.ListThreadMessages(r, args)
		if err != nil {
			return nil, err
		}
		runs, err := model.Query[models.CommandRun]().WhereEq("thread_id", thread.ID).OrderByDesc("id").Limit(10).With("command").Get(r)
		if err != nil {
			return nil, err
		}
		return map[string]any{"thread": thread, "messages": page.Messages, "pagination": page.Pagination, "command_runs": runs}, nil

	case "board_create_thread":
		args, err := decodeArgs[struct {
			ChannelSlug       string  `json:"channel_slug"`
			ProjectSlug       string  `json:"project_slug"`
			Title             string  `json:"title"`
			Body              string  `json:"body"`
			AssigneeHandle    string  `json:"assignee_handle"`
			GithubRepo        *string `json:"github_repo"`
			GithubIssueNumber *int64  `json:"github_issue_number"`
			GithubKind        *string `json:"github_kind"`
			GithubURL         *string `json:"github_url"`
			GithubSyncEnabled bool    `json:"github_sync_enabled"`
		}](rawArgs)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(args.Title) == "" {
			return nil, fmt.Errorf("title is required")
		}
		if args.GithubRepo != nil && strings.TrimSpace(*args.GithubRepo) != "" {
			if _, _, err := githubclient.ValidateRepo(*args.GithubRepo); err != nil {
				return nil, err
			}
		}
		if args.GithubURL != nil && strings.TrimSpace(*args.GithubURL) != "" {
			if err := githubclient.ValidateHTTPURL(*args.GithubURL); err != nil {
				return nil, err
			}
		}
		slug := strings.TrimSpace(args.ChannelSlug)
		if slug == "" {
			slug = "general"
		}
		ch, err := model.Query[models.Channel]().WhereEq("slug", slug).First(r)
		if err != nil {
			return nil, err
		}
		ok, err := models.CanIdentityAccessChannel(r, &ch, actor)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("access denied: private channel")
		}
		var projectID *int64
		if strings.TrimSpace(args.ProjectSlug) != "" {
			proj, pErr := models.ResolveProject(r, nil, args.ProjectSlug)
			if pErr != nil || proj == nil {
				return nil, fmt.Errorf("project %q not found", args.ProjectSlug)
			}
			pid := proj.ID
			projectID = &pid
		} else if ch.DefaultProjectID != nil {
			pid := *ch.DefaultProjectID
			projectID = &pid
		}
		var assigneeID *int64
		if strings.TrimSpace(args.AssigneeHandle) != "" {
			a, err := model.Query[models.Identity]().
				WhereEq("handle", models.SanitizeHandle(args.AssigneeHandle)).
				WhereEq("is_archived", false).
				First(r)
			if err != nil {
				return nil, fmt.Errorf("assignee @%s not found", args.AssigneeHandle)
			}
			assigneeID = &a.ID
		}
		thread := models.Thread{
			ChannelID:           ch.ID,
			ProjectID:           projectID,
			Title:               strings.TrimSpace(args.Title),
			Status:              "open",
			CreatedByIdentityID: actor.ID,
			AssigneeIdentityID:  assigneeID,
			GithubRepo:          args.GithubRepo,
			GithubIssueNumber:   args.GithubIssueNumber,
			GithubKind:          args.GithubKind,
			GithubURL:           args.GithubURL,
			GithubSyncEnabled:   args.GithubSyncEnabled,
			LastActivityAt:      time.Now().UTC(),
		}
		if err := model.Create(r, &thread); err != nil {
			return nil, err
		}
		board.NotifyThreadUpdated(r, &thread)
		var initial *commands.PostAndCommandResult
		if strings.TrimSpace(args.Body) != "" {
			initial, err = commands.PostMessageAndRun(r, board.PostMessageInput{
				ThreadID:         thread.ID,
				SenderIdentityID: actor.ID,
				Body:             args.Body,
			})
			if err != nil {
				return nil, err
			}
		}
		return map[string]any{"thread": thread, "initial_post": initial}, nil

	case "board_post_message":
		args, err := decodeArgs[struct {
			ThreadID         int64  `json:"thread_id"`
			Body             string `json:"body"`
			ReplyToMessageID *int64 `json:"reply_to_message_id"`
			ForceGitHubSync  bool   `json:"force_github_sync"`
		}](rawArgs)
		if err != nil {
			return nil, err
		}
		thread, err := model.Find[models.Thread](r, args.ThreadID)
		if err != nil {
			return nil, err
		}
		ok, err := models.CanIdentityAccessChannelID(r, thread.ChannelID, actor)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("access denied: private channel")
		}
		return commands.PostMessageAndRun(r, board.PostMessageInput{
			ThreadID:         args.ThreadID,
			SenderIdentityID: actor.ID,
			ReplyToMessageID: args.ReplyToMessageID,
			Body:             args.Body,
			ForceGitHubSync:  args.ForceGitHubSync,
		})

	case "board_delegate":
		args, err := decodeArgs[struct {
			ThreadID        int64  `json:"thread_id"`
			RecipientHandle string `json:"recipient_handle"`
			ProjectSlug     string `json:"project_slug"`
			Body            string `json:"body"`
			AssignThread    bool   `json:"assign_thread"`
		}](rawArgs)
		if err != nil {
			return nil, err
		}
		thread, err := model.Find[models.Thread](r, args.ThreadID)
		if err != nil {
			return nil, err
		}
		ok, err := models.CanIdentityAccessChannelID(r, thread.ChannelID, actor)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("access denied: private channel")
		}
		return board.Delegate(r, board.DelegateInput{
			ThreadID:         args.ThreadID,
			SenderIdentityID: actor.ID,
			RecipientHandle:  args.RecipientHandle,
			ProjectSlug:      args.ProjectSlug,
			Body:             args.Body,
			AssignThread:     args.AssignThread,
		})

	case "board_check_inbox":
		args, err := decodeArgs[struct {
			State   string `json:"state"`
			Project string `json:"project"`
		}](rawArgs)
		if err != nil {
			return nil, err
		}
		state := strings.TrimSpace(args.State)
		if state == "" {
			state = "unread"
		}
		q := model.Query[models.InboxItem]().
			WhereEq("recipient_identity_id", actor.ID).
			WhereEq("state", state).
			OrderBy("id").
			Limit(50)
		if strings.TrimSpace(args.Project) != "" {
			proj, pErr := models.ResolveProject(r, nil, args.Project)
			if pErr != nil || proj == nil {
				return nil, fmt.Errorf("project %q not found", args.Project)
			}
			q = q.WhereEq("project_id", proj.ID)
		}
		items, err := q.Get(r)
		if err != nil {
			return nil, err
		}
		entries, err := board.HydrateInboxEntries(r, items)
		if err != nil {
			return nil, err
		}
		visibleSet, err := models.VisibleChannelIDSetForIdentity(r, actor)
		if err != nil {
			return nil, err
		}
		filtered := make([]board.InboxEntry, 0, len(entries))
		for _, entry := range entries {
			if entry.Thread.ID == 0 || visibleSet[entry.Thread.ChannelID] {
				filtered = append(filtered, entry)
			}
		}
		return map[string]any{"items": filtered}, nil

	case "board_claim_inbox":
		args, err := decodeArgs[struct {
			Limit        int      `json:"limit"`
			LeaseSeconds int      `json:"lease_seconds"`
			ClaimedBy    string   `json:"claimed_by"`
			Project      string   `json:"project"`
			Projects     []string `json:"projects"`
		}](rawArgs)
		if err != nil {
			return nil, err
		}
		var refs []string
		if strings.TrimSpace(args.Project) != "" {
			refs = append(refs, strings.TrimSpace(args.Project))
		}
		refs = append(refs, args.Projects...)
		var projectIDs []int64
		if len(refs) > 0 {
			projectIDs, err = models.ResolveProjectIDs(r, refs)
			if err != nil {
				return nil, err
			}
		}
		entries, err := board.ClaimInboxForProjects(r, actor.ID, projectIDs, args.Limit, args.LeaseSeconds, args.ClaimedBy)
		if err != nil {
			return nil, err
		}
		return map[string]any{"items": entries}, nil

	case "board_claim_inbox_item", "board_renew_inbox", "board_fail_inbox":
		args, err := decodeArgs[struct {
			InboxID      int64  `json:"inbox_id"`
			LeaseSeconds int    `json:"lease_seconds"`
			ClaimedBy    string `json:"claimed_by"`
			Error        string `json:"error"`
		}](rawArgs)
		if err != nil {
			return nil, err
		}
		if args.InboxID <= 0 || args.LeaseSeconds < 0 || args.LeaseSeconds > 3600 {
			return nil, fmt.Errorf("invalid inbox ID or lease duration")
		}
		if name == "board_claim_inbox_item" {
			entry, err := board.ClaimInboxItem(r, actor.ID, args.InboxID, args.LeaseSeconds, args.ClaimedBy)
			if err != nil {
				return nil, err
			}
			return map[string]any{"item": entry}, nil
		}
		var item models.InboxItem
		if name == "board_renew_inbox" {
			item, err = board.RenewInbox(r, actor.ID, args.InboxID, args.LeaseSeconds)
		} else {
			if strings.TrimSpace(args.Error) == "" {
				return nil, fmt.Errorf("error is required")
			}
			item, err = board.FailInbox(r, actor.ID, args.InboxID, args.Error)
		}
		if err != nil {
			return nil, err
		}
		return map[string]any{"inbox_item": item}, nil

	case "board_ack_inbox":
		args, err := decodeArgs[struct {
			InboxID int64 `json:"inbox_id"`
		}](rawArgs)
		if err != nil {
			return nil, err
		}
		item, err := board.AckInbox(r, actor.ID, args.InboxID)
		if err != nil {
			return nil, err
		}
		return map[string]any{"inbox_item": item}, nil

	case "board_run_command":
		args, err := decodeArgs[struct {
			ThreadID int64  `json:"thread_id"`
			Command  string `json:"command"`
			Args     string `json:"args"`
		}](rawArgs)
		if err != nil {
			return nil, err
		}
		thread, err := model.Find[models.Thread](r, args.ThreadID)
		if err != nil {
			return nil, err
		}
		ok, err := models.CanIdentityAccessChannelID(r, thread.ChannelID, actor)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("access denied: private channel")
		}
		run, err := commands.Execute(r, commands.ExecuteInput{
			CommandName:           args.Command,
			ThreadID:              args.ThreadID,
			TriggeredByIdentityID: actor.ID,
			Args:                  args.Args,
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"command_run": run}, nil

	case "board_sync_github":
		args, err := decodeArgs[struct {
			ThreadID  int64  `json:"thread_id"`
			MessageID *int64 `json:"message_id"`
		}](rawArgs)
		if err != nil {
			return nil, err
		}
		thread, err := model.Find[models.Thread](r, args.ThreadID)
		if err != nil {
			return nil, err
		}
		ok, err := models.CanIdentityAccessChannelID(r, thread.ChannelID, actor)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("access denied: private channel")
		}
		var msg models.Message
		if args.MessageID != nil && *args.MessageID > 0 {
			msg, err = model.Query[models.Message]().WhereEq("id", *args.MessageID).WhereEq("thread_id", thread.ID).First(r)
		} else {
			msg, err = model.Query[models.Message]().WhereEq("thread_id", thread.ID).OrderByDesc("id").First(r)
		}
		if err != nil {
			return nil, err
		}
		commentID, err := board.PushMessageToGitHub(r, &thread, &msg)
		if err != nil {
			return nil, err
		}
		return map[string]any{"github_comment_id": commentID, "message_id": msg.ID, "thread_id": thread.ID}, nil

	default:
		return nil, fmt.Errorf("unknown tool %q", name)
	}
}
