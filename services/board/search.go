package board

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/db"

	"app/models"
)

var ErrInvalidSearch = errors.New("invalid search query, scope or filters")
var ErrSearchAccess = errors.New("access denied: private channel")

type SearchInput struct {
	Query             string  `json:"q"`
	VisibleChannelIDs []int64 `json:"-"`
	ChannelID         int64   `json:"channel_id"`
	ProjectID         int64   `json:"project_id"`
	Status            string  `json:"status"`
	SenderIdentityID  int64   `json:"sender_identity_id"`
	Scope             string  `json:"scope"`
	Limit             int     `json:"limit"`
	Offset            int     `json:"offset"`
}

type SearchResult struct {
	Threads         []ThreadSearchHit  `json:"threads"`
	Messages        []MessageSearchHit `json:"messages"`
	HasMoreThreads  bool               `json:"has_more_threads"`
	HasMoreMessages bool               `json:"has_more_messages"`
	TotalThreads    int64              `json:"total_threads"`
	TotalMessages   int64              `json:"total_messages"`
}

type ThreadSearchHit struct {
	ThreadID         int64     `json:"thread_id"`
	ThreadTitle      string    `json:"thread_title"`
	ThreadStatus     string    `json:"thread_status"`
	ChannelID        int64     `json:"channel_id"`
	ChannelSlug      string    `json:"channel_slug"`
	ChannelIsPrivate bool      `json:"channel_is_private"`
	ProjectSlug      string    `json:"project_slug"`
	SenderHandle     string    `json:"sender_handle"`
	SenderVendor     string    `json:"sender_vendor"`
	CreatedAt        time.Time `json:"created_at"`
}

type MessageSearchHit struct {
	ThreadSearchHit
	MessageID int64  `json:"message_id"`
	Snippet   string `json:"snippet"`
}

func SearchForIdentity(ctx context.Context, actor *models.Identity, in SearchInput) (*SearchResult, error) {
	channels, err := models.VisibleChannelsForIdentity(ctx, actor)
	if err != nil {
		return nil, err
	}
	in.VisibleChannelIDs = nil
	allowed := in.ChannelID == 0
	for _, ch := range channels {
		in.VisibleChannelIDs = append(in.VisibleChannelIDs, ch.ID)
		if ch.ID == in.ChannelID {
			allowed = true
		}
	}
	if !allowed {
		return nil, ErrSearchAccess
	}
	return Search(ctx, in)
}

func Search(ctx context.Context, in SearchInput) (*SearchResult, error) {
	in.Query = strings.TrimSpace(in.Query)
	if in.Query == "" || utf8.RuneCountInString(in.Query) > 500 || strings.ContainsRune(in.Query, 0) || in.Limit < 0 || in.Offset < 0 || in.SenderIdentityID < 0 || in.ChannelID < 0 || in.ProjectID < 0 {
		return nil, ErrInvalidSearch
	}
	switch in.Scope {
	case "", "all", "threads", "messages":
	default:
		return nil, ErrInvalidSearch
	}
	switch in.Status {
	case "", "open", "in_progress", "review", "blocked", "done":
	default:
		return nil, ErrInvalidSearch
	}
	if in.Limit == 0 {
		in.Limit = 20
	}
	in.Limit = min(in.Limit, 50)
	result := &SearchResult{Threads: []ThreadSearchHit{}, Messages: []MessageSearchHit{}}
	if len(in.VisibleChannelIDs) == 0 {
		return result, nil
	}
	var err error
	if in.Scope != "messages" {
		result.Threads, result.TotalThreads, err = searchHits[ThreadSearchHit](ctx, in, false)
		if err != nil {
			return nil, err
		}
		result.HasMoreThreads = result.TotalThreads-int64(in.Offset) > int64(len(result.Threads))
	}
	if in.Scope != "threads" {
		result.Messages, result.TotalMessages, err = searchHits[MessageSearchHit](ctx, in, true)
		if err != nil {
			return nil, err
		}
		result.HasMoreMessages = result.TotalMessages-int64(in.Offset) > int64(len(result.Messages))
		for i := range result.Messages {
			hit := &result.Messages[i]
			hit.Snippet = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
				switch r {
				case '<':
					return '‹'
				case '>':
					return '›'
				}
				return r
			}, hit.Snippet)), " ")
		}
	}
	return result, nil
}

func searchHits[T any](ctx context.Context, in SearchInput, messages bool) ([]T, int64, error) {
	columns := `t.id as thread_id, t.title as thread_title, t.status as thread_status,
		c.id as channel_id, c.slug as channel_slug, c.is_private as channel_is_private,
		coalesce(p.slug, '') as project_slug, s.handle as sender_handle, s.vendor as sender_vendor`
	from := ` from threads t
		join channels c on c.id = t.channel_id
		left join projects p on p.id = t.project_id `
	field, sender, order := "t.title", "t.created_by_identity_id", "t.last_activity_at desc,t.id desc"
	var selectArgs []any
	if messages {
		field, sender, order = "m.body", "m.sender_identity_id", "m.id desc"
		from += "join messages m on m.thread_id=t.id "
		columns += `, m.id as message_id, m.created_at,
			case when strpos(lower(m.body), lower(?)) > 0
				then substring(m.body from greatest(1, strpos(lower(m.body), lower(?)) - 75) for 240)
				else left(ts_headline('english', m.body, websearch_to_tsquery('english', ?),
					'StartSel="", StopSel="", MaxWords=28, MinWords=10'), 240)
			end as snippet`
		selectArgs = []any{in.Query, in.Query, in.Query}
	} else {
		columns += ",t.created_at"
	}
	from += "join identities s on s.id=" + sender + " where t.channel_id in (?) and not c.is_archived"
	args := []any{db.In(in.VisibleChannelIDs)}
	if in.ChannelID != 0 {
		from += " and t.channel_id=?"
		args = append(args, in.ChannelID)
	}
	if in.ProjectID != 0 {
		from += " and t.project_id=?"
		args = append(args, in.ProjectID)
	}
	if in.Status != "" {
		from += " and t.status=?"
		args = append(args, in.Status)
	}
	if in.SenderIdentityID != 0 {
		from += " and s.id=?"
		args = append(args, in.SenderIdentityID)
	}
	literal := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(in.Query)
	from += " and (to_tsvector('english'," + field + ") @@ websearch_to_tsquery('english',?) or " + field + " ilike ? escape '!')"
	args = append(args, in.Query, "%"+literal+"%")
	total, err := db.SelectOne[int64](ctx, "select count(*)"+from, args...)
	if err != nil || total <= int64(in.Offset) {
		return []T{}, total, err
	}
	query := "select " + columns + from + " order by " + order + " limit ? offset ?"
	rows, err := db.Select[T](ctx, query, append(append(selectArgs, args...), in.Limit, in.Offset)...)
	return rows, total, err
}
