import { test } from 'node:test';
import assert from 'node:assert/strict';
import { tick } from '../worker/cron.ts';
import { Board, hash, secret } from '../worker/runtime.ts';
import { fixture, send } from './local.ts';

async function pending() {
    const f = await fixture(undefined, false);
    const credentials = { device: secret(), codex: secret(), 'claude-code': secret(), antigravity: secret() };
    const verifier = secret(),
        proof = secret();
    const start = {
        version: 1,
        device: await hash('device/' + proof),
        platform: 'darwin',
        repo: 'ACME/Locomart',
        project: 'Locomart',
        vendors: ['codex', 'claude-code', 'antigravity'],
        challenge: await hash(verifier),
        state: secret(),
        port: 32345,
    };
    const res = await f.request(null, 'setup-sessions', start);
    assert.equal(res.status, 201, f.db.lastError);
    const { ref, match } = await res.json();
    const path = 'setup-sessions/' + ref;
    const approve = (changes: object = {}) =>
        f.request(f.erastus, path + '/approval', {
            consent: true,
            match,
            project_id: 1,
            channels: [3],
            startup: true,
            agents: [
                { vendor: 'codex', identity_id: 3 },
                { vendor: 'claude-code', identity_id: 4 },
                { vendor: 'antigravity', identity_id: 0 },
            ],
            ...changes,
        });
    const exchange = (code: string, changes: object = {}) =>
        f.request(null, 'setup-exchanges', { ref, code, verifier, credentials, proof, owner: 2, ...changes });
    const confirm = () => f.request(null, 'setup-confirmations', { ref, device: credentials.device });
    return { ...f, approve, exchange, confirm, credentials, path, start, ref };
}

void test('PKCE approval, separate profile and grant tokens, independent activation, private scope and late completion', async () => {
    const f = await pending();
    const { approve, exchange, confirm, erastus, amisha, request, path, db, credentials, sync, sql, clock } = f;
    const view = await (await request(erastus, path)).json();
    assert.equal(view.repo, 'acme/locomart');
    assert.equal(view.vendors.length, 3);
    assert.equal(view.identities.length, 2);
    const approveRes = await approve();
    assert.equal(approveRes.status, 200, db.lastError);
    const callback = await approveRes.json();
    assert.equal(callback.state, f.start.state);
    assert.equal(callback.port, 32345);
    assert.equal((await approve()).status, 409);
    assert.equal((await request(amisha, path)).status, 404);
    assert.equal((await exchange(callback.code, { verifier: secret() })).status, 409);
    assert.equal((await exchange(callback.code, { proof: secret() })).status, 409);
    assert.equal((await exchange(callback.code, { owner: 1 })).status, 409);
    assert.equal((await exchange(callback.code)).status, 200, db.lastError);
    assert.equal((await exchange(callback.code)).status, 409);
    assert.equal((await sync(credentials.device)).status, 401);
    const confirmed = await confirm();
    assert.equal(confirmed.status, 200, db.lastError);
    const config = await confirmed.json();
    assert.equal(config.routes.length, 3);
    assert.equal(config.startup, true);
    assert.deepEqual(await (await confirm()).json(), config);
    const poll = async () => {
        const reports = config.routes.map((r: { grant_id: number; vendor: keyof typeof credentials }) => ({
            grant_id: r.grant_id,
            token: credentials[r.vendor],
            state: r.vendor === 'antigravity' ? 'missing' : 'running',
        }));
        const res = await sync(credentials.device, { reports });
        assert.equal(res.status, 200, db.lastError);
        return res.json();
    };
    const batch = await poll();
    assert.equal(batch.jobs.length, 2);
    assert.equal(new Set(batch.jobs.map((j: { thread_id: number }) => j.thread_id)).size, 1);
    assert.deepEqual(
        batch.channels.map((c: { channel_id: number }) => c.channel_id).sort((a: number, b: number) => a - b),
        [2, 3],
    );
    const work = async (target: number, auth: string) => {
        const job = batch.jobs.find((j: { identity_id: number }) => j.identity_id === target);
        const attempt = { ...job, attempt: secret() };
        const call = (stage: string, token = auth) =>
            request(token, 'jobs/' + job.job_id + '/' + stage, { ...attempt, body: 'I am ready' });
        assert.equal((await call('claim', credentials.antigravity)).status, 409);
        assert.equal((await call('claim')).status, 200);
        assert.equal((await call('dispatch')).status, 200);
        return () => call('reply');
    };
    const codex = await work(3, credentials.codex);
    const claude = await work(4, credentials['claude-code']);
    clock.now += 12000;
    assert.equal((await codex()).status, 200);
    await sync(amisha, { operations: [send('now', { target: 3 }), send('before activation', { target: 4 })] });
    const first = await poll();
    assert.equal(first.jobs.length, 1);
    assert.equal(first.jobs[0].identity_id, 3);
    clock.now += 63000;
    assert.equal((await claude()).status, 200);
    const progress = await (await request(erastus, path)).json();
    assert.equal(progress.routes.filter((r: { phase: string }) => r.phase === 'active').length, 2);
    assert.equal(
        progress.routes.find((r: { vendor: string }) => r.vendor === 'claude-code').activated_at - progress.approved_at,
        75000,
    );
    assert.equal((await poll()).jobs.length, 1);
    assert.equal(sql.prepare('SELECT count(*) AS n FROM deliveries WHERE verification IS NOT NULL').get()?.n, 2);
});
void test('unapproved, denied, expired and mismatched identities leave no active device', async () => {
    const f = await pending();
    assert.equal((await f.approve({ agents: [{ vendor: 'codex', identity_id: 4 }] })).status, 409);
    assert.equal((await f.approve({ channels: [5] })).status, 409);
    assert.equal((await f.approve({ match: 'bad' })).status, 400);
    assert.equal(
        (await f.approve({ project_id: 0, include_project: true, name: 'Locomart', channels: [] })).status,
        409,
    );
    assert.equal((await f.approve({ deny: true })).status, 200);
    assert.equal((await f.approve()).status, 410);
    assert.equal(f.sql.prepare('SELECT count(*) AS n FROM devices').get()?.n, 0);
    const other = await pending();
    other.clock.now += 600001;
    assert.equal((await other.approve()).status, 410);
    for (const bad of [
        { repo: 'https://example.invalid/repo' },
        { port: 80 },
        { project: '/Users/you/locomart' },
        { vendors: ['unknown'] },
    ]) {
        assert.equal((await f.request(null, 'setup-sessions', { ...f.start, ...bad })).status, 400);
    }
});
void test('competing project creation, archived project and access loss before confirmation', async () => {
    const f = await pending();
    f.sql.exec('DELETE FROM allowed; UPDATE projects SET archived=1 WHERE id=1');
    assert.equal((await f.approve()).status, 409);
    f.sql.exec(
        "UPDATE projects SET archived=0,repo='other/one',slug='old' WHERE id=1; UPDATE channels SET slug='old' WHERE id=3",
    );
    const create = () => f.approve({ project_id: 0, name: 'Locomart', channels: [], include_project: true });
    const results = await Promise.all([create(), create()]);
    assert.deepEqual(
        results.map((r) => r.status).sort((a: number, b: number) => a - b),
        [200, 409],
        f.db.lastError,
    );
    assert.equal(f.sql.prepare("SELECT count(*) AS n FROM projects WHERE repo='acme/locomart'").get()?.n, 1);
    const accepted = results.find((r) => r.ok);
    assert.ok(accepted);
    const code = (await accepted.json()).code;
    assert.equal((await f.exchange(code)).status, 200);
    f.sql.exec("UPDATE channels SET private=1 WHERE slug='locomart'");
    assert.equal((await f.confirm()).status, 409);
    assert.equal(f.sql.prepare('SELECT count(*) AS n FROM grants').get()?.n, 0);
});
void test('a tab that changed accounts cannot submit the previous review, send pending work or read a stale cursor', async (t) => {
    const { request, path, sql, amisha, erastus } = await pending();
    t.after(() => sql.close());
    const reviewed = { 'X-Board-Actor': '2' };
    assert.equal((await request(erastus, path, undefined, reviewed)).status, 200);
    assert.equal((await request(amisha, path + '/approval', { deny: true }, reviewed)).status, 401);
    assert.equal((await request(amisha, 'sync', { operations: [send('Wrong author')] }, reviewed)).status, 401);
    assert.equal((await request(amisha, 'sync', { compact: true, cursor: 3 }, reviewed)).status, 401);
    assert.equal(sql.prepare('SELECT count(*) AS n FROM messages').get()?.n, 0);
    assert.equal(sql.prepare('SELECT denied_at FROM pairings').get()?.denied_at, null);
    assert.equal((await request(erastus, path + '/approval', { deny: true }, reviewed)).status, 200);
});
void test('hourly cleanup expires only unfinished staging and preserves a lost confirmation', async (t) => {
    for (const confirmed of [false, true]) {
        const f = await pending();
        t.after(() => f.sql.close());
        const { code } = await (await f.approve()).json();
        assert.ok((await f.exchange(code)).ok);
        const previous = confirmed ? await (await f.confirm()).json() : null;
        f.clock.now = (Math.floor(f.clock.now / 3600000) + 2) * 3600000;
        await tick(new Board(f.env, f.clock.now));
        const res = await f.request(null, 'setup-preview', { ref: f.ref, device: f.credentials.device });
        if (confirmed) {
            assert.equal(res.status, 200);
            assert.deepEqual(await (await f.confirm()).json(), previous);
        } else {
            for (const response of [res, await f.confirm()]) {
                assert.equal(response.status, 410);
                const body = await response.json();
                assert.equal(body.code, 'setup_expired');
                assert.equal(body.ref, f.ref);
                assert.equal(body.workspace, f.env.WORKSPACE);
            }
            assert.equal((await f.request(f.erastus, f.path)).status, 404);
        }
    }
});
