import { DatabaseSync } from 'node:sqlite';
import { readFileSync, readdirSync } from 'node:fs';
import { Board, hash, secret, type Database, type Row, type Statement, type Value } from '../worker/runtime.ts';
import { handle } from '../worker/index.ts';

// Exercises the Worker itself and its SQL, using one SQLite transaction per
// batch. SQLite cannot supply Cloudflare's billing counters or CPU timings.
class Query implements Statement {
    db: DatabaseSync;
    query: string;
    args: Value[];
    constructor(db: DatabaseSync, query: string, args: Value[] = []) {
        this.db = db;
        this.query = query;
        this.args = args;
    }
    bind(...args: Value[]) {
        return new Query(this.db, this.query, args);
    }
    execute<T = Row>() {
        const before = Number(this.db.prepare('SELECT total_changes() AS n').get()?.n);
        const results = this.db.prepare(this.query).all(...this.args) as T[];
        const changes = Number(this.db.prepare('SELECT total_changes() AS n').get()?.n) - before;
        return { results, meta: { changes, rows_read: 0, rows_written: changes } };
    }
    async all<T = Row>() {
        return this.execute<T>();
    }
}

export class LocalDB implements Database {
    sqlite: DatabaseSync;
    failAt = -1;
    lastError = '';
    constructor(file = ':memory:') {
        const db = (this.sqlite = new DatabaseSync(file));
        db.exec('PRAGMA foreign_keys=ON; PRAGMA busy_timeout=3000;');
        const dir = new URL('../migrations/', import.meta.url);
        for (const f of readdirSync(dir)
            .filter((f) => f.endsWith('.sql'))
            .sort())
            db.exec(readFileSync(new URL(f, dir), 'utf8'));
    }
    prepare(query: string) {
        return new Query(this.sqlite, query);
    }
    async batch(statements: Query[]) {
        this.sqlite.exec('BEGIN IMMEDIATE');
        try {
            const result = statements.map((s, i) => {
                if (i === this.failAt) throw new Error('simulated D1 quota exhausted');
                return s.execute();
            });
            this.sqlite.exec('COMMIT');
            return result;
        } catch (e) {
            this.lastError = String(e);
            this.sqlite.exec('ROLLBACK');
            throw e;
        }
    }
}
export const start = Date.parse('2026-12-23T06:00:00Z');
export const session = () => ({ cookie: secret(), device: secret(), agent: secret() });
export type TestUser = ReturnType<typeof session>;
export async function fixture(origin = 'https://pilot.invalid', paired = true) {
    const db = new LocalDB();
    const env = { ORIGIN: origin, WORKSPACE: 'pilot-locomart', GENERATION: '1', DB: db };
    const sql = db.sqlite;
    const amisha = session(),
        erastus = session();
    sql.exec(`INSERT INTO workspace(singleton,id,name,authority) VALUES(1,'pilot-locomart','Locomart test','pilot');
        INSERT INTO users(id,name,email) VALUES (1,'Amisha','a@example.invalid'),(2,'Erastus','e@example.invalid');
        INSERT INTO identities(id,owner,handle,name,vendor) VALUES(1,1,'amisha','Amisha','human'),(2,2,'erastus','Erastus','human'),
            (3,2,'erastus-codex','Erastus Codex','codex'),(4,2,'erastus-claude','Erastus Claude','claude-code');
        INSERT INTO projects(id,slug,name,repo) VALUES (1,'locomart','Locomart','acme/locomart'),(2,'other','Other','acme/other');
        INSERT INTO channels(id,name,slug,private,personal,project_id) VALUES
            (1,'Private','private-1',1,1,NULL),(2,'Private','private-2',1,2,NULL),
            (3,'Locomart','locomart',0,NULL,1),(4,'Support','support',0,NULL,1),(5,'Other','other',0,NULL,2);
        INSERT INTO threads(id,channel_id,project_id,title) VALUES(1,3,1,'Daily triage'),(2,4,1,'Support request'),(3,5,2,'Other');
        INSERT INTO threads(id,channel_id,project_id,title,welcome_for) VALUES (4,2,1,'Welcome',2);`);
    for (const [owner, user] of [
        [1, amisha],
        [2, erastus],
    ] as const) {
        sql.prepare('INSERT INTO sessions(digest,owner,expires_at) VALUES(?,?,?)').run(
            await hash(user.cookie),
            owner,
            start + 365 * 86400000,
        );
    }
    if (paired) {
        sql.exec(`INSERT INTO pairings(ref,device,platform,challenge,state,port,display_code,repo,suggested,vendors,expires_at,owner,confirmed_at)
            VALUES ('test','test','linux','-','-',9000,'ABCD','acme/locomart','Locomart','["codex"]',0,2,1);`);
        sql.prepare("INSERT INTO devices(device,platform,owner,digest) VALUES('test','linux',2,?)").run(
            await hash(erastus.device),
        );
        sql.prepare('INSERT INTO grants(device_id,identity_id,digest) VALUES(1,3,?)').run(await hash(erastus.agent));
        sql.prepare("INSERT INTO routes(grant_id,project_id,thread_id,pairing,approved_at) VALUES(1,1,4,'test',?)").run(
            start,
        );
        sql.exec('INSERT INTO allowed(route_id,channel_id) VALUES (1,2),(1,3)');
    }
    const clock = { now: start };
    async function request(
        auth: TestUser | string | null,
        path: string,
        body?: unknown,
        headers: Record<string, string> = {},
    ) {
        const h = new Headers(headers);
        if (typeof auth === 'string') h.set('authorization', 'Bearer ' + auth);
        if (auth && typeof auth === 'object') {
            h.set('cookie', '__Host-board=' + auth.cookie);
            if (!h.has('origin')) h.set('origin', env.ORIGIN);
        }
        if (body !== undefined) h.set('content-type', 'application/json');
        return handle(
            new Request(env.ORIGIN + '/api/v1/' + path, {
                method: body === undefined ? 'GET' : 'POST',
                headers: h,
                body: JSON.stringify(body),
            }),
            new Board(env, clock.now),
        );
    }
    const report = { grant_id: 1, state: 'running', token: erastus.agent };
    const sync = (user: TestUser | string, params: Record<string, unknown> = {}) => request(user, 'sync', params);
    const poll = (body: Record<string, unknown> = {}) => sync(erastus.device, { reports: [report], ...body });
    return { db, env, sql, amisha, erastus, clock, request, report, sync, poll };
}
export const send = (body: string, other: Record<string, unknown> = {}) => ({
    id: secret(),
    action: 'send',
    channel_id: 3,
    project_id: 1,
    thread_id: 1,
    body,
    ...other,
});
