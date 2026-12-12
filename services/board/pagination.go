package board

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

var (
	ErrInvalidPagination = errors.New("invalid pagination parameters")
	ErrMessageNotFound   = errors.New("message not found in thread")
)

type ThreadListInput struct {
	ChannelID int64
	Status    string
	ProjectID int64
	Limit     int
	Cursor    string
	Unpaged   bool
}

type ThreadPage struct {
	Threads    []models.Thread  `json:"threads"`
	Pagination ThreadPagination `json:"pagination"`
}

type ThreadPagination struct {
	Limit      int    `json:"limit"`
	HasMore    bool   `json:"has_more"`
	NextCursor string `json:"next_cursor"`
	TotalCount int64  `json:"total_count"`
}

type threadCursor struct {
	Time time.Time `json:"time"`
	ID   int64     `json:"id"`
}

func pageLimit(limit int) int {
	if limit == 0 {
		return 50
	}
	return min(limit, 100)
}

func ListChannelThreads(ctx context.Context, in ThreadListInput) (ThreadPage, error) {
	var page ThreadPage
	if in.Limit < 0 || in.ProjectID < 0 || (in.Unpaged && (in.Limit != 0 || in.Cursor != "")) {
		return page, ErrInvalidPagination
	}
	q := model.Query[models.Thread]().WhereEq("channel_id", in.ChannelID)
	if status := strings.TrimSpace(in.Status); status != "" {
		q = q.WhereEq("status", status)
	}
	if in.ProjectID > 0 {
		q = q.WhereEq("project_id", in.ProjectID)
	}
	var cursor threadCursor
	if in.Cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(in.Cursor)
		if err != nil || json.Unmarshal(raw, &cursor) != nil || cursor.ID <= 0 || cursor.Time.IsZero() {
			return page, ErrInvalidPagination
		}
	}
	p := &page.Pagination
	if !in.Unpaged {
		count, err := q.Count(ctx)
		if err != nil {
			return page, err
		}
		p.TotalCount = int64(count)
		p.Limit = pageLimit(in.Limit)
		if in.Cursor != "" {
			q = q.WhereRaw("(last_activity_at, id) < (?, ?)", cursor.Time, cursor.ID)
		}
		q = q.Limit(p.Limit + 1)
	}
	threads, err := q.With("created_by", "assignee", "project").OrderByDesc("last_activity_at").OrderByDesc("id").Get(ctx)
	if err != nil {
		return page, err
	}
	if in.Unpaged {
		p.TotalCount = int64(len(threads))
		p.Limit = len(threads)
	} else if len(threads) > p.Limit {
		threads = threads[:p.Limit]
		last := threads[len(threads)-1]
		raw, err := json.Marshal(threadCursor{last.LastActivityAt, last.ID})
		if err != nil {
			return page, err
		}
		p.HasMore = true
		p.NextCursor = base64.RawURLEncoding.EncodeToString(raw)
	}
	page.Threads = threads
	return page, nil
}

type MessagePageInput struct {
	ThreadID int64 `json:"thread_id"`
	Limit    int   `json:"limit"`
	BeforeID int64 `json:"before_id"`
	AfterID  int64 `json:"after_id"`
	AroundID int64 `json:"around_id"`
	Unpaged  bool  `json:"-"`
}

type MessagePage struct {
	Messages   []models.Message  `json:"messages"`
	Pagination MessagePagination `json:"pagination"`
}

type MessagePagination struct {
	Limit         int   `json:"limit"`
	HasMoreBefore bool  `json:"has_more_before"`
	HasMoreAfter  bool  `json:"has_more_after"`
	OldestID      int64 `json:"oldest_id"`
	NewestID      int64 `json:"newest_id"`
	TotalCount    int64 `json:"total_count"`
	AroundID      int64 `json:"around_id"`
}

func ListThreadMessages(ctx context.Context, in MessagePageInput) (MessagePage, error) {
	var page MessagePage
	anchors := 0
	for _, id := range []int64{in.BeforeID, in.AfterID, in.AroundID} {
		if id < 0 {
			return page, ErrInvalidPagination
		}
		if id != 0 {
			anchors++
		}
	}
	if in.Limit < 0 || anchors > 1 || (in.Unpaged && (in.Limit != 0 || anchors > 0)) {
		return page, ErrInvalidPagination
	}
	q := model.Query[models.Message]().WhereEq("thread_id", in.ThreadID).With("sender")
	p := &page.Pagination
	p.Limit = pageLimit(in.Limit)
	p.AroundID = in.AroundID
	var msgs []models.Message
	var err error
	switch {
	case in.Unpaged:
		msgs, err = q.OrderBy("id").Get(ctx)
		p.Limit = len(msgs)
		p.TotalCount = int64(len(msgs))
	case in.AroundID > 0:
		msgs, err = aroundMessage(ctx, in.ThreadID, in.AroundID, p.Limit)
	case in.AfterID > 0:
		msgs, err = q.Where("id", ">", in.AfterID).OrderBy("id").Limit(p.Limit).Get(ctx)
	default:
		if in.BeforeID > 0 {
			q = q.Where("id", "<", in.BeforeID)
		}
		msgs, err = q.OrderByDesc("id").Limit(p.Limit).Get(ctx)
		slices.Reverse(msgs)
	}
	if err != nil {
		return page, err
	}
	if err = models.HydrateMessageReplies(ctx, msgs); err != nil {
		return page, err
	}
	if len(msgs) > 0 {
		p.OldestID = msgs[0].ID
		p.NewestID = msgs[len(msgs)-1].ID
	}
	if !in.Unpaged {
		bounds, err := db.SelectOne[struct{ Total, FirstID, LastID int64 }](ctx,
			"select count(*) as total, coalesce(min(id),0) as first_id, coalesce(max(id),0) as last_id from messages where thread_id = ?", in.ThreadID)
		if err != nil {
			return page, err
		}
		p.TotalCount = bounds.Total
		p.HasMoreBefore = bounds.Total > 0 && (bounds.FirstID < p.OldestID || len(msgs) == 0 && in.AfterID > 0)
		p.HasMoreAfter = bounds.LastID > p.NewestID && (len(msgs) > 0 || in.BeforeID > 0)
	}
	page.Messages = msgs
	return page, nil
}

func aroundMessage(ctx context.Context, threadID, anchor int64, limit int) ([]models.Message, error) {
	// Bound both index scans even for sparse IDs and targets near either end.
	ids, err := db.Select[int64](ctx, `
		(select id from messages where thread_id = ? and id < ? order by id desc limit ?)
		union all
		(select id from messages where thread_id = ? and id >= ? order by id limit ?)
		order by id`,
		threadID, anchor, limit-1, threadID, anchor, limit)
	if err != nil {
		return nil, err
	}
	at, ok := slices.BinarySearch(ids, anchor)
	if !ok {
		return nil, ErrMessageNotFound
	}
	start := max(0, min(at-limit/2, len(ids)-limit))
	ids = ids[start:min(len(ids), start+limit)]
	return model.Query[models.Message]().WhereEq("thread_id", threadID).WhereIn("id", ids).With("sender").OrderBy("id").Get(ctx)
}
