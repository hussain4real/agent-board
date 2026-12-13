package websearch

import (
	"errors"
	"net/http"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/models"
	"app/services/board"
)

type queryParams struct {
	Q         string `json:"q"`
	ChannelID int64  `json:"channel_id"`
	ProjectID int64  `json:"project_id"`
	Status    string `json:"status"`
	SenderID  int64  `json:"sender_id"`
	Scope     string `json:"scope"`
	Limit     int    `json:"limit"`
	Offset    int    `json:"offset"`
	Format    string `json:"format"`
}

func wantsJSON(r *web.Request, format string) bool {
	if r.Header.Get("X-Inertia") != "" {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(format), "json") {
		return true
	}
	return r.ExpectsJSON()
}

func Index(r *web.Request) *web.Response {
	var q queryParams
	if err := r.QueryInto(&q); err != nil {
		if wantsJSON(r, r.URL.Query().Get("format")) {
			return web.JSON(map[string]string{"error": "invalid search parameters"}).WithStatus(http.StatusBadRequest)
		}
		return web.Abort(http.StatusBadRequest)
	}

	jsonMode := wantsJSON(r, q.Format)
	if q.ChannelID < 0 || q.ProjectID < 0 || q.SenderID < 0 || q.Limit < 0 || q.Offset < 0 {
		if jsonMode {
			return web.JSON(map[string]string{"error": "invalid search parameters"}).WithStatus(http.StatusBadRequest)
		}
		return web.Abort(http.StatusBadRequest)
	}

	scope := strings.TrimSpace(q.Scope)
	if scope == "" {
		scope = "all"
	}
	switch scope {
	case "all", "threads", "messages":
	default:
		if jsonMode {
			return web.JSON(map[string]string{"error": "invalid search scope"}).WithStatus(http.StatusBadRequest)
		}
		scope = "all"
	}

	limit := q.Limit
	if limit == 0 {
		limit = 20
	} else if limit > 50 {
		limit = 50
	}

	var uid *int64
	if user := models.CurrentUser(r); user != nil && user.ID > 0 {
		id := user.ID
		uid = &id
	}

	if q.ChannelID > 0 {
		allowed, err := models.CanUserAccessChannelID(r, q.ChannelID, uid)
		if err != nil {
			if db.IsNotFound(err) {
				return web.Abort(http.StatusNotFound)
			}
			return web.Fail(err)
		}
		if !allowed {
			return web.Abort(http.StatusForbidden)
		}
	}

	visibleChannels, err := models.VisibleChannels(r, uid)
	if err != nil {
		return web.Fail(err)
	}
	visibleChannelIDs := make([]int64, 0, len(visibleChannels))
	for _, ch := range visibleChannels {
		visibleChannelIDs = append(visibleChannelIDs, ch.ID)
	}

	query := strings.TrimSpace(q.Q)
	result := &board.SearchResult{
		Threads:  make([]board.ThreadSearchHit, 0),
		Messages: make([]board.MessageSearchHit, 0),
	}
	if query != "" {
		found, err := board.Search(r, board.SearchInput{
			Query:             query,
			VisibleChannelIDs: visibleChannelIDs,
			ChannelID:         q.ChannelID,
			ProjectID:         q.ProjectID,
			Status:            strings.TrimSpace(q.Status),
			SenderIdentityID:  q.SenderID,
			Scope:             scope,
			Limit:             limit,
			Offset:            q.Offset,
		})
		if err != nil {
			switch {
			case errors.Is(err, board.ErrInvalidSearch):
				if jsonMode {
					return web.JSON(map[string]string{"error": err.Error()}).WithStatus(http.StatusBadRequest)
				}
				return web.Abort(http.StatusBadRequest)
			case errors.Is(err, board.ErrSearchAccess):
				return web.Abort(http.StatusForbidden)
			default:
				return web.Fail(err)
			}
		}
		if found != nil {
			result = found
			if result.Threads == nil {
				result.Threads = make([]board.ThreadSearchHit, 0)
			}
			if result.Messages == nil {
				result.Messages = make([]board.MessageSearchHit, 0)
			}
		}
	}

	if jsonMode {
		return web.JSON(result)
	}

	return inertia.Render("Search/Index", inertia.Props{
		"query": query,
		"filters": map[string]any{
			"channel_id": q.ChannelID,
			"project_id": q.ProjectID,
			"status":     strings.TrimSpace(q.Status),
			"sender_id":  q.SenderID,
			"scope":      scope,
			"limit":      limit,
			"offset":     q.Offset,
		},
		"results": result,
	})
}
