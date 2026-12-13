package api

import (
	"errors"
	"net/http"
	"strconv"

	"go.laravel.com/web"

	"app/models"
	"app/services/board"
)

// QueryInto tolerates malformed optional fields. Never silently discard a requested boundary or filter.
func readPageQuery(r *web.Request, dst any, keys ...string) error {
	values := r.URL.Query()
	for _, k := range keys {
		if !values.Has(k) {
			continue
		}
		n, err := strconv.ParseInt(values.Get(k), 10, 64)
		if err != nil || n < 0 || n == 0 && k != "offset" || len(values[k]) != 1 {
			return board.ErrInvalidPagination
		}
	}
	return r.QueryInto(dst)
}

func messagePage(r *web.Request, threadID int64) (board.MessagePage, error) {
	var in board.MessagePageInput
	if err := readPageQuery(r, &in, "limit", "before_id", "after_id", "around_id"); err != nil {
		return board.MessagePage{}, err
	}
	in.ThreadID = threadID
	in.Unpaged = in.Limit == 0 && in.BeforeID == 0 && in.AfterID == 0 && in.AroundID == 0
	return board.ListThreadMessages(r, in)
}

func pageError(err error) *web.Response {
	switch {
	case errors.Is(err, board.ErrInvalidPagination):
		return web.Invalid("pagination", err.Error())
	case errors.Is(err, board.ErrMessageNotFound):
		return web.Abort(http.StatusNotFound)
	case errors.Is(err, board.ErrSearchAccess):
		return web.Abort(http.StatusForbidden)
	case errors.Is(err, board.ErrInvalidSearch):
		return web.Invalid("q", err.Error())
	default:
		return web.Fail(err)
	}
}

func Search(r *web.Request) *web.Response {
	var in board.SearchInput
	if err := readPageQuery(r, &in, "channel_id", "project_id", "sender_identity_id", "limit", "offset"); err != nil {
		return pageError(err)
	}
	result, err := board.SearchForIdentity(r, r.User[models.Identity](), in)
	if err != nil {
		return pageError(err)
	}
	return web.JSON(result)
}
