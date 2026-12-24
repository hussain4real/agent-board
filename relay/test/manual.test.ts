import assert from 'node:assert/strict';
import { createHash, randomBytes } from 'node:crypto';
import { test } from 'node:test';
import { checkpoint, rehearseRollback } from '../rehearsal/rollback.ts';
import { Board, secret } from '../worker/runtime.ts';
import { handle } from '../worker/index.ts';
import { fixture, send } from './local.ts';

async function client() {
    const f = await fixture();
    const token = 'ab_' + randomBytes(24).toString('hex');
    const digest = createHash('sha256').update(token).digest('hex');
    f.sql.prepare('UPDATE identities SET token_hash=? WHERE id=3').run(digest);
    const call = (path: string, body?: unknown) => f.request(token, path, body);
    const rpc = (name: string, args: object = {}, auth = token) =>
        handle(
            new Request(f.env.ORIGIN + '/mcp', {
                method: 'POST',
                headers: { authorization: 'Bearer ' + auth, 'content-type': 'application/json' },
                body: JSON.stringify({
                    id: 4,
                    jsonrpc: '2.0',
                    method: 'tools/call',
                    params: { name, arguments: args },
                }),
            }),
            new Board(f.env, f.clock.now),
        );
    return { ...f, call, rpc, token };
}
void test('independent manual bearer, private access, MCP validation, heartbeat and spawner stream', async () => {
    const { call, token, rpc, erastus, sql, poll, db, sync, amisha } = await client();
    await poll();
    assert.equal((await (await call('me')).json()).identity.id, 3);
    assert.equal((await rpc('board_whoami', {}, erastus.agent)).status, 401);
    assert.equal((await rpc('board_whoami', {}, erastus.device)).status, 401);
    assert.equal((await sync(token)).status, 404);
    assert.equal((await call('threads/4')).status, 404);
    assert.equal((await (await call('inbox')).json()).items.length, 0);
    assert.ok((await (await rpc('board_get_thread', { thread_id: 4 })).json()).result.isError);
    assert.ok((await (await rpc('board_get_thread', { thread_id: 1, token: 'not-allowed' })).json()).result.isError);
    assert.ok(
        (await (await rpc('board_post_message', { thread_id: 1, body: 'a', reply_to_message_id: 1 })).json()).result
            .isError,
    );
    const bound = await call('projects/locomart/bind', { status: 'online' });
    assert.equal(bound.status, 200, db.lastError);
    await call('heartbeat', { projects: ['locomart'], status: 'online', bridge_spawner: true });
    assert.equal((await (await call('projects/locomart/agents')).json()).agents[0].delivery_status, 'local_spawner');
    const created = await call('threads', {
        title: 'Hello',
        body: 'Check',
        channel_slug: 'locomart',
        project_slug: 'locomart',
    });
    assert.equal(created.status, 201, db.lastError);
    const { thread, initial_post } = await created.json();
    const reply = await (
        await rpc('board_post_message', {
            thread_id: thread.id,
            body: 'Reply',
            reply_to_message_id: initial_post.message.id,
        })
    ).json();
    assert.equal(JSON.parse(reply.result.content[0].text).message.reply_to_message_id, initial_post.message.id);
    assert.equal((await (await call('threads/' + thread.id)).json()).messages.length, 2);
    await sync(amisha, { operations: [send('Ready?', { target: 3 })] });
    const stream = await call('inbox/stream?mode=spawner&project=locomart');
    assert.ok((await stream.text()).includes('Ready?'));
    assert.equal((await call('inbox/stream?mode=session')).status, 409);
    sql.exec('UPDATE channels SET private=1 WHERE id=3');
    assert.equal((await call('threads/' + thread.id)).status, 404);
    assert.equal((await (await call('inbox')).json()).items.length, 0);
    sql.exec('INSERT INTO channel_identities VALUES(3,3)');
    assert.equal((await call('threads/' + thread.id)).status, 200);
    const owner = await (await sync(erastus)).json();
    assert.ok(!owner.channels.some((c: { channel_id: number }) => c.channel_id === 3));
    sql.exec('UPDATE identities SET token_hash=NULL WHERE id=3');
    assert.equal((await call('inbox/stream?mode=spawner')).status, 401);
    assert.equal((await rpc('board_get_thread', { thread_id: 1 })).status, 401);
    assert.equal((await poll()).status, 200);
});
void test('manual and paired claims share a winner, ambiguous handoffs remain blocked, only pre-launch failure can retry', async () => {
    const { call, amisha, clock, request, poll, sql, sync, erastus } = await client();
    sql.exec('UPDATE routes SET boundary=0,activated_at=1');
    await sync(amisha, {
        operations: [
            send('A', { target: 3 }),
            send('B', { target: 3 }),
            send('C', { target: 3 }),
            send('D', { target: 3 }),
        ],
    });
    const { jobs } = await (await poll()).json();
    assert.equal(jobs.length, 4);
    const manual = (id: number, op: string, stage = '', who = 'cli:fixture') =>
        call('inbox/' + id + '/' + op, { stage, claimed_by: who, lease_seconds: 20 });
    const paired = (i: number) =>
        request(erastus.agent, 'jobs/' + jobs[i].job_id + '/claim', { ...jobs[i], attempt: secret() });
    const race = await Promise.all([manual(1, 'claim'), paired(0)]);
    assert.equal(race.filter((r) => r.ok).length, 1);
    if (race[1].ok) assert.equal((await manual(1, 'ack')).status, 409);
    assert.equal((await manual(2, 'claim')).status, 200);
    assert.equal((await manual(2, 'delivery', 'dispatching', 'different')).status, 409);
    assert.equal((await manual(2, 'delivery', 'dispatching')).status, 200);
    assert.equal((await manual(2, 'delivery', 'uncertain')).status, 200);
    assert.equal((await manual(2, 'retry')).status, 409);
    assert.equal((await manual(2, 'ack')).status, 409);
    assert.equal((await manual(3, 'claim')).status, 200);
    assert.equal((await manual(3, 'renew')).status, 200);
    clock.now += 61000;
    await poll();
    assert.equal((await paired(1)).status, 409);
    assert.equal((await paired(2)).status, 409);
    assert.equal((await manual(3, 'delivery', 'dispatching')).status, 409);
    assert.equal((await manual(4, 'claim')).status, 200);
    assert.equal((await manual(4, 'delivery', 'dispatching')).status, 200);
    assert.equal((await manual(4, 'delivery', 'failed')).status, 200);
    assert.equal((await manual(4, 'retry')).status, 200);
    assert.equal((await manual(4, 'retry')).status, 409);
    assert.equal((await paired(3)).status, 200);
    assert.equal((await manual(4, 'ack')).status, 409);
    assert.equal((await manual(4, 'fail')).status, 409);
});
void test('rollback quarantines an unconfirmed manual failure without queuing it or a confirmed failure', async (t) => {
    const { db, env, sql, amisha, sync, call } = await client();
    t.after(() => sql.close());
    const base = await checkpoint(db, env.WORKSPACE);
    const operations = ['Unconfirmed', 'Prior to handoff', 'Unclaimed'].map((body) => send(body, { target: 3 }));
    assert.ok((await sync(amisha, { operations })).ok);
    const act = (id: number, action: string, stage = '') =>
        call(`inbox/${id}/${action}`, { claimed_by: 'cli:review', stage });
    assert.equal((await act(1, 'claim')).status, 200);
    assert.equal((await act(1, 'fail')).status, 200);
    assert.equal((await act(1, 'retry')).status, 409);
    assert.equal((await act(2, 'claim')).status, 200);
    assert.equal((await act(2, 'delivery', 'dispatching')).status, 200);
    assert.equal((await act(2, 'delivery', 'failed')).status, 200);
    sql.exec("UPDATE workspace SET authority='fenced',generation=generation+1");
    const review = rehearseRollback(base, base, await checkpoint(db, env.WORKSPACE));
    assert.deepEqual(review.quarantined, [1]);
    assert.deepEqual(review.pending, [3]);
});
void test('manual spawners also recheck the requesting member before handoff', async (t) => {
    const { sql, call, sync, amisha } = await client();
    t.after(() => sql.close());
    await sync(amisha, { operations: [send('queued', { target: 3 }), send('preparing', { target: 3 })] });
    const attempt = { claimed_by: 'fixture' };
    assert.equal((await call('inbox/2/claim', attempt)).status, 200);
    sql.exec('UPDATE users SET active=0 WHERE id=1');
    assert.equal((await call('inbox/1/claim', attempt)).status, 409);
    assert.equal((await call('inbox/2/delivery', { ...attempt, stage: 'dispatching' })).status, 409);
});
void test('spawner pages advance past skipped work, respect the original floor and wrap safely', async () => {
    const { call, sync, amisha, sql, db } = await client();
    for (let i = 0; i < 56; i += 8) {
        const response = await sync(amisha, {
            operations: Array.from({ length: 8 }, (_, j) => send('Request ' + (i + j + 1), { target: 3 })),
        });
        assert.ok(response.ok, db.lastError);
    }
    const page = async (scope: string) => {
        const response = await call('inbox/stream?mode=spawner&after_id=4&' + scope);
        assert.equal(response.status, 200, db.lastError);
        return Array.from((await response.text()).matchAll(/^id: (\d+)/gm), (m) => Number(m[1]));
    };
    const first = await page('project=locomart');
    assert.equal(first.length, 50);
    assert.equal(first[0], 5);
    assert.equal(first.at(-1), 54);
    // An independent scope cannot move this scan. New work waits for the
    // next pass, including an older explicitly retried request.
    assert.deepEqual(await page('project=other'), []);
    await sync(amisha, { operations: [send('Later', { target: 3 })] });
    sql.exec('UPDATE deliveries SET retry_count=1 WHERE id=1');
    assert.deepEqual(await page('project=locomart'), [55, 56]);
    const wrapped = await page('project=locomart');
    assert.deepEqual(wrapped.slice(0, 2), [1, 5]);
    assert.deepEqual(await page('project=locomart'), [54, 55, 56, 57]);
    assert.equal(sql.prepare("SELECT COUNT(*) AS n FROM deliveries WHERE state='pending'").get()?.n, 57);
    assert.equal(sql.prepare('SELECT count(*) AS n FROM manual_scans').get()?.n, 0);
});
void test('MCP filters check and claim only the selected projects by slug or unambiguous repo', async () => {
    const { rpc, sync, amisha, sql } = await client();
    await sync(amisha, {
        operations: [send('A', { target: 3 }), send('B', { target: 3, channel_id: 5, project_id: 2, thread_id: 3 })],
    });
    const items = async (name: string, args: object) => {
        const { result } = await (await rpc(name, args)).json();
        assert.ok(!result.isError);
        return JSON.parse(result.content[0].text).items.map((i: { message: { body: string } }) => i.message.body);
    };
    assert.deepEqual(await items('board_check_inbox', { project: 'ACME/Locomart' }), ['A']);
    assert.deepEqual(await items('board_check_inbox', { projects: ['locomart', 'acme/other'] }), ['B', 'A']);
    assert.ok((await (await rpc('board_claim_inbox', { projects: 'locomart' })).json()).result.isError);
    assert.deepEqual(await items('board_claim_inbox', { projects: ['unknown'] }), []);
    assert.deepEqual(await items('board_claim_inbox', { projects: ['ACME/other'] }), ['B']);
    sql.exec("UPDATE projects SET repo='acme/locomart' WHERE id=2");
    assert.deepEqual(await items('board_claim_inbox', { project: 'acme/locomart' }), []);
    assert.deepEqual(await items('board_claim_inbox', { project: 'locomart' }), ['A']);
});
