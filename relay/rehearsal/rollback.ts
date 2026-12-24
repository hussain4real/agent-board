// Read an isolated D1 pilot and rehearse a reverse delta in a fresh, private
// in-memory database. This module is never bundled in the Worker. It has no
// authority-changing, PostgreSQL, dispatch, credential or publishing interface.
import { createHash } from 'node:crypto';
import { DatabaseSync } from 'node:sqlite';
import type { Database, Row } from '../worker/runtime.ts';

const tables = {
    users: 'id,name,email,active',
    identities: 'id,owner,handle,name,vendor,archived',
    projects: 'id,slug,name,repo,archived',
    channels: 'id,slug,name,project_id,private,personal,archived',
    members: 'owner,channel_id,role',
    channel_identities: 'identity_id,channel_id',
    threads: 'id,channel_id,project_id,title,welcome_for,source,closed',
    messages: 'id,thread_id,author,parent_id,body,kind,source,created_at,version,deleted',
    operations: 'actor,op_id,digest,result',
    schedules: 'id,owner,op_id,target,thread_id,body,timezone,name,cron_expr,next_at,enabled,version',
    occurrences: 'schedule_id,instant,message_id',
    deliveries: `id,parent_id,source_project,source_channel,target,verification,created_at,state,route_id,revision,lease_until,dispatched_at,
        claimed_at,reply_id,completed_at,retry_count,manual_stage,attempt IS NOT NULL AS attempted,manual_worker IS NOT NULL AS manual`,
    devices: 'id,owner,platform,revoked_at',
    grants: 'id,device_id,identity_id,revision,paused,revoked_at',
    routes: 'id,grant_id,project_id,thread_id,approved_at,activated_at,boundary,revoked_at',
    allowed: 'route_id,channel_id,boundary,approved_at',
} as const;
type Table = keyof typeof tables;
const names = Object.keys(tables) as Table[];
const pairs = new Set<Table>(['members', 'channel_identities', 'operations', 'occurrences', 'allowed']);
type Entry = { table: Table; key: string; value: string };
type Snapshot = {
    workspace: string;
    generation: number;
    authority: 'pilot' | 'fenced';
    rows: Entry[];
    checksum: string;
};
const digest = (value: unknown) => createHash('sha256').update(JSON.stringify(value)).digest('hex');
const order = (a: Entry, b: Entry) =>
    a.table === b.table ? (a.key === b.key ? 0 : a.key < b.key ? -1 : 1) : a.table < b.table ? -1 : 1;
function seal(input: Omit<Snapshot, 'checksum'>) {
    return { ...input, checksum: digest([input.workspace, input.generation, input.authority, input.rows]) };
}

export async function checkpoint(db: Database, workspace: string): Promise<Snapshot> {
    if (!/^pilot-[a-z0-9_-]+$/.test(workspace)) throw new Error('An isolated pilot is required.');
    const match = `id=? AND authority IN ('pilot','fenced')`;
    const [head, ...results] = await db.batch([
        db.prepare('SELECT id,generation,authority FROM workspace WHERE ' + match).bind(workspace),
        ...names.map((name) =>
            db
                .prepare(
                    `SELECT ${tables[name]} FROM ${name} WHERE EXISTS(SELECT 1 FROM workspace WHERE ${match}) LIMIT 5001`,
                )
                .bind(workspace),
        ),
    ]);
    const info = head.results[0];
    if (!info || info.id !== workspace || (info.authority !== 'pilot' && info.authority !== 'fenced'))
        throw new Error('Wrong pilot.');
    const rows: Entry[] = [];
    for (const [i, table] of names.entries()) {
        if (results[i].results.length > 5000) throw new Error('Use a reviewed export for a larger pilot.');
        const keys = tables[table].split(',').slice(0, pairs.has(table) ? 2 : 1);
        for (const row of results[i].results) {
            const value = JSON.stringify(row, Object.keys(row).sort());
            rows.push({ table, key: JSON.stringify(keys.map((k) => row[k])), value });
        }
    }
    return seal({ workspace, generation: Number(info.generation), authority: info.authority, rows: rows.sort(order) });
}

function verify(snapshot: Snapshot) {
    if (seal(snapshot).checksum !== snapshot.checksum) throw new Error('Snapshot checksum changed.');
}
function equalContent(a: Snapshot, b: Snapshot) {
    return digest(a.rows) === digest(b.rows);
}
export function rehearseRollback(base: Snapshot, restored: Snapshot, target: Snapshot) {
    [base, restored, target].forEach(verify);
    if (
        base.workspace !== target.workspace ||
        base.workspace !== restored.workspace ||
        base.authority !== 'pilot' ||
        target.authority !== 'fenced' ||
        target.generation <= base.generation
    )
        throw new Error('Fence the target before review.');
    if (!equalContent(restored, base) && !equalContent(restored, target))
        throw new Error('Restored source diverged. Resolve conflicts before rollback.');
    const review = new DatabaseSync(':memory:');
    try {
        review.exec(`CREATE TABLE review(kind TEXT,k TEXT,data TEXT NOT NULL,PRIMARY KEY(kind,k));
            CREATE TABLE delta(kind TEXT,k TEXT,operation TEXT,PRIMARY KEY(kind,k))`);
        const upsert = review.prepare(`INSERT OR REPLACE INTO review VALUES(?,?,?)`);
        const change = review.prepare(`INSERT INTO delta VALUES(?,?,?)`);
        const remove = review.prepare(`DELETE FROM review WHERE kind=? AND k=?`);
        const key = (r: Entry) => r.table + '/' + r.key;
        const source = new Map(restored.rows.map((row) => [key(row), row]));
        const wanted = new Set(target.rows.map(key));
        if (source.size !== restored.rows.length || wanted.size !== target.rows.length)
            throw new Error('Duplicate record.');
        for (const r of restored.rows) upsert.run(r.table, r.key, r.value);
        review.exec('BEGIN');
        for (const r of restored.rows) {
            if (!wanted.has(key(r))) {
                remove.run(r.table, r.key);
                change.run(r.table, r.key, 'removed');
            }
        }
        for (const r of target.rows) {
            const old = source.get(key(r));
            if (old?.value === r.value) continue;
            upsert.run(r.table, r.key, r.value);
            change.run(r.table, r.key, old ? 'updated' : 'added');
        }
        const rows = review
            .prepare('SELECT kind AS "table",k AS key,data AS value FROM review ORDER BY kind,k')
            .all()
            .map((row) => ({ ...row })) as Entry[];
        const candidate = seal({ ...target, rows: rows.sort(order) });
        if (!equalContent(target, candidate)) throw new Error('Reverse delta incomplete.');
        review.exec('COMMIT');
        const summary = review
            .prepare('SELECT kind,operation,count(*) AS n FROM delta GROUP BY kind,operation ORDER BY kind,operation')
            .all();
        const jobs = rows.filter((r) => r.table === 'deliveries').map((r) => JSON.parse(r.value) as Row);
        const quarantined: Row['id'][] = [];
        const pending: Row['id'][] = [];
        for (const j of jobs) {
            if (j.state === 'completed') continue;
            // Only the manual delivery protocol can confirm failure before handoff.
            if (j.state === 'failed' && j.manual_stage === 'failed' && j.dispatched_at == null) continue;
            if (j.state === 'pending' && !j.attempted && !j.manual && j.dispatched_at == null) pending.push(j.id);
            else quarantined.push(j.id);
        }
        return { candidate, summary, pending, quarantined };
    } finally {
        review.close();
    }
}
