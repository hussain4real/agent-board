package setup

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode/utf8"

	_ "modernc.org/sqlite"
)

//go:embed schema/*.sql
var schema embed.FS

type Profile struct {
	Origin    string `json:"origin"`
	Workspace string `json:"workspace"`
	Owner     int64  `json:"owner"`
	DeviceID  int64  `json:"device_id"`
}

func (p Profile) Key() string {
	return Challenge(fmt.Sprintf("%s\n%s\n%d\n%d", p.Origin, p.Workspace, p.Owner, p.DeviceID))
}

func SchemaVersion() int {
	files, _ := schema.ReadDir("schema")
	return len(files)
}

type Cache struct {
	Profile
	db *sql.DB
}

func openDB(path string) (*sql.DB, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	filename := filepath.ToSlash(absolute)
	if runtime.GOOS == "windows" {
		filename = "/" + filename
	}
	// Serialize write transactions up front. Upgrading a deferred reader
	// to a writer can return SQLITE_BUSY immediately despite busy_timeout.
	uri := url.URL{Scheme: "file", Path: filename, RawQuery: "mode=rw&_txlock=immediate&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=synchronous(FULL)&_pragma=secure_delete(ON)"}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}
func Open(root string, profile Profile) (*Cache, error) {
	if profile.Origin == "" || profile.Workspace == "" || profile.Owner <= 0 || profile.DeviceID <= 0 {
		return nil, errors.New("incomplete profile")
	}
	dir := filepath.Join(root, profile.Key())
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "board.sqlite")
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	db, err := openDB(path)
	if err != nil {
		return nil, err
	}
	c := &Cache{Profile: profile, db: db}
	if err := c.init(); err != nil {
		db.Close()
		return nil, err
	}
	return c, nil
}
func (c *Cache) Close() error { return c.db.Close() }

func (c *Cache) init() error {
	files, err := schema.ReadDir("schema")
	if err != nil {
		return err
	}
	var current int
	if err = c.db.QueryRow("PRAGMA user_version").Scan(&current); err != nil {
		return err
	}
	if current == len(files) {
		return c.verifyProfile(c.db)
	}
	if _, err = c.db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		return err
	}
	return c.transaction(context.Background(), func(tx *sql.Tx) error {
		var version int
		if err := tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
			return err
		}
		if version > len(files) {
			return errors.New("a newer version of Board owns this profile")
		}
		for i := version; i < len(files); i++ {
			migration, err := schema.ReadFile("schema/" + files[i].Name())
			if err != nil {
				return err
			}
			if _, err = tx.Exec(string(migration)); err != nil {
				return err
			}
			if _, err = tx.Exec(fmt.Sprintf("PRAGMA user_version=%d", i+1)); err != nil {
				return err
			}
		}
		if version == 0 {
			if _, err = tx.Exec(`INSERT INTO profile(singleton,origin,workspace,owner,device_id) VALUES(1,?,?,?,?)`,
				c.Origin, c.Workspace, c.Owner, c.DeviceID); err != nil {
				return err
			}
		}
		return c.verifyProfile(tx)
	})
}
func (c *Cache) verifyProfile(q interface{ QueryRow(string, ...any) *sql.Row }) error {
	var stored Profile
	if err := q.QueryRow("SELECT origin,workspace,owner,device_id FROM profile").Scan(&stored.Origin, &stored.Workspace, &stored.Owner, &stored.DeviceID); err != nil {
		return err
	}
	if stored != c.Profile {
		return errors.New("cached workspace or account does not match")
	}
	return nil
}
func (c *Cache) transaction(ctx context.Context, fn func(*sql.Tx) error) error {
	return c.withTx(ctx, false, fn)
}
func (c *Cache) read(ctx context.Context, fn func(*sql.Tx) error) error {
	return c.withTx(ctx, true, fn)
}
func (c *Cache) withTx(ctx context.Context, read bool, fn func(*sql.Tx) error) error {
	tx, err := c.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: read})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

type Draft struct {
	ProjectID int64  `json:"project_id"`
	ChannelID int64  `json:"channel_id"`
	ThreadID  int64  `json:"thread_id"`
	Body      string `json:"body"`
}

func (c *Cache) SaveDraft(ctx context.Context, d Draft) error {
	if !utf8.ValidString(d.Body) || strings.ContainsRune(d.Body, 0) || utf8.RuneCountInString(d.Body) > 8192 {
		return errors.New("invalid or oversized draft")
	}
	_, err := c.db.ExecContext(ctx, `INSERT INTO drafts(project_id,channel_id,thread_id,body) VALUES(?,?,?,?)
        ON CONFLICT(project_id,channel_id,thread_id) DO UPDATE SET body=excluded.body`, d.ProjectID, d.ChannelID, d.ThreadID, d.Body)
	return err
}
func emptyText(s string) bool {
	return strings.TrimSpace(strings.ReplaceAll(s, "\uFEFF", "")) == ""
}

func (c *Cache) Enqueue(ctx context.Context, o Operation) (string, error) {
	if o.ID == "" {
		o.ID = Secret()
	}
	if len(o.ID) < 16 || len(o.ID) > 64 || strings.Trim(o.ID, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_") != "" ||
		!slices.Contains([]string{"send", "delete", "edit"}, o.Action) || (o.Action != "delete" && emptyText(o.Body)) ||
		!utf8.ValidString(o.Body) || utf8.RuneCountInString(o.Body) > 8192 || strings.ContainsRune(o.Body, 0) ||
		!utf8.ValidString(o.Title) || strings.ContainsRune(o.Title, 0) ||
		o.ProjectID <= 0 || o.ChannelID <= 0 || o.ThreadID < 0 || o.Target < 0 || (o.RequireRoute && o.Target == 0) ||
		o.ProjectID >= 1<<53 || o.ChannelID >= 1<<53 || o.ThreadID >= 1<<53 || o.Target >= 1<<53 || o.MessageID >= 1<<53 || o.Version >= 1<<53 ||
		(o.ThreadID == 0 && emptyText(o.Title)) || utf8.RuneCountInString(o.Title) > 120 ||
		(o.Action != "send" && (o.MessageID <= 0 || o.Version <= 0 || o.Target != 0 || o.ThreadID == 0)) ||
		(o.Action == "send" && (o.Version != 0 || o.MessageID != 0)) {
		return "", errors.New("invalid offline operation")
	}
	data, err := json.Marshal(o)
	if err != nil {
		return "", err
	}
	err = c.transaction(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT INTO outbox(id,project_id,channel_id,data) VALUES(?,?,?,?)
            ON CONFLICT(id) DO NOTHING`, o.ID, o.ProjectID, o.ChannelID, string(data)); err != nil {
			return err
		}
		var saved string
		if err := tx.QueryRow("SELECT data FROM outbox WHERE id=?", o.ID).Scan(&saved); err != nil {
			return err
		}
		if saved != string(data) {
			return errors.New("operation ID already used")
		}
		if o.Action == "send" {
			_, err := tx.Exec("DELETE FROM drafts WHERE project_id=? AND channel_id=? AND thread_id=? AND body=?", o.ProjectID, o.ChannelID, o.ThreadID, o.Body)
			return err
		}
		return nil
	})
	return o.ID, err
}

type Pending struct {
	Operation
	Status string `json:"status"`
}
type Snapshot struct {
	Profile
	History        string     `json:"history"`
	Actor          int64      `json:"actor"`
	ReceivedAt     int64      `json:"received_at"`
	Startup        bool       `json:"startup"`
	Disconnected   bool       `json:"disconnected"`
	ReplyConflicts int        `json:"reply_conflicts"`
	Messages       []Message  `json:"messages"`
	Channels       []Channel  `json:"channels"`
	Identities     []Identity `json:"identities"`
	Drafts         []Draft    `json:"drafts"`
	Pending        []Pending  `json:"pending"`
	Routes         []Route    `json:"routes"`
}

func readJSON[T any](tx *sql.Tx, query string, dst *[]T, args ...any) error {
	rows, err := tx.Query(query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	*dst = []T{}
	for rows.Next() {
		var data []byte
		var value T
		if err = rows.Scan(&data); err != nil {
			return err
		}
		if err = json.Unmarshal(data, &value); err != nil {
			return err
		}
		*dst = append(*dst, value)
	}
	return rows.Err()
}
func (c *Cache) Snapshot(ctx context.Context) (Snapshot, error) {
	return c.View(ctx, "", true)
}

// A desktop refresh reads messages only when their committed revision changes.
// CLI diagnostics never need to deserialize private history or drafts.
func (c *Cache) View(ctx context.Context, known string, desktop bool) (Snapshot, error) {
	s := Snapshot{Profile: c.Profile}
	err := c.read(ctx, func(tx *sql.Tx) error {
		if err := tx.QueryRow("SELECT actor,received_at,startup,disconnected FROM profile").Scan(&s.Actor, &s.ReceivedAt, &s.Startup, &s.Disconnected); err != nil {
			return err
		}
		if err := readJSON(tx, `SELECT json_set(data,'$.paused',max(paused,disconnecting,coalesce(json_extract(data,'$.paused'),0))) FROM routes ORDER BY id`, &s.Routes); err != nil {
			return err
		}
		if err := tx.QueryRow("SELECT count(*) FROM attempts WHERE stage='reply-conflict'").Scan(&s.ReplyConflicts); err != nil {
			return err
		}
		if !desktop {
			return nil
		}
		if err := tx.QueryRow("SELECT revision||'/'||cursor FROM profile").Scan(&s.History); err != nil {
			return err
		}
		if s.History != known {
			if err := readJSON(tx, "SELECT data FROM messages ORDER BY id", &s.Messages); err != nil {
				return err
			}
		}
		if err := readJSON(tx, "SELECT data FROM channels ORDER BY project_id,channel_id", &s.Channels); err != nil {
			return err
		}
		if err := readJSON(tx, "SELECT data FROM identities ORDER BY id", &s.Identities); err != nil {
			return err
		}
		if err := readJSON(tx, `SELECT json_object('project_id',project_id,'channel_id',channel_id,'thread_id',thread_id,'body',body) FROM drafts`, &s.Drafts); err != nil {
			return err
		}
		if err := readJSON(tx, "SELECT json_set(data,'$.status',state) FROM outbox ORDER BY rowid", &s.Pending); err != nil {
			return err
		}
		return nil
	})
	return s, err
}

func (c *Cache) DiscardConflict(ctx context.Context, id string) error {
	_, err := c.db.ExecContext(ctx, "DELETE FROM outbox WHERE id=? AND state='conflict'", id)
	return err
}
