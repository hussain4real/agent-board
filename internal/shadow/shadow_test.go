package shadow

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func execSQL(t *testing.T, db *sql.DB, q string) {
	t.Helper()
	if _, err := db.ExecContext(t.Context(), q); err != nil {
		t.Fatal(err)
	}
}
func number(t *testing.T, db *sql.DB, q string) int {
	t.Helper()
	var n int
	ok(t, db.QueryRowContext(t.Context(), q).Scan(&n))
	return n
}
func fixture(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("BOARD_SHADOW_TEST_DSN")
	if dsn == "" {
		t.Skip("requires a migrated PostgreSQL test database in BOARD_SHADOW_TEST_DSN")
	}
	db, err := sql.Open("pgx", dsn)
	ok(t, err)
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	var name string
	if db.QueryRow("SELECT current_database()").Scan(&name) != nil || name != "board_testing" {
		t.Fatal("use an isolated board_testing database only")
	}
	// Do not seed or change any persistent source table.
	for _, s := range sources {
		execSQL(t, db, "CREATE TEMP TABLE "+s.table+" (LIKE public."+s.table+" INCLUDING DEFAULTS)")
	}
	execSQL(t, db, `
        INSERT INTO pg_temp.users(id,name,email,password) VALUES(1,'Amisha','a@example.invalid','secret-sentinel'),(2,'Erastus','e@example.invalid',null);
        INSERT INTO pg_temp.identities(id,handle,display_name,kind,vendor,user_id,owner_user_id,token_hash) VALUES
        (1,'amisha','Amisha','human','human',1,NULL,NULL),(2,'erastus','Erastus','human','human',2,NULL,NULL),
        (3,'e-codex','E Codex','agent','codex',NULL,2,'secret-sentinel');
        INSERT INTO pg_temp.projects(id,slug,name,github_repo) VALUES(1,'locomart','Locomart','sample/locomart');
        INSERT INTO pg_temp.channels(id,slug,name,default_project_id,is_private,created_by_user_id) VALUES
        (1,'locomart','Locomart',1,false,2),(2,'direct','Private',1,true,1),(3,'other','Other',1,true,2);
        INSERT INTO pg_temp.channel_identities(id,channel_id,identity_id) VALUES(1,2,3);
        INSERT INTO pg_temp.channel_members(id,channel_id,user_id) VALUES(1,3,1);
        INSERT INTO pg_temp.threads(id,title,channel_id,project_id,created_by_identity_id) VALUES(2,'Private topic',2,NULL,1),(3,'Triage',1,1,2);
        INSERT INTO pg_temp.messages(id,thread_id,sender_identity_id,body,reply_to_message_id,created_at,metadata_json) VALUES
        (7,2,1,'Hello',NULL,'2026-11-01T00:00:00.012','{"note":"secret-sentinel"}'),
        (8,2,3,'Reply',7,'2026-11-01T00:00:01','{}'),(20,3,2,'New',NULL,'2026-11-01T00:00:02','{}');
        INSERT INTO pg_temp.schedules(id,name,cron_expr,timezone,channel_id,thread_id,sender_identity_id,target_identity_id,message_template,next_run_at)
          VALUES(9,'Triage','0 9 * * *','Asia/Qatar',1,3,2,3,'Triage','2026-11-02T06:00:00');
        INSERT INTO pg_temp.inbox_items(id,recipient_identity_id,message_id,thread_id,state,delivery_stage,created_at) VALUES
          (10,3,7,2,'claimed','dispatching','2026-11-01T00:00:01'),(11,3,20,3,'unread','pending','2026-11-01T00:00:03');
    `)
	return db
}

func TestShadowCheckpointPermissionsAndRestore(t *testing.T) {
	pg := fixture(t)
	ctx := t.Context()
	src, _, _, err := begin(ctx, pg)
	ok(t, err)
	var ro string
	ok(t, src.QueryRow("SHOW transaction_read_only").Scan(&ro))
	if ro != "on" {
		t.Fatal("source must be read-only")
	}
	ok(t, src.Rollback())
	dir := t.TempDir()
	path := filepath.Join(dir, "review.sqlite")
	if _, err := Reconcile(ctx, pg, path, "pilot-active"); err == nil {
		t.Fatal("accepted a live label")
	}
	r, err := Reconcile(ctx, pg, path, "shadow-test")
	ok(t, err)
	if r.Generation != 1 || r.Pending != 1 || r.Quarantined != 1 || r.Counts["messages"] != 3 || r.Counts["schedules"] != 1 ||
		len(r.Issues) != 2 || r.Issues["manual_credentials_not_imported"] != 1 || r.Issues["metadata_or_attachments"] != 1 {
		t.Fatal("incorrect shadow counts", r.Counts, r.Issues)
	}
	b, err := os.ReadFile(path)
	ok(t, err)
	if bytes.Contains(b, []byte("secret-sentinel")) {
		t.Fatal("unsafe field copied")
	}
	db, err := local(path, false)
	ok(t, err)
	if number(t, db, "SELECT count(*) FROM access WHERE channel_id=2 AND owner=2") != 0 ||
		number(t, db, "SELECT count(*) FROM identity_access WHERE channel_id=2 AND identity_id=3") != 1 ||
		number(t, db, "SELECT count(*) FROM messages WHERE id=8 AND parent_id=7") != 1 ||
		number(t, db, "SELECT created_at%1000 FROM messages WHERE id=7") != 12 ||
		number(t, db, "SELECT count(*) FROM schedules WHERE enabled=1") != 0 {
		t.Fatal("invalid target relationships or schedule")
	}
	for _, stmt := range []string{"UPDATE workspace SET authority='pilot',id='pilot-visible',generation=2", "DELETE FROM workspace", "UPDATE schedules SET enabled=1"} {
		if _, err := db.Exec(stmt); err == nil {
			t.Fatal("unsealed shadow")
		}
	}
	ok(t, db.Close())
	restore := filepath.Join(dir, "restore.sqlite")
	copied, err := Copy(ctx, path, restore)
	ok(t, err)
	if copied.Projection != r.Projection {
		t.Fatal("restore divergence")
	}
	if _, err = Copy(ctx, path, restore); err == nil {
		t.Fatal("overwrote an existing file")
	}
	if _, err = Reconcile(ctx, pg, path, "shadow-other"); err == nil {
		t.Fatal("source mismatch accepted")
	}
	execSQL(t, pg, `UPDATE pg_temp.messages SET body='Corrected' WHERE id=7;
        INSERT INTO pg_temp.messages(id,thread_id,sender_identity_id,body,created_at) VALUES(4,3,1,'Late commit','2026-10-31T00:00:00');
        DELETE FROM pg_temp.messages WHERE id=8; DELETE FROM pg_temp.channel_identities WHERE id=1;`)
	second, err := Reconcile(ctx, pg, path, "shadow-test")
	ok(t, err)
	if second.Generation != 2 || second.Tables["messages"].Changed != 2 || second.Tables["messages"].Deleted != 1 || second.Projection == r.Projection {
		t.Fatal("missed delta")
	}
	again, err := Reconcile(ctx, pg, path, "shadow-test")
	ok(t, err)
	if again.Tables["messages"].Changed != 0 || again.Tables["messages"].Deleted != 0 || again.Projection != second.Projection {
		t.Fatal("replayed delta")
	}
	if os.Getenv("BOARD_TEST_WORKERD") == "1" {
		cmd := exec.CommandContext(ctx, "node", "--test", "relay/test/shadow.mjs")
		cmd.Dir = "../.."
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "SYSTEMROOT=" + os.Getenv("SYSTEMROOT"), "NODE_PATH=" + os.Getenv("NODE_PATH"), "BOARD_FIXTURE_ORIGINAL=" + restore, "BOARD_FIXTURE_UPDATED=" + path}
		if result, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("local D1 parity: %v\n%s", err, result)
		}
	}
	execSQL(t, pg, "UPDATE pg_temp.users SET email='A@EXAMPLE.INVALID' WHERE id=2")
	if _, err = Reconcile(ctx, pg, path, "shadow-test"); err == nil {
		t.Fatal("case collision not detected")
	}
	after, err := Verify(ctx, path)
	ok(t, err)
	if after.Generation != 3 || after.Projection != again.Projection {
		t.Fatal("failed import changed checkpoint")
	}
	if number(t, pg, "SELECT count(*) FROM pg_temp.schedules WHERE is_enabled") != 1 ||
		number(t, pg, "SELECT count(*) FROM pg_temp.inbox_items WHERE delivery_stage='dispatching'") != 1 {
		t.Fatal("source changed")
	}
	db, err = local(restore, false)
	ok(t, err)
	execSQL(t, db, "UPDATE messages SET body='target-only write' WHERE id=7")
	ok(t, db.Close())
	if _, err = Verify(ctx, restore); err == nil {
		t.Fatal("target-only divergence missed")
	}
}

func TestRefusesNonShadowDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "live.sqlite")
	ok(t, os.WriteFile(path, nil, 0600))
	db, err := local(path, false)
	ok(t, err)
	execSQL(t, db, `CREATE TABLE workspace(id TEXT); INSERT INTO workspace VALUES('pilot-current')`)
	ok(t, db.Close())
	if _, err := Verify(context.Background(), path); err == nil {
		t.Fatal("unrelated database accepted")
	}
}
func TestShadowBindsResolvedSourceBeyondDatabaseAndSchemaNames(t *testing.T) {
	first, second := fixture(t), fixture(t)
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "source.sqlite")
	original, err := Reconcile(ctx, first, path, "shadow-test")
	ok(t, err)

	// Independent sessions have the same database and current schema name
	// but different source tables, just as when a snapshot is replaced.
	execSQL(t, second, "UPDATE pg_temp.messages SET body='Other snapshot' WHERE id=7")
	if _, err = Reconcile(ctx, second, path, "shadow-test"); err == nil {
		t.Fatal("accepted an unrelated source with the same database and schema names")
	}
	unchanged, err := Verify(ctx, path)
	ok(t, err)
	if unchanged.Generation != original.Generation || unchanged.Projection != original.Projection {
		t.Fatal("changed a verified checkpoint after a source mismatch")
	}
}
