import { test } from 'node:test';
import assert from 'node:assert/strict';
import { Board, secret } from '../worker/runtime.ts';
import { nextRun, tick } from '../worker/cron.ts';
import { fixture, send, start } from './local.ts';

void test('two users converge after a lost response, stale edits require review, deletions and permissions propagate', async () => {
    const { db, sql, amisha, erastus, sync } = await fixture();
    const op = send('Can you check Locomart?');
    const a = await sync(amisha, { operations: [op] });
    assert.equal(a.status, 200, db.lastError);
    const b = await (await sync(amisha, { operations: [op] })).json();
    assert.equal(b.accepted[0].status, 'accepted');
    assert.equal(b.changes.length, 1);
    assert.equal((await (await sync(erastus)).json()).changes[0].body, op.body);
    const cursor = { cursor: b.cursor, revision: b.revision };
    const edit = send('Please check Locomart tomorrow.', { action: 'edit', message_id: b.changes[0].id, version: 1 });
    const stale = await (
        await sync(amisha, { ...cursor, operations: [edit, { ...edit, id: secret(), body: 'stale' }] })
    ).json();
    assert.deepEqual(
        stale.accepted.map((v: { status: string }) => v.status),
        ['accepted', 'conflict'],
    );
    assert.equal(stale.changes[0].version, 2);
    const deleted = await (
        await sync(amisha, { ...cursor, operations: [{ ...edit, id: secret(), action: 'delete', version: 2 }] })
    ).json();
    assert.equal(deleted.changes.length, 1);
    assert.equal(deleted.changes[0].deleted, 1);
    sql.exec('UPDATE channels SET private=1 WHERE id=3; INSERT INTO members(channel_id,owner) VALUES(3,2)');
    const lost = await (await sync(amisha, { ...cursor, operations: [send('offline send')] })).json();
    assert.equal(lost.accepted[0].status, 'conflict');
    assert.ok(lost.reset);
    assert.equal(lost.changes.length, 0);
    assert.equal(sql.prepare('SELECT count(*) AS n FROM messages').get()?.n, 1);
});

void test('private checks bypass inbox, origin and bearer separation, one handoff and exactly one late reply', async () => {
    const { db, amisha, erastus, sync, request, poll, sql, clock } = await fixture();
    const first = await poll();
    assert.equal(first.status, 200, db.lastError);
    const data = await first.json();
    const item = data.jobs[0];
    assert.equal(item.verification, 1);
    assert.equal((await (await poll()).json()).jobs.length, 1);
    assert.equal(sql.prepare('SELECT count(*) AS n FROM inbox').get()?.n, 0);
    assert.equal((await (await sync(amisha)).json()).changes.length, 0);
    for (const token of [erastus.agent, secret(), 'invalid']) {
        const unknown = await sync(token);
        assert.equal(unknown.status, 401);
        assert.equal((await unknown.json()).code, undefined);
    }
    assert.equal((await request(erastus, 'sync', {}, { origin: 'https://unrelated.invalid' })).status, 403);
    const job = (action: string, params: object, token = erastus.agent) =>
        request(token, `jobs/${item.job_id}/${action}`, params);
    const x = { ...item, attempt: secret() },
        y = { ...item, attempt: secret() };
    assert.equal((await job('claim', x, erastus.device)).status, 409);
    const race = await Promise.all([job('claim', x), job('claim', y)]);
    assert.deepEqual(
        race.map((r) => r.status).sort((a, b) => a - b),
        [200, 409],
        db.lastError,
    );
    const winner = race[0].ok ? x : y,
        loser = winner === x ? y : x;
    assert.equal((await job('dispatch', loser)).status, 409);
    assert.equal((await job('reply', { ...winner, body: 'early' })).status, 409);
    assert.equal((await job('renew', winner)).status, 200);
    assert.equal((await job('dispatch', winner)).status, 200);
    assert.equal((await job('dispatch', winner)).status, 409);
    assert.equal((await job('uncertain', winner)).status, 200);
    clock.now += 120_000;
    assert.equal((await (await poll()).json()).jobs.length, 0);
    assert.equal((await job('claim', loser)).status, 409);
    const reply = { ...winner, body: 'Ready. @another /handoff' };
    assert.equal((await job('reply', { ...reply, parent_id: item.parent_id + 1 })).status, 409);
    const done = await job('reply', reply);
    assert.equal(done.status, 200, db.lastError);
    assert.deepEqual(await (await job('reply', reply)).json(), await done.json());
    assert.equal((await job('reply', { ...reply, body: 'edited' })).status, 409);
    assert.equal((await (await poll()).json()).routes[0].phase, 'active');
    assert.equal(sql.prepare('SELECT count(*) AS n FROM messages').get()?.n, 2);
    assert.equal((await (await sync(amisha)).json()).changes.length, 0);
});
void test('scheduled request appears without reconnect, expired preparation can be reclaimed, revoked grant fails closed', async () => {
    const { db, sql, amisha, erastus, env, request, poll, clock, sync } = await fixture();
    await sync(amisha, { operations: [send('old', { target: 3 })] });
    sql.exec('UPDATE routes SET activated_at=1,boundary=1');
    const early = await (await poll()).json();
    assert.equal(early.jobs.length, 0);
    const scheduled = await request(amisha, 'schedules', {
        op_id: secret(),
        target: 3,
        thread_id: 1,
        name: 'Triage',
        body: 'Daily triage',
        timezone: 'Asia/Qatar',
        cron_expr: '0 9 * * *',
    });
    assert.equal(scheduled.status, 201, db.lastError);
    assert.equal((await scheduled.json()).next_at, start + 86400000);
    clock.now += 86400000 + 3 * 60000;
    const result = await Promise.all([tick(new Board(env, clock.now)), tick(new Board(env, clock.now))]);
    assert.equal(
        result.reduce((x, y) => x + y),
        1,
    );
    assert.equal(await tick(new Board(env, clock.now)), 0);
    await sync(amisha, { operations: [send('wrong channel', { target: 3, channel_id: 4, thread_id: 2 })] });
    const next = await (await poll({ cursor: early.cursor, revision: early.revision })).json();
    assert.equal(next.jobs.length, 1);
    assert.equal(next.changes[0].kind, 'schedule');
    const item = next.jobs[0],
        attempt = { ...item, attempt: secret() };
    const work = (action: string, data: object) => request(erastus.agent, `jobs/${item.job_id}/${action}`, data);
    assert.equal((await work('claim', attempt)).status, 200);
    clock.now += 50_000;
    assert.equal((await work('dispatch', attempt)).status, 409);
    const second = { ...attempt, attempt: secret() };
    assert.equal((await work('claim', second)).status, 200);
    assert.equal((await request(erastus, 'grants/1/revoke', {})).status, 200);
    assert.equal((await work('dispatch', second)).status, 409);
    const denied = await poll();
    assert.equal(denied.status, 401);
    const reason = await denied.json();
    assert.equal(reason.code, 'device_revoked');
    assert.equal(reason.device_id, 1);
});
void test('transaction rollback, quota degradation and a fenced generation prevent side effects', async () => {
    const { sql, amisha, db, sync, env } = await fixture();
    db.failAt = 5;
    assert.equal((await sync(amisha, { operations: [send('draft', { target: 3 })] })).status, 503);
    assert.equal(sql.prepare('SELECT count(*) AS n FROM messages').get()?.n, 0);
    db.failAt = -1;
    sql.exec("UPDATE workspace SET authority='fenced',generation=2");
    assert.equal((await sync(amisha)).status, 503);
    await assert.rejects(tick(new Board(env, start)), /fenced/);
    sql.exec("UPDATE workspace SET authority='pilot',generation=3");
    assert.equal((await sync(amisha)).status, 503);
    assert.throws(() => sql.exec('UPDATE workspace SET generation=1'));
    assert.throws(() => sql.exec('DELETE FROM workspace'));
    assert.throws(() =>
        sql.exec(
            "INSERT OR REPLACE INTO workspace(singleton,id,name,authority) VALUES(1,'pilot-locomart','Other','pilot')",
        ),
    );
    assert.equal((await sync(amisha)).status, 503);
});
void test('cron matches time zone, missed hour, repeated hour and weekday', () => {
    const next = (expr: string, date: string) =>
        new Date(nextRun(expr, 'America/New_York', Date.parse(date))).toISOString();
    assert.equal(next('30 2 * * *', '2026-03-08T06:00:00Z'), '2026-03-09T06:30:00.000Z');
    assert.equal(next('30 1 * * *', '2026-11-01T05:30:00Z'), '2026-11-01T06:30:00.000Z');
    assert.equal(next('*/15 10 * * 1-5', '2026-11-01T05:30:00Z'), '2026-11-02T15:00:00.000Z');
});
void test('a newly permitted channel and late cron tick cannot revive previous work', async () => {
    const { sql, poll, sync, amisha, clock, request, env, erastus } = await fixture();
    sql.exec('UPDATE routes SET activated_at=1,boundary=0');
    const fromSupport = (text: string) => send(text, { thread_id: 2, channel_id: 4, target: 3 });
    await sync(amisha, { operations: [fromSupport('already assigned')] });
    const schedule = await request(amisha, 'schedules', {
        op_id: secret(),
        target: 3,
        thread_id: 2,
        name: 'Daily',
        body: 'Due before consent',
        timezone: 'Asia/Qatar',
        cron_expr: '0 9 * * *',
    });
    clock.now = (await schedule.json()).next_at + 60_000;
    sql.prepare('INSERT INTO allowed SELECT 1,4,max(id),? FROM deliveries').run(clock.now);
    assert.equal(await tick(new Board(env, clock.now)), 1);
    assert.equal((await (await poll()).json()).jobs.length, 0);
    await sync(amisha, { operations: [fromSupport('current')] });
    const current = await (await poll()).json();
    assert.equal(current.jobs.length, 1);
    const job = current.jobs[0];
    const args = { ...job, attempt: secret() };
    const action = (name: string) => request(erastus.agent, 'jobs/' + job.job_id + '/' + name, args);
    assert.equal((await action('claim')).status, 200);
    const latest = await (await poll()).json();
    clock.now += 46000;
    const same = { compact: true, cursor: latest.cursor, revision: latest.revision, directory: latest.directory };
    const recovered = await (await poll(same)).json();
    assert.equal(recovered.compact, true);
    assert.equal(recovered.channels, undefined);
    assert.equal(recovered.changes.length, 0);
    assert.equal(recovered.jobs.length, 1);
    sql.exec('UPDATE channels SET private=1 WHERE id=4');
    const blocked = await (await poll(same)).json();
    assert.equal(blocked.reset, true);
    assert.equal(blocked.jobs.length, 0);
    assert.equal(
        blocked.channels.some((c: { channel_id: number }) => c.channel_id === 4),
        false,
    );
    assert.equal((await action('claim')).status, 409);
    assert.equal(sql.prepare("SELECT count(*) AS n FROM deliveries WHERE state='completed'").get()?.n, 0);
});
void test('pagination, cursor expiry and role changes rebuild a safe, complete cache', async () => {
    const { sql, sync, amisha, erastus } = await fixture();
    sql.exec(`WITH RECURSIVE x(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM x WHERE n<141)
      INSERT INTO messages(thread_id,author,body,created_at) SELECT CASE WHEN n%5=0 THEN 4 ELSE 1 END,2,'Message '||n,n FROM x`);
    const first = await (await sync(amisha, { compact: true })).json();
    assert.equal(first.more, true);
    assert.equal(first.compact, false);
    const second = await (await sync(amisha, { compact: true, cursor: first.cursor, revision: first.revision })).json();
    assert.equal(second.more, false);
    const all = [...first.changes, ...second.changes];
    assert.equal(new Set(all.map((m) => m.id)).size, 113);
    assert.ok(all.every((m) => m.channel_id === 3));
    sql.exec('UPDATE workspace SET floor=110');
    const reset = await (await sync(amisha, { compact: true, cursor: first.cursor, revision: first.revision })).json();
    assert.equal(reset.reset, true);
    assert.equal(reset.changes.length, 64);
    const remaining = await (
        await sync(amisha, {
            compact: true,
            cursor: reset.cursor,
            revision: reset.revision,
            snapshot_floor: reset.snapshot_floor,
        })
    ).json();
    assert.equal(remaining.reset, false);
    assert.equal(remaining.more, false);
    assert.equal(remaining.changes.length, 49);
    assert.equal(remaining.snapshot_floor, 0);
    const latest = await (
        await sync(erastus, { compact: true, cursor: second.cursor, revision: second.revision })
    ).json();
    assert.equal(latest.changes.length, 0);
    sql.exec('UPDATE users SET active=0 WHERE id=2');
    assert.equal((await sync(erastus)).status, 401);
    const fresh = await (
        await sync(amisha, { compact: true, cursor: second.cursor, revision: second.revision })
    ).json();
    assert.equal(fresh.compact, false);
    assert.equal(fresh.identities.length, 1);
});
void test('missing, stale and waiting reports never imply readiness or an exited process', async () => {
    const { poll, sql, request, erastus, report, sync, clock } = await fixture();
    const view = async () => (await (await sync(erastus)).json()).routes[0];
    assert.equal((await view()).reported_at, null);
    const item = (await (await poll()).json()).jobs[0];
    const attempt = { ...item, attempt: secret() };
    const call = (stage: string, data: object = attempt) =>
        request(erastus.agent, `jobs/${item.job_id}/${stage}`, data);
    for (const key of ['project_id', 'identity_id', 'channel_id', 'route_id', 'parent_id', 'thread_id']) {
        assert.equal((await call('claim', { ...attempt, [key]: item[key] + 1 })).status, 409);
    }
    assert.equal((await call('claim')).status, 200);
    assert.equal((await call('dispatch')).status, 200);
    clock.now += 91_000;
    assert.equal((await call('reply', { ...attempt, body: 'Late, but direct.' })).status, 200);
    assert.equal((await view()).activated_at, null);
    assert.equal((await view()).phase, 'waiting');
    const verified = (await (await poll()).json()).routes[0];
    assert.equal(verified.phase, 'active');
    await sync(erastus.device, { reports: [{ ...report, state: 'waiting' }] });
    assert.equal((await view()).phase, 'waiting');
    clock.now += 91_000;
    assert.equal((await view()).worker, 'waiting');
    assert.equal((await (await poll()).json()).routes[0].activated_at, verified.activated_at);
    assert.equal(sql.prepare('SELECT count(*) AS n FROM deliveries').get()?.n, 1);
});
void test('the sync limit counts Unicode characters in the same way as the helper', async () => {
    const { sync, amisha } = await fixture();
    const body = '🌿'.repeat(8192);
    const response = await sync(amisha, { operations: [send(body)] });
    assert.equal(response.status, 200);
    assert.equal((await response.json()).changes[0].body, body);
    for (const invalid of [body + '🌿', '\uFEFF', '\uD800', '\x00']) {
        assert.equal((await sync(amisha, { operations: [send(invalid)] })).status, 400);
    }
});
void test('a long scheduler outage follows existing coalescing behavior without a replay storm', async () => {
    const { env, sql, amisha, request } = await fixture();
    const created = await request(amisha, 'schedules', {
        op_id: secret(),
        target: 3,
        thread_id: 1,
        name: 'Check',
        body: 'Update',
        cron_expr: '* * * * *',
        timezone: 'Asia/Qatar',
    });
    assert.equal(created.status, 201);
    const first = (await created.json()).next_at;
    const wake = first + 120 * 60000;
    const due = await Promise.all([tick(new Board(env, wake)), tick(new Board(env, wake))]);
    assert.equal(due[0] + due[1], 1);
    assert.equal(sql.prepare('SELECT instant FROM occurrences').get()?.instant, first);
    assert.equal(sql.prepare('SELECT created_at FROM inbox').get()?.created_at, first);
    assert.equal(sql.prepare('SELECT next_at FROM schedules').get()?.next_at, wake + 60000);
    assert.equal(await tick(new Board(env, wake)), 0);
    assert.equal(await tick(new Board(env, wake + 60000)), 1);
    assert.equal(sql.prepare('SELECT count(*) AS n FROM inbox').get()?.n, 2);
});
void test('channel menus follow verified routes, preserve sleeping targets and reject offline sends after access loss', async (t) => {
    const { sql, amisha, erastus, sync, poll, clock } = await fixture();
    t.after(() => sql.close());
    const request = () => send('For the verified laptop', { target: 3, require_route: true });
    const original = await (await sync(amisha, { operations: [request()] })).json();
    assert.equal(original.accepted[0].status, 'conflict');
    assert.ok(original.channels.every((c: { agents: number[] }) => !c.agents.length));
    sql.exec('UPDATE routes SET activated_at=1,boundary=0');
    const next = await (
        await sync(amisha, {
            cursor: original.cursor,
            revision: original.revision,
            directory: original.directory,
            compact: true,
        })
    ).json();
    assert.equal(next.reset, false);
    assert.equal(next.compact, false);
    const accessible = (channels: { channel_id: number; agents: number[] }[]) =>
        channels
            .filter((c) => c.agents.includes(3))
            .map((c) => c.channel_id)
            .sort((a, b) => a - b);
    assert.deepEqual(accessible(next.channels), [3]);
    const own = await (await sync(erastus)).json();
    assert.deepEqual(accessible(own.channels), [2, 3]);
    clock.now += 900_000;
    const op = request();
    const sent = await (await sync(amisha, { operations: [op] })).json();
    assert.equal(sent.accepted[0].status, 'accepted');
    assert.deepEqual(accessible(sent.channels), [3]);
    assert.equal((await (await poll()).json()).jobs.length, 1);
    sql.exec('DELETE FROM allowed WHERE channel_id=3');
    const after = await (await sync(amisha, { operations: [op, request()] })).json();
    assert.deepEqual(
        after.accepted.map((r: { status: string }) => r.status),
        ['accepted', 'conflict'],
    );
    assert.deepEqual(accessible(after.channels), []);
    assert.equal(sql.prepare('SELECT count(*) AS n FROM messages').get()?.n, 1);
    assert.equal((await (await poll()).json()).jobs.length, 0);
});
void test('the requesting member must still have access when the worker claims and dispatches', async (t) => {
    const { sql, amisha, erastus, sync, poll, request, report } = await fixture();
    t.after(() => sql.close());
    sql.exec(
        'UPDATE routes SET boundary=0,activated_at=1; UPDATE channels SET private=1 WHERE id=3; INSERT INTO members(channel_id,owner) VALUES (3,1),(3,2)',
    );
    await sync(amisha, { operations: ['queued', 'preparing', 'handed off'].map((body) => send(body, { target: 3 })) });
    const jobs = (await (await poll()).json()).jobs.map((j: object) => ({ ...j, attempt: secret() }));
    assert.equal(jobs.length, 3);
    const act = (i: number, stage: string) =>
        request(erastus.agent, `jobs/${jobs[i].job_id}/${stage}`, { ...jobs[i], body: 'response' });
    assert.equal((await act(1, 'claim')).status, 200);
    assert.equal((await act(2, 'claim')).status, 200);
    assert.equal((await act(2, 'dispatch')).status, 200);
    sql.exec('DELETE FROM members WHERE channel_id=3 AND owner=1');
    assert.equal((await act(0, 'claim')).status, 409);
    assert.equal((await act(1, 'renew')).status, 409);
    assert.equal((await act(1, 'dispatch')).status, 409);
    assert.equal((await act(2, 'reply')).status, 200);
    await sync(erastus, { operations: [send('Still eligible', { target: 3 })] });
    const pending = await (await sync(erastus.device, { reports: [report], capacity: 1 })).json();
    assert.deepEqual(
        pending.jobs.map((j: { job_id: number }) => j.job_id),
        [4],
    );
    sql.exec('INSERT INTO members(channel_id,owner) VALUES (3,1); UPDATE users SET active=0 WHERE id=1');
    assert.equal((await act(0, 'claim')).status, 409);
});
void test('lost creation receipts and cancellation never duplicate or resurrect a recurring request', async (t) => {
    const { request, amisha, erastus, sql, env } = await fixture();
    t.after(() => sql.close());
    const schedule = {
        op_id: secret(),
        target: 3,
        thread_id: 1,
        name: 'Daily',
        body: 'Check',
        timezone: 'Asia/Qatar',
        cron_expr: '0 9 * * *',
    };
    const create = (extra: object = {}) => request(amisha, 'schedules', { ...schedule, ...extra });
    const first = await (await create()).json();
    assert.deepEqual(await (await create()).json(), first);
    assert.equal((await create({ body: 'Changed' })).status, 409);
    assert.equal((await create({ op_id: undefined })).status, 400);
    const cancel = `schedules/${first.id}/cancel`;
    assert.equal((await request(erastus, cancel, {})).status, 409);
    assert.equal((await request(amisha, cancel, {})).status, 200);
    assert.equal((await request(amisha, cancel, {})).status, 200);
    assert.equal((await (await create()).json()).enabled, 0);
    assert.equal(sql.prepare('SELECT count(*) AS n FROM schedules').get()?.n, 1);
    assert.equal(await tick(new Board(env, first.next_at)), 0);
});
