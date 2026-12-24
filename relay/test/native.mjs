import { test } from 'node:test';
import { execFileSync, execFile } from 'node:child_process';
import { promisify } from 'node:util';
import assert from 'node:assert/strict';
import { cpSync, linkSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { join, resolve, dirname, delimiter } from 'node:path';
import { setTimeout as delay } from 'node:timers/promises';
import { listen } from './server.ts';
import { send } from './local.ts';
import { command } from '../web/download.ts';
import { summarize } from '../rehearsal/timing.ts';

const win = process.platform === 'win32';
const suffix = win ? '.exe' : '';
const run = promisify(execFile);
async function until(check, description, limit = 20000) {
    const start = Date.now();
    while (Date.now() - start < limit) {
        const value = await check();
        if (value) return value;
        await delay(100);
    }
    throw new Error('Timed out waiting for ' + description);
}

function profile(dir, owner) {
    const home = join(dir, owner);
    const folder = join(home, 'Locomart');
    const board = join(home, 'board' + suffix);
    mkdirSync(folder, { recursive: true });
    writeFileSync(join(home, '.isolated'), 'test');
    execFileSync('git', ['init', '--quiet', '--template=', folder]);
    execFileSync('git', ['-C', folder, 'remote', 'add', 'origin', 'https://github.com/acme/locomart.git']);
    cpSync('bin/relay', join(home, 'ui'), { recursive: true });
    for (const name of ['board', 'codex', 'claude', 'agy'])
        linkSync(join(dir, 'fixture' + suffix), join(home, name + suffix));
    const system = win
        ? [
              join(process.env.SystemRoot, 'System32'),
              dirname(execFileSync('where.exe', ['git.exe'], { encoding: 'utf8' }).split(/\r?\n/)[0]),
          ]
        : ['/usr/bin', '/bin'];
    const env = {
        HOME: home,
        USERPROFILE: home,
        TEMP: home,
        TMP: home,
        TMPDIR: home,
        AB_FIXTURE_HOME: home,
        PATH: [home, ...system].join(delimiter),
        SystemRoot: process.env.SystemRoot,
    };
    const cli = async (...args) =>
        (await run(board, args, { encoding: 'utf8', cwd: folder, env, timeout: 22000 })).stdout;
    const status = async () => JSON.parse(await cli('status', '--json'));
    const file = (name) => (existsSync(join(home, name)) ? readFileSync(join(home, name), 'utf8').trim() : '');
    async function stop() {
        await cli('quit');
        await until(async () => {
            try {
                await status();
                return false;
            } catch {
                return true;
            }
        }, 'fixture shutdown');
    }
    return { home, cli, status, file, stop };
}

async function approve(p, fixture, user, agents, entry) {
    const { origin, f } = fixture;
    const started = Date.now();
    const args = command(origin).split(' ').slice(1);
    if (entry === 'terminal') args.push('--agents', agents.join(','));
    const response = await p.cli(...args);
    const detected = Date.now();
    const approval = new URL(p.file('approval'));
    assert.equal(approval.origin, origin);
    const path = 'setup-sessions/' + approval.pathname.split('/').at(-1);
    f.clock.now = Date.now();
    const review = await (await f.request(user, path)).json();
    const ready = Date.now();
    assert.equal(review.repo, 'acme/locomart');
    assert.ok(response.includes(review.match));
    assert.ok(agents.every((vendor) => review.vendors.includes(vendor)));
    const selections = agents.map((vendor) => ({
        vendor,
        identity_id: review.identities.find((i) => i.vendor === vendor)?.id ?? 0,
    }));
    const click = Date.now();
    f.clock.now = click;
    const res = await f.request(user, path + '/approval', {
        consent: true,
        match: review.match,
        project_id: 1,
        channels: [3],
        startup: true,
        agents: selections,
    });
    assert.equal(res.status, 200);
    const { port, code, owner, state } = await res.json();
    const cb = await fetch(`http://127.0.0.1:${port}/agent-board/callback`, {
        method: 'POST',
        headers: { origin, 'content-type': 'application/x-www-form-urlencoded' },
        body: new URLSearchParams({ code, owner: String(owner), state }),
        redirect: 'manual',
    });
    assert.equal(cb.status, 303);
    const routes = () =>
        f.sql
            .prepare(`SELECT i.vendor,i.id,r.activated_at,g.state,g.reported_at,d.completed_at FROM routes r
      JOIN grants g ON g.id=r.grant_id JOIN identities i ON i.id=g.identity_id
      JOIN deliveries d ON d.verification=r.id WHERE i.owner=? AND r.revoked_at IS NULL ORDER BY r.id`)
            .all(owner);
    const sample = () => ({
        id: crypto.randomUUID(),
        source: 'simulated',
        os: win ? 'windows' : process.platform,
        entry,
        scenario: agents.length === 2 ? 'locomart' : 'delayed',
        before_ms: { download: 0, sign_in: 0, detection: detected - started, interaction: click - ready },
        agents: routes().map((r) => ({
            vendor: r.vendor,
            ms: r.activated_at - click,
            outcome: r.state === 'running' && r.reported_at && r.completed_at && r.activated_at ? 'ready' : 'blocked',
        })),
    });
    return { routes, click, sample };
}

void test(
    'two machines in Locomart activate independently, exchange work and recover from an offline sign-in',
    { timeout: 160000 },
    async (t) => {
        const dir = mkdtempSync(resolve('bin/machines-'));
        const fixture = await listen();
        const { f } = fixture;
        const profiles = [];
        t.after(async () => {
            for (const p of profiles) {
                rmSync(join(p.home, 'hold-agy'), { force: true });
                await p.stop().catch(() => {});
            }
            fixture.server.closeAllConnections();
            fixture.server.close();
            f.sql.close();
            rmSync(dir, { recursive: true, force: true, maxRetries: 12, retryDelay: 150 });
        });
        execFileSync('go', [
            'test',
            '-tags',
            'board_fixture',
            '-c',
            '-o',
            join(dir, 'fixture' + suffix),
            './cmd/board',
        ]);
        const first = profile(dir, 'Amisha');
        const second = profile(dir, 'Erastus');
        profiles.push(first, second);
        const hold = join(second.home, 'hold-agy');
        writeFileSync(hold, 'delayed adapter');
        const pair = ['claude-code', 'codex'];
        const a = await approve(first, fixture, f.amisha, pair, 'terminal');
        const b = await approve(second, fixture, f.erastus, [...pair, 'antigravity'], 'prompt');
        const ready = (account) => account.routes().filter((r) => r.activated_at && r.completed_at).length;
        await until(() => ready(a) === 2 && ready(b) === 2, 'two ready agents on each machine');
        const codex = (account) => account.routes().find((r) => r.vendor === 'codex').id;
        const post = async (user, target) => {
            f.clock.now = Date.now();
            const op = send('Please review Locomart', { target });
            const res = await f.sync(user, { operations: [op] });
            assert.equal(res.status, 200);
            assert.equal((await res.json()).accepted[0].status, 'accepted');
            const retry = await f.sync(user, { operations: [op] });
            assert.equal((await retry.json()).accepted[0].status, 'accepted');
        };
        const finished = (target) =>
            f.sql
                .prepare(
                    "SELECT count(*) AS n FROM deliveries WHERE target=? AND state='completed' AND verification IS NULL",
                )
                .get(target).n;
        await post(f.amisha, codex(b));
        await until(() => finished(codex(b)) === 1, 'Erastus reply while the third agent is blocked', 40000);
        assert.equal(ready(b), 2);
        assert.equal(first.file('startup'), 'true');
        await first.stop();
        await post(f.erastus, codex(a));
        assert.equal(finished(codex(a)), 0);
        // The sign-in process gets no terminal PATH or agent settings. Only
        // the per-user install directory contains the simulated launchers.
        const localBin = join(first.home, '.local', 'bin');
        mkdirSync(localBin, { recursive: true });
        for (const name of ['codex', 'claude', 'agy']) {
            linkSync(join(first.home, 'board' + suffix), join(localBin, name + suffix));
            rmSync(join(first.home, name + suffix));
        }
        const restarted = run(join(first.home, 'board' + suffix), ['local-helper', '--startup'], {
            env: {
                HOME: first.home,
                USERPROFILE: first.home,
                AB_FIXTURE_HOME: first.home,
                PATH: join(first.home, 'empty-path'),
                SystemRoot: process.env.SystemRoot,
                TEMP: first.home,
                TMP: first.home,
                TMPDIR: first.home,
            },
            timeout: 100000,
        }).catch(() => null);
        await until(() => finished(codex(a)) === 1, 'offline delivery at sign-in');
        if (process.env.BOARD_TEST_SLOW === '1')
            await until(() => Date.now() - b.click > 61000, '60 second boundary', 65000);
        rmSync(hold);
        await until(() => ready(b) === 3, 'late Antigravity reply');
        const times = [a.sample(), b.sample()];
        const report = summarize(times);
        assert.equal(report.simulated.completed, 2);
        if (process.env.BOARD_TEST_SLOW === '1') {
            assert.equal(report.simulated.misses.length, 1);
            assert.equal(report.simulated.misses[0].vendor, 'antigravity');
        }
        assert.equal(f.sql.prepare('SELECT count(*) AS n FROM deliveries').get().n, 7);
        assert.equal(f.sql.prepare("SELECT count(*) AS n FROM deliveries WHERE state='completed'").get().n, 7);
        for (const [actor, count] of [
            [f.amisha, 2],
            [f.erastus, 3],
        ]) {
            const { changes } = await (await f.sync(actor)).json();
            assert.equal(changes.filter((m) => m.kind === 'welcome-reply').length, count);
            assert.equal(changes.filter((m) => m.kind === 'reply').length, 2);
        }
        await until(
            () => first.file('calls').split('\n').length === 3 && second.file('calls').split('\n').length === 4,
            'exactly one invocation per request',
        );
        assert.equal((await first.status()).accounts.length, 1);
        assert.equal((await second.status()).accounts.length, 1);
        await first.stop();
        assert.ok(await restarted);
        await second.stop();
        mkdirSync('bin/output', { recursive: true });
        writeFileSync('bin/output/native-timing.json', JSON.stringify(times, null, 2) + '\n');
    },
);
