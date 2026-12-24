import assert from 'node:assert/strict';
import { test } from 'node:test';
import { sandbox, origin } from './sandbox.mjs';
import { send, start } from './local.ts';
import { Board, hash, secret } from '../worker/runtime.ts';
import { handle } from '../worker/index.ts';
import { tick } from '../worker/cron.ts';
import { initializePilot } from '../rehearsal/pilot.ts';

// Local workerd D1 counters exercise real queries and indexes. This is a
// regression budget, not Cloudflare account usage or production CPU time.
void test('one day projection with two helpers, six workers, two browser tabs and a large inbox', async (t) => {
    const { db, seed } = await sandbox(t, async ({ sql, amisha }) => {
        sql.exec(`INSERT INTO identities(id,owner,handle,name,vendor) VALUES
          (5,2,'e-agy','Antigravity','antigravity'),(6,1,'a-codex','Codex','codex'),
          (7,1,'a-claude','Claude Code','claude-code'),(8,1,'a-agy','Antigravity','antigravity');
          INSERT INTO threads(id,channel_id,project_id,title,welcome_for) VALUES(5,1,1,'Welcome',1);`);
        sql.prepare("INSERT INTO devices(device,platform,owner,digest) VALUES('test2','linux',1,?)").run(
            await hash(amisha.device),
        );
        for (let i = 2; i <= 6; i++) {
            const owner = i < 4 ? 2 : 1;
            sql.prepare('INSERT INTO grants(device_id,identity_id,digest) VALUES(?,?,?)').run(
                3 - owner,
                i + 2,
                await hash(secret()),
            );
            sql.prepare(
                "INSERT INTO routes(grant_id,project_id,thread_id,pairing,approved_at) VALUES(?,1,?,'test',?)",
            ).run(i, 6 - owner, start - 50000);
            sql.prepare('INSERT INTO allowed(route_id,channel_id) VALUES(?,?),(?,3)').run(i, owner, i);
        }
        sql.exec(`UPDATE routes SET activated_at=1,boundary=0;`);
    });
    const reports = [];
    for (let i = 1; i <= 6; i++) {
        const token = secret();
        await db
            .prepare("UPDATE grants SET digest=?,state='running',reported_at=? WHERE id=?")
            .bind(await hash(token), start, i)
            .run();
        reports.push({ token, grant_id: i, state: 'running' });
    }
    const env = { ...seed.env, DB: db };
    let now = start;
    const sample = {};
    async function measure(name, who, path, body) {
        const b = new Board(env, now);
        if (process.env.TRACE_BUDGET && ['heartbeat', 'tab'].includes(name)) {
            const m = b.measure.bind(b);
            b.measure = (res) => {
                console.log(
                    name,
                    res.meta.rows_read,
                    res.meta.rows_written,
                    Object.keys(res.results?.[0] || {}).slice(0, 3),
                );
                m(res);
            };
        }
        if (path === 'cron') await tick(b);
        else {
            const res = await handle(
                new Request(origin + '/api/v1/' + path, {
                    method: 'POST',
                    headers: {
                        'content-type': 'application/json',
                        ...(typeof who === 'string'
                            ? { authorization: 'Bearer ' + who }
                            : { origin, cookie: '__Host-board=' + who.cookie }),
                    },
                    body: JSON.stringify(body),
                }),
                b,
            );
            assert.ok(res.ok, 'Failed ' + name + ': ' + res.status);
            const data = await res.json();
            sample[name] = [1, b.reads, b.writes];
            return data;
        }
        sample[name] = [1, b.reads, b.writes];
    }
    const poll = (name, options) =>
        measure(name, seed.erastus.device, 'sync', { reports: reports.slice(0, 3), ...options });
    const empty = await poll('empty', {});
    await db.prepare("INSERT INTO messages(thread_id,author,body,created_at) VALUES (1,1,'First',1)").run();
    await db
        .prepare("INSERT INTO deliveries(parent_id,target,created_at,state,route_id) VALUES(1,3,1,'completed',1)")
        .run();
    await poll('baseline', { compact: true, revision: empty.revision, directory: empty.directory, cursor: 1 });
    const before = await db.prepare('SELECT 1').all();
    const history = await db.batch([
        db.prepare(`WITH RECURSIVE x(n) AS (VALUES(2) UNION ALL SELECT n+1 FROM x WHERE n<5000)
        INSERT INTO messages(thread_id,author,body,created_at) SELECT 1,1,'Past request '||n,1 FROM x`),
        db.prepare(`INSERT INTO deliveries(parent_id,target,created_at,state,route_id)
        SELECT id,3,1,'completed',1 FROM messages WHERE id>1`),
    ]);
    const cursor = { compact: true, revision: empty.revision, directory: empty.directory, cursor: 5000 };
    now += 30000;
    const big = await poll('heartbeat', cursor);
    assert.equal(big.jobs.length, 0);
    assert.equal(big.changes.length, 0);
    await poll('active', cursor);
    await measure('tab', seed.amisha, 'sync', cursor);
    await measure('cron', null, 'cron');
    now += 60000;
    await measure('tick', null, 'cron');
    const op = send('Please triage', { target: 3, require_route: true });
    const post = async (name) =>
        measure(name, seed.amisha.device, 'sync', { ...cursor, operations: [op], reports: reports.slice(3) });
    await post('send');
    await post('lost');
    const job = (await poll('receive', cursor)).jobs[0];
    const attempt = { ...job, attempt: secret() };
    for (const action of ['claim', 'renew', 'dispatch', 'thread', 'reply']) {
        await measure(action, reports[0].token, `jobs/${job.job_id}/${action}`, { ...attempt, body: 'Done' });
    }
    await db.batch([
        db.prepare(`WITH RECURSIVE x(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM x WHERE n<1000)
        INSERT INTO messages(thread_id,author,body,created_at) SELECT 2,1,'Different channel '||n,1 FROM x`),
        db.prepare('INSERT INTO deliveries(parent_id,target,created_at) SELECT id,3,1 FROM messages WHERE thread_id=2'),
    ]);
    const top = await db.prepare('SELECT max(seq) AS seq FROM changes').first('seq');
    const restricted = await poll('restricted', { ...cursor, cursor: top });
    assert.equal(restricted.jobs.length, 0);
    await db.batch([
        db.prepare(`WITH RECURSIVE x(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM x WHERE n<1000)
        INSERT INTO messages(thread_id,author,body,created_at) SELECT 1,1,'Approved '||n,2 FROM x`),
        db.prepare(
            "INSERT INTO deliveries(parent_id,target,created_at) SELECT id,3,2 FROM messages WHERE body LIKE 'Approved %'",
        ),
    ]);
    const backlog = await db.prepare('SELECT max(seq) AS seq FROM changes').first('seq');
    const queued = await poll('queued', { ...cursor, cursor: backlog });
    assert.equal(queued.jobs.length, 64);
    assert.equal(queued.after_job, queued.jobs.at(-1).job_id);
    const short = await poll('available', { ...cursor, cursor: backlog, capacity: 1 });
    assert.equal(short.jobs.length, 1);
    assert.equal(short.jobs[0].job_id, queued.jobs[0].job_id);
    const occupied = await poll('occupied', {
        ...cursor,
        cursor: backlog,
        capacity: 1,
        reports: reports.slice(0, 3).map((r) => ({ ...r, busy: true })),
    });
    assert.equal(occupied.jobs.length, 0);
    await db.batch([
        db.prepare("INSERT INTO messages(thread_id,author,body,created_at) VALUES(1,1,'Second worker',2)"),
        db.prepare('INSERT INTO deliveries(parent_id,target,created_at) SELECT max(id),4,2 FROM messages'),
    ]);
    const next = await poll('independent', {
        ...cursor,
        cursor: backlog,
        capacity: 1,
        reports: [{ ...reports[0], busy: true }, reports[1], reports[2]],
    });
    assert.deepEqual(
        next.jobs.map((item) => item.identity_id),
        [4],
    );
    assert.ok(sample.queued[1] < 1800 && sample.available[1] < 180 && sample.occupied[1] < 120);
    const sum = (terms) =>
        [0, 1, 2].map((i) => Object.entries(terms).reduce((n, [name, count]) => n + sample[name][i] * count, 0));
    const idle = sum({ heartbeat: 5760, tick: 1416, cron: 24 });
    const busy = sum({
        heartbeat: 5760,
        active: 5760,
        tab: 5760,
        tick: 1416,
        cron: 24,
        send: 150,
        lost: 15,
        receive: 150,
        claim: 150,
        renew: 300,
        dispatch: 150,
        thread: 150,
        reply: 150,
    });
    console.log(
        JSON.stringify({
            counters: ['requests', 'rows_read', 'rows_written'],
            sample,
            idle,
            busy,
            base_bytes: before.meta.size_after,
            bytes_after: history[1].meta.size_after,
        }),
    );
    assert.ok(sample.restricted[1] < sample.baseline[1] + 50, 'Unapproved channel scanned on idle poll');
    assert.ok(sample.thread[1] < 300, 'A bounded thread read must not scan the full history');
    assert.ok(sample.heartbeat[1] < sample.baseline[1] + 10, 'Idle reads must be independent of completed deliveries');
    for (const [i, limit] of [100000, 5000000, 100000].entries()) {
        assert.ok(busy[i] < limit * 0.8, 'Reserve headroom for onboarding and other traffic');
    }
});
void test('new pilot D1 database, two invitations and three independent private replies', async (t) => {
    const { db, seed } = await sandbox(t, null);
    const env = { ...seed.env, DB: db };
    const members = ['a@example.invalid', 'e@example.invalid'];
    const codes = await initializePilot(db, members, start);
    await assert.rejects(initializePilot(db, members, start));
    assert.equal(await db.prepare('SELECT count(*) AS n FROM invitations').first('n'), 2);
    const cost = { requests: 0, reads: 0, writes: 0, maxCalls: 0 };
    let browser = '';
    async function step(who, path, body) {
        const b = new Board(env, start + cost.requests * 100);
        const response = await handle(
            new Request(origin + '/api/v1/' + path, {
                method: body === undefined ? 'GET' : 'POST',
                headers: {
                    origin,
                    'content-type': 'application/json',
                    ...(who === 'browser' ? { cookie: browser } : who ? { authorization: 'Bearer ' + who } : {}),
                },
                body: JSON.stringify(body),
            }),
            b,
        );
        assert.ok(response.ok, 'failed ' + path.split('/')[0] + ': ' + response.status);
        if (path === 'invitations') browser = response.headers.get('set-cookie').split(';')[0];
        cost.requests++;
        cost.reads += b.reads;
        cost.writes += b.writes;
        cost.maxCalls = Math.max(cost.maxCalls, b.calls);
        return response.json();
    }
    await step(null, 'invitations', { name: 'Amisha', handle: 'amisha', code: codes[0] });
    const first = browser;
    await step(null, 'invitations', { name: 'Erastus', handle: 'erastus', code: codes[1] });
    const signIn = { ...cost };
    const { owner } = await step('browser', 'account');
    await step(null, 'capabilities');
    const vendors = ['claude-code', 'codex', 'antigravity'];
    const proof = secret(),
        verifier = secret(),
        state = secret();
    const credentials = Object.fromEntries([...vendors, 'device'].map((key) => [key, secret()]));
    const { ref, match } = await step(null, 'setup-sessions', {
        version: 1,
        port: 3333,
        device: await hash('device/' + proof),
        platform: 'windows',
        repo: 'acme/locomart',
        project: 'Locomart',
        vendors,
        challenge: await hash(verifier),
        state,
    });
    const path = 'setup-sessions/' + ref;
    const view = await step('browser', path);
    assert.equal(view.projects.length, 0);
    const callback = await step('browser', path + '/approval', {
        consent: true,
        match,
        project_id: 0,
        include_project: true,
        name: 'Locomart',
        channels: [],
        startup: true,
        agents: vendors.map((vendor) => ({ vendor, identity_id: 0 })),
    });
    assert.equal(callback.state, state);
    await step(null, 'setup-exchanges', { ref, code: callback.code, verifier, proof, owner, credentials });
    const device = { ref, device: credentials.device };
    await step(null, 'setup-preview', device);
    const config = await step(null, 'setup-confirmations', device);
    const reports = config.routes.map((r) => ({
        grant_id: r.grant_id,
        token: credentials[r.vendor],
        state: 'running',
    }));
    const poll = () => step(device.device, 'sync', { reports, capacity: 1 });
    const initial = await poll();
    assert.equal(initial.jobs.length, 3);
    assert.equal(new Set(initial.jobs.map((j) => j.thread_id)).size, 1);
    for (const job of initial.jobs) {
        const token = credentials[config.routes.find((r) => r.id === job.route_id).vendor];
        const attempt = { ...job, attempt: secret() };
        for (const action of ['claim', 'dispatch', 'thread', 'reply']) {
            await step(token, `jobs/${job.job_id}/${action}`, { ...attempt, body: 'I am ready.' });
        }
    }
    const ready = await step('browser', path);
    assert.equal(ready.routes.filter((r) => r.phase === 'active').length, 3);
    const privateView = await poll();
    assert.equal(privateView.changes.length, 6);
    assert.equal(privateView.jobs.length, 0);
    assert.equal(await db.prepare('SELECT count(*) AS n FROM inbox').first('n'), 0);
    console.log(JSON.stringify({ twoRegistrations: signIn, includingThreeAgentVerification: cost }));
    assert.ok(cost.reads < 4500 && cost.writes < 1000 && cost.maxCalls < 50);
    browser = first;
    const shared = await step('browser', 'sync', {});
    assert.equal(shared.changes.length, 0);
    assert.equal(shared.channels.filter((c) => c.project === 'Locomart' && !c.personal).length, 1);
});
