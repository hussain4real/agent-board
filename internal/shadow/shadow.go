package shadow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"

	"app/relay/migrations"
)

//go:embed project.sql
var projection string

var label = regexp.MustCompile(`^shadow-[a-z0-9_-]{1,64}$`)

//go:embed schema.sql
var schema string

func local(path string, readOnly bool) (*sql.DB, error) {
	absolute, err := filepath.Abs(path)
	if err != nil || filepath.Ext(absolute) != ".sqlite" {
		return nil, errors.New("use a local .sqlite target")
	}
	info, err := os.Lstat(absolute)
	if err != nil || !info.Mode().IsRegular() || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("target must be a private regular file")
	}
	filename := filepath.ToSlash(absolute)
	if runtime.GOOS == "windows" {
		filename = "/" + filename
	}
	mode := "rw"
	if readOnly {
		mode = "ro"
	}
	u := url.URL{Scheme: "file", Path: filename, RawQuery: "mode=" + mode + "&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

func begin(ctx context.Context, pg *sql.DB) (*sql.Tx, string, string, error) {
	tx, err := pg.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, "", "", errors.New("cannot open read-only source snapshot")
	}
	// Database and schema names survive unrelated restores. Bind the snapshot
	// to the cluster and the actual tables visible through this search path.
	tables := make([]string, len(sources))
	for i, s := range sources {
		tables[i] = s.table
	}
	var ro, source string
	var stamp time.Time
	err = tx.QueryRowContext(ctx, `SELECT current_setting('transaction_read_only'),transaction_timestamp(),
        json_build_array(c.system_identifier,d.oid,d.datname,n.oid,n.nspname,
            ARRAY(SELECT name::regclass::oid FROM unnest(string_to_array($1,',')) AS r(name)))::text
        FROM pg_catalog.pg_control_system() c,pg_catalog.pg_database d,pg_catalog.pg_namespace n
        WHERE d.datname=current_database() AND n.nspname=current_schema()`, strings.Join(tables, ",")).Scan(&ro, &stamp, &source)
	if err != nil || ro != "on" || source == "" {
		tx.Rollback()
		return nil, "", "", errors.New("cannot verify read-only PostgreSQL cluster and source tables")
	}
	return tx, fmt.Sprintf("%x", sha256.Sum256([]byte(source))), stamp.UTC().Format(time.RFC3339Nano), nil
}

// Reconcile creates a private shadow or advances a previously verified one.
// The source transaction is always rolled back, even upon success.
func Reconcile(ctx context.Context, pg *sql.DB, path, workspace string) (r Report, err error) {
	if !label.MatchString(workspace) {
		return r, errors.New("choose an explicit shadow- workspace")
	}
	src, key, stamp, err := begin(ctx, pg)
	if err != nil {
		return r, err
	}
	defer src.Rollback()
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	fresh := err == nil
	if fresh {
		file.Close()
		defer func() {
			if err != nil {
				os.Remove(path)
			}
		}()
	} else if !errors.Is(err, os.ErrExist) {
		return r, err
	}
	target, err := local(path, false)
	if err != nil {
		return r, err
	}
	defer target.Close()
	tx, err := target.BeginTx(ctx, nil)
	if err != nil {
		return r, err
	}
	defer tx.Rollback()
	r = Report{Generation: 1, AsOf: stamp, Tables: map[string]Manifest{}}
	if fresh {
		if err = migrations.Apply(tx); err != nil {
			return r, err
		}
		if _, err = tx.Exec(schema); err != nil {
			return r, err
		}
		if _, err = tx.Exec("INSERT INTO workspace(singleton,id,name) VALUES(1,?,'Read-only rehearsal')", workspace); err != nil {
			return r, err
		}
	} else {
		prev, err := verify(tx)
		if err != nil {
			return r, err
		}
		var source, stored string
		if err = tx.QueryRow(`SELECT db_key,id FROM shadow_history,workspace WHERE checkpoint=?`, prev.Generation).Scan(&source, &stored); err != nil || source != key || stored != workspace {
			return r, errors.New("source or workspace differs from checkpoint")
		}
		old, _ := time.Parse(time.RFC3339Nano, prev.AsOf)
		current, _ := time.Parse(time.RFC3339Nano, stamp)
		if current.Before(old) {
			return r, errors.New("source snapshot predates checkpoint")
		}
		r.Generation = prev.Generation + 1
	}
	if _, err = tx.Exec("CREATE TEMP TABLE shadow_seen(kind TEXT,id INTEGER,PRIMARY KEY(kind,id))"); err != nil {
		return r, err
	}
	changed := fresh
	for _, s := range sources {
		m, err := capture(ctx, src, tx, s.table, s.fields, r.Generation)
		if err != nil {
			return r, err
		}
		r.Tables[s.table] = m
		changed = changed || m.Changed+m.Deleted > 0
	}
	if changed {
		if _, err = tx.Exec(projection); err != nil {
			return r, fmt.Errorf("projection failed: %w", err)
		}
	}
	if err = audit(tx, &r); err != nil {
		return r, err
	}
	data, err := json.Marshal(r)
	if err != nil {
		return r, err
	}
	if _, err = tx.Exec("INSERT INTO shadow_history VALUES(?,?,?,?)", r.Generation, stamp, key, string(data)); err != nil {
		return r, err
	}
	if err = tx.Commit(); err != nil {
		return r, err
	}
	return r, nil
}

func verify(tx *sql.Tx) (Report, error) {
	var report Report
	var data string
	var ok string
	if err := tx.QueryRow("SELECT report FROM shadow_history ORDER BY checkpoint DESC LIMIT 1").Scan(&data); err != nil || json.Unmarshal([]byte(data), &report) != nil {
		return report, errors.New("unknown or incomplete shadow database")
	}
	if err := tx.QueryRow("PRAGMA quick_check").Scan(&ok); err != nil || ok != "ok" {
		return report, errors.New("integrity check failed")
	}
	fresh := report
	if err := audit(tx, &fresh); err != nil {
		return report, err
	}
	if fresh.Projection != report.Projection || !maps.Equal(report.Counts, fresh.Counts) || !maps.Equal(report.Issues, fresh.Issues) {
		return report, errors.New("projected data changed outside the migration")
	}
	return fresh, nil
}

func Verify(ctx context.Context, path string) (Report, error) {
	db, err := local(path, true)
	if err != nil {
		return Report{}, err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Report{}, err
	}
	defer tx.Rollback()
	return verify(tx)
}

// Copy uses SQLite's consistent snapshot facility, validates the result, and
// installs a new file without ever replacing an existing database.
func Copy(ctx context.Context, src, dst string) (Report, error) {
	var r Report
	if filepath.Ext(dst) != ".sqlite" {
		return r, errors.New("use a .sqlite file")
	}
	if _, err := Verify(ctx, src); err != nil {
		return r, err
	}
	db, err := local(src, true)
	if err != nil {
		return r, err
	}
	defer db.Close()
	folder, err := os.MkdirTemp(filepath.Dir(dst), ".board-shadow-")
	if err != nil {
		return r, err
	}
	defer os.RemoveAll(folder)
	name := filepath.Join(folder, "backup.sqlite")
	if _, err = db.ExecContext(ctx, "VACUUM INTO ?", name); err != nil {
		return r, err
	}
	if err = os.Chmod(name, 0600); err != nil {
		return r, err
	}
	r, err = Verify(ctx, name)
	if err != nil {
		return r, err
	}
	return r, os.Link(name, dst)
}
