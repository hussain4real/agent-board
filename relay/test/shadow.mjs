import { test } from 'node:test';
import { strict as assert } from 'node:assert';
import { DatabaseSync } from 'node:sqlite';
import { createHash } from 'node:crypto';
import { readFileSync } from 'node:fs';
import { sandbox, statements, origin } from './sandbox.mjs';

const hash = (rows) => createHash('sha256').update(JSON.stringify(rows)).digest('hex');

// The Go fixture supplies two verified versions of the same sealed test
// workspace. Reconstruct each independently of its local typed projection.
void test('PostgreSQL shadow and restored checkpoint agree with a fenced local D1 after a delta', async (t) => {
    const { db, mf } = await sandbox(t, null);
    const load = (file) =>
        statements(readFileSync('internal/shadow/' + file + '.sql', 'utf8')).map((s) => db.prepare(s));
    await db.batch([
        ...load('schema'),
        db.prepare("INSERT INTO workspace(singleton,id,name) VALUES(1,'shadow-test','Read-only rehearsal')"),
    ]);
    let previous = 0;
    for (const file of [process.env.BOARD_FIXTURE_ORIGINAL, process.env.BOARD_FIXTURE_UPDATED]) {
        const source = new DatabaseSync(file, { readOnly: true });
        try {
            assert.equal(
                source
                    .prepare("SELECT count(*) AS n FROM workspace WHERE id='shadow-test' AND authority='shadow'")
                    .get().n,
                1,
            );
            const { checkpoint } = source.prepare('SELECT max(checkpoint) AS checkpoint FROM shadow_history').get();
            assert.ok(checkpoint > previous);
            const delta = source
                .prepare('SELECT kind,id,data,changed FROM shadow_rows WHERE changed>? ORDER BY kind,id')
                .all(previous);
            if (previous) assert.ok(delta.some((x) => x.data === null));
            const fenced = db.prepare(
                "INSERT INTO assertion(valid) SELECT EXISTS(SELECT 1 FROM workspace WHERE id='shadow-test' AND authority='shadow')",
            );
            await db.batch([
                fenced,
                ...delta.map((r) =>
                    db
                        .prepare(`INSERT INTO shadow_rows(kind,id,data,changed) VALUES(?,?,?,?)
                    ON CONFLICT(kind,id) DO UPDATE SET data=excluded.data,changed=excluded.changed
                    WHERE excluded.changed>shadow_rows.changed`)
                        .bind(r.kind, r.id, r.data, r.changed),
                ),
                ...load('project'),
            ]);
            previous = checkpoint;
            for (const table of [
                'shadow_rows',
                'users',
                'identities',
                'projects',
                'channels',
                'channel_identities',
                'members',
                'threads',
                'messages',
                'deliveries',
                'schedules',
                'access',
                'identity_access',
            ]) {
                const q = `SELECT * FROM ${table} ORDER BY 1,2`;
                const rows = source.prepare(q).all();
                const actual = await db.prepare(q).all();
                assert.equal(hash(actual.results), hash(rows), table);
            }
            assert.equal(await db.prepare('SELECT count(*) FROM schedules WHERE enabled=1').first('count(*)'), 0);
            assert.equal(await db.prepare('SELECT count(*) FROM eligible').first('count(*)'), 0);
            assert.equal(
                await db.prepare('SELECT count(*) FROM identities WHERE token_hash IS NOT NULL').first('count(*)'),
                0,
            );
            assert.equal((await mf.dispatchFetch(origin + '/api/v1/capabilities')).status, 503);
            await assert.rejects(
                db.prepare("UPDATE workspace SET authority='pilot',id='pilot-locomart',generation=generation+1").run(),
            );
        } finally {
            source.close();
        }
    }
});
