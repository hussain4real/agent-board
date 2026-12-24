import { test } from 'node:test';
import assert from 'node:assert/strict';
import { checkpoint, rehearseRollback } from '../rehearsal/rollback.ts';
import { Board, secret } from '../worker/runtime.ts';
import { tick } from '../worker/cron.ts';
import { fixture, send } from './local.ts';

void test('rollback retains target-only edits, deletions, access changes, schedules and uncertain work with no live dispatcher', async () => {
    const f = await fixture();
    const { db, env, sql, poll, request, sync, clock, amisha, erastus } = f;
    const capture = () => checkpoint(db, env.WORKSPACE);
    const post = async (...operations: unknown[]) => {
        const res = await sync(amisha, { operations });
        assert.equal(res.status, 200, db.lastError);
        const body = await res.json();
        assert.ok(body.accepted.every((r: { status: string }) => r.status === 'accepted'));
        return body;
    };
    const messages = (await post(send('initial'), send('to remove'))).changes;
    const base = await capture();
    await assert.rejects(checkpoint(db, 'production'));
    await assert.rejects(checkpoint(db, 'pilot-other'));
    const handle = async (complete: boolean) => {
        const item = (await (await poll()).json()).jobs[0];
        const payload = { ...item, attempt: secret(), body: 'confirmed' };
        for (const stage of ['claim', 'dispatch', complete ? 'reply' : 'uncertain']) {
            const res = await request(erastus.agent, `jobs/${item.job_id}/${stage}`, payload);
            assert.equal(res.status, 200, db.lastError);
        }
        return item.job_id;
    };
    await handle(true);
    const schedule = await (
        await request(amisha, 'schedules', {
            op_id: secret(),
            target: 3,
            thread_id: 1,
            name: 'Daily',
            body: 'Test',
            cron_expr: '0 9 * * *',
            timezone: 'Asia/Qatar',
        })
    ).json();
    clock.now = schedule.next_at;
    await tick(new Board(env, clock.now));
    const inFlight = await handle(false);
    const divergent = await capture();
    await post(
        send('corrected', { action: 'edit', version: 1, message_id: messages[0].id }),
        send('', { action: 'delete', version: 1, message_id: messages[1].id }),
        send('target-only', { target: 3 }),
    );
    sql.exec(
        "UPDATE channels SET private=1 WHERE id=4; INSERT INTO members(channel_id,owner,role) VALUES(4,2,'member')",
    );
    const live = await capture();
    assert.throws(() => rehearseRollback(base, base, live), /Fence/);
    sql.exec("UPDATE workspace SET authority='fenced',generation=2");
    const target = await capture();
    assert.equal((await poll()).status, 503);
    await assert.rejects(tick(new Board(env, clock.now + 86400000)));
    assert.throws(() => rehearseRollback(base, divergent, target), /diverged/);
    assert.throws(() => rehearseRollback(base, base, { ...target, rows: target.rows.slice(0, -1) }), /checksum/);
    const { candidate, quarantined, pending, summary } = rehearseRollback(base, structuredClone(base), target);
    assert.deepEqual(quarantined, [inFlight]);
    assert.equal(pending.length, 1);
    assert.deepEqual(candidate, target);
    assert.equal(JSON.stringify(candidate).includes(erastus.agent), false);
    assert.ok(!candidate.rows.some((r) => r.value.includes('token_hash') || r.value.includes('device_hash')));
    assert.ok(summary.some((r) => r.kind === 'members' && r.operation === 'added'));
    assert.ok(summary.some((r) => r.kind === 'messages' && r.operation === 'updated' && r.n === 2));
    assert.ok(summary.some((r) => r.kind === 'occurrences' && r.operation === 'added' && r.n === 1));
    assert.equal(rehearseRollback(base, candidate, target).summary.length, 0);
    assert.deepEqual(await capture(), target);
});
