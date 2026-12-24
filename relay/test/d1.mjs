import assert from 'node:assert/strict';
import { createHash, randomBytes } from 'node:crypto';
import { test } from 'node:test';
import { checkpoint, rehearseRollback } from '../rehearsal/rollback.ts';
import { secret } from '../worker/runtime.ts';
import { send } from './local.ts';
import { sandbox, origin } from './sandbox.mjs';

void test('workerd and D1 binding use one winner across parallel requests and one occurrence across duplicate ticks', async (t) => {
    const { db, mf, seed } = await sandbox(t);
    const post = (path, who, body) =>
        mf.dispatchFetch(origin + '/api/v1/' + path, {
            method: 'POST',
            headers: {
                'content-type': 'application/json',
                ...(typeof who === 'string'
                    ? { authorization: 'Bearer ' + who }
                    : { cookie: '__Host-board=' + who.cookie, origin }),
            },
            body: JSON.stringify(body),
        });
    const poll = () => post('sync', seed.erastus.device, { reports: [seed.report] });
    const base = await checkpoint(db, seed.env.WORKSPACE);
    const check = await poll();
    assert.equal(check.status, 200, await check.clone().text());
    const { jobs } = await check.json();
    assert.equal(jobs.length, 1);
    const act = (name, payload) => post(`jobs/${jobs[0].job_id}/${name}`, seed.erastus.agent, payload);
    const attempts = Array.from({ length: 8 }, () => ({ ...jobs[0], attempt: secret() }));
    const claims = await Promise.all(attempts.map((attempt) => act('claim', attempt)));
    assert.equal(claims.filter((c) => c.status === 200).length, 1);
    const winner = attempts[claims.findIndex((c) => c.ok)];
    assert.equal((await act('dispatch', winner)).status, 200);
    assert.equal((await act('dispatch', winner)).status, 409);
    assert.equal((await act('reply', { ...winner, body: 'Ready' })).status, 200);
    const op = send('Hello', { target: 3 });
    const answers = await Promise.all([1, 2].map(() => post('sync', seed.amisha, { operations: [op] })));
    for (const response of answers) {
        assert.equal(response.status, 200);
        assert.equal((await response.json()).accepted[0].status, 'accepted');
    }
    const schedule = {
        op_id: secret(),
        name: 'Qatar triage',
        target: 3,
        thread_id: 1,
        body: 'Triage',
        timezone: 'Asia/Qatar',
        cron_expr: '0 9 * * *',
    };
    const [scheduled, duplicate] = await Promise.all([1, 2].map(() => post('schedules', seed.amisha, schedule)));
    assert.equal(scheduled.status, 201, await scheduled.clone().text());
    const created = await scheduled.json();
    assert.deepEqual(await duplicate.json(), created);
    const { next_at } = created;
    const worker = await mf.getWorker();
    await Promise.all([1, 2].map(() => worker.scheduled({ scheduledTime: next_at, cron: '* * * * *' })));
    assert.equal(await db.prepare('SELECT count(*) AS n FROM occurrences').first('n'), 1);
    assert.equal(await db.prepare('SELECT count(*) AS n FROM inbox').first('n'), 2);
    assert.equal((await (await poll()).json()).jobs.length, 2);
    await db.prepare("UPDATE workspace SET authority='fenced',generation=2").run();
    assert.equal((await poll()).status, 503);
    const target = await checkpoint(db, seed.env.WORKSPACE);
    const rehearsed = rehearseRollback(base, structuredClone(base), target);
    assert.equal(rehearsed.pending.length, 2);
    assert.equal(rehearsed.quarantined.length, 0);
    assert.deepEqual(rehearsed.candidate, target);
});
void test('static navigation serves only the compiled client, while API and MCP retain the Worker boundary', async (t) => {
    const { mf } = await sandbox(t, undefined, 'bin/relay');
    const navigate = (path) =>
        mf.dispatchFetch(origin + path, { headers: { 'sec-fetch-mode': 'navigate', accept: 'text/html' } });
    const main = await navigate('/connect');
    assert.equal(main.status, 200);
    assert.match(main.headers.get('content-security-policy') ?? '', /frame-ancestors 'none'/);
    const index = await main.text();
    const js = index.match(/src="(\/assets\/[^"]+\.js)"/)?.[1];
    assert.ok(js);
    assert.equal(await (await navigate('/setup/' + 'x'.repeat(43))).text(), index);
    const app = await mf.dispatchFetch(origin + js);
    assert.equal(app.status, 200);
    assert.match(app.headers.get('cache-control') ?? '', /immutable/);
    assert.ok(!(await app.text()).includes('GITHUB_CLIENT_SECRET'));
    const capabilities = await navigate('/api/v1/capabilities');
    assert.equal(capabilities.status, 200);
    assert.equal((await capabilities.json()).version, 1);
    for (const path of ['/api/v1/account', '/mcp']) {
        const denied = await navigate(path);
        assert.ok([401, 403, 405].includes(denied.status), path + ' ' + denied.status);
        assert.equal(denied.headers.get('cache-control'), 'no-store');
    }
    for (const path of ['/worker/index.ts', '/.env', '/web/main.tsx', '/downloads/manifest.json']) {
        const response = await mf.dispatchFetch(origin + path);
        // A miss can fall through to the SPA shell, but no sources or configuration may be served.
        if (response.status !== 404) {
            assert.equal(response.status, 200, path);
            assert.equal(await response.text(), index, path);
        }
    }
});
void test('D1 advances a manual scan without giving it a claim and rechecks access on the next page', async (t) => {
    const { db, mf } = await sandbox(t);
    const token = 'ab_' + randomBytes(24).toString('hex');
    await db.batch([
        db
            .prepare('UPDATE identities SET token_hash=? WHERE id=3')
            .bind(createHash('sha256').update(token).digest('hex')),
        db.prepare(`WITH RECURSIVE ids(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM ids WHERE n<101)
            INSERT INTO messages(id,thread_id,author,body,created_at) SELECT n,1,1,'Request '||n,1 FROM ids`),
        db.prepare('INSERT INTO deliveries(parent_id,target,created_at) SELECT id,3,1 FROM messages ORDER BY id'),
    ]);
    const page = async () => {
        const response = await mf.dispatchFetch(origin + '/api/v1/inbox/stream?mode=spawner&project=acme/locomart', {
            headers: { authorization: 'Bearer ' + token },
        });
        assert.equal(response.status, 200, await response.clone().text());
        return Array.from((await response.text()).matchAll(/^id: (\d+)/gm), (m) => Number(m[1]));
    };
    assert.equal((await page()).at(-1), 50);
    assert.equal((await page()).at(-1), 100);
    await db.prepare('UPDATE channels SET private=1 WHERE id=3').run();
    assert.deepEqual(await page(), []);
    assert.equal(await db.prepare('SELECT count(*) AS n FROM manual_scans').first('n'), 0);
    assert.equal(await db.prepare("SELECT count(*) AS n FROM deliveries WHERE state='pending'").first('n'), 101);
});
