package channelthreads

import (
	"errors"
	"net/http"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/services/board"
)

type queryParams struct {
	Cursor    string `json:"cursor"`
	Status    string `json:"status"`
	ProjectID int64  `json:"project_id"`
	Limit     int    `json:"limit"`
}

func Index(r *web.Request) *web.Response {
	slug := strings.TrimSpace(r.PathValue("slug"))
	if slug == "" {
		return web.Abort(http.StatusNotFound)
	}

	ch, err := model.Query[models.Channel]().WhereEq("slug", slug).First(r)
	if err != nil {
		return web.Fail(err)
	}

	var uid *int64
	if user := models.CurrentUser(r); user != nil && user.ID > 0 {
		id := user.ID
		uid = &id
	}
	allowed, err := models.CanUserAccessChannel(r, &ch, uid)
	if err != nil {
		return web.Fail(err)
	}
	if !allowed {
		return web.Abort(http.StatusForbidden)
	}

	var q queryParams
	if err := r.QueryInto(&q); err != nil {
		return web.JSON(map[string]string{"error": "invalid pagination parameters"}).WithStatus(http.StatusBadRequest)
	}
	if q.Limit < 0 || q.ProjectID < 0 {
		return web.JSON(map[string]string{"error": "invalid pagination parameters"}).WithStatus(http.StatusBadRequest)
	}
	limit := q.Limit
	if limit == 0 {
		limit = 50
	} else if limit > 100 {
		limit = 100
	}

	page, err := board.ListChannelThreads(r, board.ThreadListInput{
		ChannelID: ch.ID,
		Status:    strings.TrimSpace(q.Status),
		ProjectID: q.ProjectID,
		Limit:     limit,
		Cursor:    strings.TrimSpace(q.Cursor),
	})
	if err != nil {
		if errors.Is(err, board.ErrInvalidPagination) {
			return web.JSON(map[string]string{"error": err.Error()}).WithStatus(http.StatusBadRequest)
		}
		return web.Fail(err)
	}

	if page.Threads == nil {
		page.Threads = make([]models.Thread, 0)
	}
	now := date.Now(r).UTC()
	for i := range page.Threads {
		if page.Threads[i].CreatedBy != nil {
			page.Threads[i].CreatedBy.Status = board.EffectiveIdentityStatus(r, page.Threads[i].CreatedBy, now)
		}
		if page.Threads[i].Assignee != nil {
			page.Threads[i].Assignee.Status = board.EffectiveIdentityStatus(r, page.Threads[i].Assignee, now)
		}
	}

	return web.JSON(page)
}
