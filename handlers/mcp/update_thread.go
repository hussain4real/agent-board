package mcp

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/services/board"
)

func updateThread(r *web.Request, actor *models.Identity, raw json.RawMessage) (any, error) {
	args, err := decodeArgs[struct {
		ThreadID int64   `json:"thread_id"`
		Title    *string `json:"title"`
		Status   *string `json:"status"`
		Assignee *string `json:"assignee_handle"`
	}](raw)
	if err != nil {
		return nil, err
	}
	thread, err := model.Find[models.Thread](r, args.ThreadID)
	if err != nil {
		return nil, err
	}
	allowed, err := models.CanIdentityAccessChannelID(r, thread.ChannelID, actor)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, errors.New("access denied: private channel")
	}
	updates := db.Values{}
	if args.Title != nil {
		title := strings.TrimSpace(*args.Title)
		if title == "" || utf8.RuneCountInString(title) > 255 {
			return nil, errors.New("title must be 1 to 255 characters")
		}
		updates["title"] = title
	}
	if args.Status != nil {
		switch *args.Status {
		case "open", "in_progress", "review", "blocked", "done":
			updates["status"] = *args.Status
		default:
			return nil, errors.New("invalid thread status")
		}
	}
	if args.Assignee != nil {
		updates["assignee_identity_id"] = nil
		if strings.TrimSpace(*args.Assignee) != "" {
			assignee, err := model.Query[models.Identity]().WhereEq("handle", models.SanitizeHandle(*args.Assignee)).WhereEq("is_archived", false).First(r)
			if err != nil {
				return nil, errors.New("assignee not found")
			}
			allowed, err := models.CanIdentityAccessChannelID(r, thread.ChannelID, &assignee)
			if err != nil {
				return nil, err
			}
			if !allowed {
				return nil, errors.New("assignee cannot access channel")
			}
			updates["assignee_identity_id"] = assignee.ID
		}
	}
	if len(updates) == 0 {
		return nil, errors.New("provide title, status or assignee_handle")
	}
	if err := model.Update(r, &thread, updates); err != nil {
		return nil, err
	}
	updated, err := model.Find[models.Thread](r, thread.ID)
	if err != nil {
		return nil, err
	}
	board.NotifyThreadUpdated(r, &updated)
	return map[string]any{"thread": updated}, nil
}
