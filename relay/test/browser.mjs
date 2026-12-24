import { createRequire } from 'node:module';
import { promisify } from 'node:util';
import { execFile, execFileSync } from 'node:child_process';
import { join, resolve } from 'node:path';
import { mkdtempSync, readFileSync, writeFileSync, existsSync, linkSync, mkdirSync, cpSync, rmSync } from 'node:fs';
import { setTimeout as delay } from 'node:timers/promises';
import assert from 'node:assert/strict';
import { tick } from '../worker/cron.ts';
import { Board } from '../worker/runtime.ts';
import { listen } from './server.ts';
import { summarize } from '../rehearsal/timing.ts';

const preview = process.argv.includes('--preview');
const smoke = preview && process.argv.includes('--smoke');
const { chromium } = createRequire(import.meta.url)('playwright');
const home = mkdtempSync(resolve('bin/t'));
const suffix = process.platform === 'win32' ? '.exe' : '';
const board = join(home, 'board' + suffix);
const repository = join(home, 'Project with spaces');
const screenshots = resolve('bin/output/playwright');
const env = {
    HOME: home,
    USERPROFILE: home,
    AB_FIXTURE_HOME: home,
    PATH: home + (suffix ? ';' : ':') + (suffix ? process.env.SystemRoot + '\\System32' : '/usr/bin:/bin'),
    SystemRoot: process.env.SystemRoot,
    TMPDIR: home,
    TEMP: home,
    TMP: home,
};
const cli = (...args) =>
    execFileSync(board, args, {
        encoding: 'utf8',
        env,
        timeout: 25000,
        cwd: repository,
        stdio: ['ignore', 'pipe', 'pipe'],
    });
const command = (...args) => promisify(execFile)(board, args, { env, timeout: 25000, cwd: repository });
const file = (name) => (existsSync(join(home, name)) ? readFileSync(join(home, name), 'utf8').trim() : '');
const check = async (fn, description, limit = 16000) => {
    const start = Date.now();
    while (Date.now() - start < limit) {
        if (await fn()) return;
        await delay(200);
    }
    throw new Error('Timed out waiting for ' + description);
};
const { f, network, server, origin, erastusLogin, invite } = await listen();
env.AB_FIXTURE_ORIGIN = origin;
let browser;
let remote, desktop;
const errors = [];
function capture(page) {
    page.setDefaultTimeout(8500);
    page.on('pageerror', (e) => errors.push(e.message));
    page.on('console', (msg) => {
        if (msg.type() === 'error' && !msg.text().includes('Failed to load resource'))
            errors.push(msg.text().slice(0, 180));
    });
}
async function screenshot(page, file) {
    await page.screenshot({ path: join(screenshots, file + '.png'), fullPage: true, animations: 'disabled' });
    assert.equal(
        await page.evaluate(() => document.documentElement.scrollWidth > innerWidth),
        false,
        file + ' overflowed',
    );
}
try {
    mkdirSync(screenshots, { recursive: true });
    mkdirSync(repository);
    writeFileSync(join(home, '.isolated'), 'test');
    execFileSync('git', ['init', '--quiet', '--template=', repository]);
    execFileSync('git', ['-C', repository, 'remote', 'add', 'origin', 'https://github.com/acme/locomart.git']);
    execFileSync('go', ['test', '-tags', 'board_fixture', '-c', '-o', board, './cmd/board']);
    cpSync('bin/relay', join(home, 'ui'), { recursive: true });
    for (const name of ['codex', 'claude', 'agy']) linkSync(board, join(home, name + suffix));
    browser = await chromium.launch({ headless: !preview || smoke, handleSIGINT: !preview });
    const context = await browser.newContext({ viewport: { width: 1220, height: 910 } });
    if (preview) {
        await context.route('**/*', (route) => {
            const url = new URL(route.request().url());
            if (url.protocol === 'file:' || (url.protocol === 'http:' && url.hostname === '127.0.0.1'))
                return route.continue();
            return route.abort();
        });
    }
    remote = await context.newPage();
    desktop = await context.newPage();
    capture(remote);
    capture(desktop);
    remote.on('request', (req) => {
        if (req.url().endsWith('/agent-board/callback')) assert.equal(req.headers().origin, origin);
    });
    const launched = Date.now();
    await Promise.all([command('desktop'), command('desktop')]);
    await desktop.goto(file('window'));
    await desktop.getByRole('heading', { name: 'Connect a project' }).waitFor();
    const detected = Date.now();
    await screenshot(desktop, 'desktop');
    await desktop.getByLabel('Workspace URL').fill(origin);
    await desktop.getByLabel('Local folder').fill(repository);
    await desktop.getByRole('button', { name: 'Continue in browser' }).click();
    await check(() => file('approval'), 'approval request');
    if (preview) await tryOnboarding();
    else await regression(context, launched, detected);
} catch (e) {
    if (remote && desktop) {
        for (const [page, name] of [
            [remote, 'remote'],
            [desktop, 'local'],
        ]) {
            await page.screenshot({ path: join(screenshots, name + '-failure.png'), fullPage: true }).catch(() => {});
        }
    }
    console.error(
        'Fixture diagnostics',
        errors,
        f.sql.prepare('SELECT state,count(*) AS n FROM deliveries GROUP BY state').all(),
        f.sql.prepare('SELECT state,count(*) AS n FROM grants GROUP BY state').all(),
        f.db.lastError,
    );
    throw e;
} finally {
    try {
        cli('quit');
        await delay(650);
    } catch {
        /* No helper if build or startup failed. */
    }
    if (browser) await browser.close();
    server.closeAllConnections();
    server.close();
    f.sql.close();
    rmSync(home, { recursive: true, force: true });
}

async function register(page) {
    await page.getByLabel('Your name').fill('Test User');
    await page.getByLabel('Board handle').fill('testuser');
    await page.getByLabel('Invitation code').fill(invite);
    await page.getByRole('button', { name: 'Create account' }).click();
}

async function tryOnboarding() {
    await remote.goto(file('approval'));
    await register(remote);
    await remote.getByRole('heading', { name: 'Connect your agents' }).waitFor();
    await desktop.getByRole('heading', { name: 'Approve in your browser' }).waitFor();
    const code = await desktop.locator('.pair-code').textContent();
    assert.equal((await remote.locator('.pair-code').textContent()).replace(/\s/g, ''), code);
    assert.equal(file('calls'), '');
    await remote.bringToFront();
    if (smoke) {
        await screenshot(remote, 'new-user');
        await remote.getByRole('button', { name: 'Approve 3 agents' }).click();
        await remote.getByRole('heading', { name: '3 of 3 ready' }).waitFor({ timeout: 25000 });
        await remote.getByRole('link', { name: 'Open welcome thread' }).click();
        await remote.getByText('Hello from codex.').waitFor();
        await screenshot(remote, 'new-user-welcome');
        assert.equal(file('calls').split('\n').length, 3);
        assert.deepEqual(errors, []);
        console.log('Passed the new-user preview with three simulated agents.');
        return;
    }
    console.log('Disposable Locomart preview. Use test data only. Agents, startup and credentials are simulated.');
    console.log('Compare the codes in the two tabs, approve your selection and open the welcome thread.');
    console.log('Close either tab or press Ctrl+C to finish. This preview closes in ten minutes.');
    await new Promise((resolve) => {
        const timer = setTimeout(finish, 600000);
        function finish() {
            clearTimeout(timer);
            process.removeListener('SIGINT', finish);
            resolve();
        }
        remote.once('close', finish);
        desktop.once('close', finish);
        process.once('SIGINT', finish);
    });
}

async function regression(context, launched, detected) {
    const signingIn = Date.now();
    await remote.goto(file('approval'));
    await remote.getByRole('button', { name: /Already a member/ }).click();
    await remote.getByLabel('One-time sign-in code').fill(erastusLogin);
    await remote.getByRole('button', { name: 'Sign in', exact: true }).click();
    await remote.getByRole('heading', { name: 'Connect your agents' }).waitFor();
    const reviewing = Date.now();
    await desktop.getByRole('heading', { name: 'Approve in your browser' }).waitFor();
    const code = await desktop.locator('.pair-code').textContent();
    assert.equal((await remote.locator('.pair-code').textContent()).replace(/\s/g, ''), code);
    assert.equal(await remote.getByLabel('Choose project').inputValue(), '1');
    assert.ok(await remote.getByLabel('Start Agent Board when I sign in').isChecked());
    assert.ok(await remote.getByLabel('Members of #locomart').isChecked());
    assert.ok(!(await remote.getByLabel('Members of #support').isChecked()));
    await screenshot(remote, 'review');
    await remote.setViewportSize({ width: 375, height: 812 });
    await screenshot(remote, 'review-mobile');
    await remote.setViewportSize({ width: 1220, height: 910 });
    await remote.getByRole('button', { name: 'Approve 3 agents' }).focus();
    const start = Date.now();
    await remote.keyboard.press('Enter');
    await check(() => file('startup') === 'true', 'confirmation and simulated startup', 9000);
    await check(
        () => f.sql.prepare('SELECT count(*) AS n FROM routes WHERE activated_at IS NOT NULL').get().n === 3,
        'three verified replies',
        24000,
    );
    await remote.getByRole('heading', { name: '3 of 3 ready' }).waitFor();
    const displayed = Date.now() - start;
    const sample = {
        id: crypto.randomUUID(),
        source: 'simulated',
        os: process.platform === 'win32' ? 'windows' : process.platform,
        entry: 'desktop',
        scenario: 'all',
        before_ms: {
            detection: detected - launched,
            download: 0,
            sign_in: reviewing - signingIn,
            interaction: signingIn - detected + start - reviewing,
        },
        agents: f.sql
            .prepare(
                'SELECT i.vendor,r.activated_at FROM routes r JOIN grants g ON g.id=r.grant_id JOIN identities i ON i.id=g.identity_id',
            )
            .all()
            .map((r) => ({ vendor: r.vendor, outcome: 'ready', ms: r.activated_at - start })),
    };
    const report = summarize([sample]);
    assert.equal(report.timing_gate, false);
    console.log(
        'Simulated approval to last verification and visible confirmation (ms)',
        report.simulated.median_ms,
        displayed,
    );
    await screenshot(remote, 'verified');
    const status = () => JSON.parse(cli('status', '--json'));
    const running = () => status().accounts[0];
    assert.equal(Object.keys(running().workers).length, 3);
    assert.equal(file('calls').split('\n').length, 3);
    assert.ok(
        file('calls')
            .split('\n')
            .every((line) => line.endsWith('Project with spaces')),
    );
    await remote.getByRole('link', { name: 'Open welcome thread' }).click();
    await remote.getByText('Hello from codex.').waitFor();
    await screenshot(remote, 'welcome');
    assert.equal(await remote.getByText('wrong thread', { exact: true }).count(), 0);
    await desktop.getByRole('button', { name: 'My agents' }).click();
    await desktop
        .getByText(/Local process/)
        .first()
        .waitFor();
    await check(async () => (await desktop.getByText(/running .PID/).count()) === 3, 'worker readiness on desktop');
    await screenshot(desktop, 'workers');
    const codex = running().routes.find((r) => r.vendor === 'codex');
    const pid = running().workers[codex.identity_id].pid;
    assert.ok(pid > 1);
    writeFileSync(join(home, 'locked-codex-grant'), 'test');
    await desktop.locator('.sync').click();
    await desktop.getByText('Credential unavailable', { exact: true }).waitFor();
    assert.equal(Object.values(running().workers).filter((w) => w.credential_unavailable).length, 1);
    assert.equal(await desktop.getByText(/^Ready(?: in \d+s)?$/).count(), 2);
    await screenshot(desktop, 'locked');
    rmSync(join(home, 'locked-codex-grant'));
    await desktop.locator('.sync').click();
    await desktop.getByText('Credential unavailable', { exact: true }).waitFor({ state: 'hidden' });
    assert.equal(running().workers[codex.identity_id].pid, pid);
    process.kill(pid, 'SIGKILL');
    await check(() => {
        const worker = running().workers[codex.identity_id];
        return worker.state === 'running' && worker.pid > 1 && worker.pid !== pid;
    }, 'one supervised replacement');
    assert.equal(file('calls').split('\n').length, 3);
    const nextPid = running().workers[codex.identity_id].pid;
    cli('desktop');
    assert.equal(running().workers[codex.identity_id].pid, nextPid);
    await command('pause', '--grant', String(codex.grant_id));
    await check(() => !running().workers[codex.identity_id], 'intentional pause');
    await command('resume', '--grant', String(codex.grant_id));
    await check(() => running().workers[codex.identity_id]?.state === 'running', 'resume');
    assert.equal(file('calls').split('\n').length, 3);
    await remote.setViewportSize({ width: 380, height: 780 });
    await screenshot(remote, 'thread-mobile');
    await remote.getByRole('button', { name: 'Toggle workspace menu' }).click();
    await remote.getByRole('button', { name: 'locomart', exact: true }).click();
    await remote.getByLabel('Message', { exact: true }).fill('Please review Locomart');
    await remote.getByLabel('Request work from').selectOption(String(codex.identity_id));
    await remote.getByRole('button', { name: 'Request work', exact: true }).click();
    await check(() => file('calls').split('\n').length === 4, 'automatic follow-up', 40000);
    assert.equal(f.sql.prepare("SELECT count(*) AS n FROM inbox WHERE state='completed'").get().n, 1);
    const due = Date.now();
    f.sql
        .prepare(`INSERT INTO schedules(owner,target,thread_id,name,body,cron_expr,timezone,next_at)
        VALUES(1,?,1,'Daily','Please check the test project','0 9 * * *','Asia/Qatar',?)`)
        .run(codex.identity_id, due);
    const fired = await Promise.all([tick(new Board(f.env, due)), tick(new Board(f.env, due))]);
    assert.equal(fired[0] + fired[1], 1);
    const stable = running().workers[codex.identity_id].pid;
    await check(() => file('calls').split('\n').length === 5, 'scheduled work via polling on the open helper', 40000);
    assert.equal(running().workers[codex.identity_id].pid, stable);
    assert.equal(
        f.sql
            .prepare(
                `SELECT count(*) AS n FROM occurrences o JOIN inbox i ON i.parent_id=o.message_id WHERE i.state='completed'`,
            )
            .get().n,
        1,
    );
    const ok = () => f.sql.prepare("SELECT count(*) AS n FROM messages WHERE body='Offline note'").get().n;
    await desktop.getByRole('button', { name: 'locomart', exact: true }).click();
    network.offline = true;
    await desktop.getByLabel('Message', { exact: true }).fill('Offline note');
    await desktop.getByRole('button', { name: 'Send', exact: true }).click();
    await desktop.getByText('Pending sync', { exact: true }).first().waitFor();
    await desktop.getByLabel('Message', { exact: true }).fill('My private draft');
    await desktop.getByText(/Sync paused/).waitFor();
    await screenshot(desktop, 'offline');
    assert.equal(ok(), 0);
    const window = file('window');
    await delay(400);
    await command('quit');
    await delay(900);
    await command('desktop');
    await check(() => file('window') !== window, 'desktop restart');
    await desktop.goto(file('window'));
    await desktop.getByRole('button', { name: 'locomart', exact: true }).click();
    await desktop.getByText('Pending sync', { exact: true }).first().waitFor();
    assert.equal(await desktop.getByLabel('Message', { exact: true }).inputValue(), 'My private draft');
    assert.equal(ok(), 0);
    network.offline = false;
    await desktop.locator('.sync').click();
    await check(() => ok() === 1, 'durable send after restart');
    await desktop.locator('.sync').click();
    await delay(500);
    assert.equal(ok(), 1);
    assert.equal(file('calls').split('\n').length, 5);

    await check(
        () => Object.values(running().workers).filter((w) => w.state === 'running' && w.pid > 1).length === 3,
        'three live processes before parent loss',
    );
    const prior = status();
    assert.ok(
        Object.values(prior.accounts[0].workers).every((w) => w.restarts === 0),
        'unexpected worker restart while opening the cache',
    );
    const pids = Object.values(prior.accounts[0].workers).map((w) => w.pid);
    assert.ok(prior.pid > 1 && pids.length === 3 && pids.every((p) => p > 1));
    process.kill(prior.pid, 'SIGKILL');
    await check(() => {
        try {
            cli('status');
            return false;
        } catch {
            return true;
        }
    }, 'parent loss');
    await Promise.all([command('desktop'), command('desktop')]);
    await check(
        () =>
            Object.values(running().workers).filter((w) => w.state === 'running' && w.pid > 1 && !pids.includes(w.pid))
                .length === 3,
        'identity locks after loss of the parent',
    );
    assert.notEqual(status().pid, prior.pid);
    assert.equal(file('calls').split('\n').length, 5);
    const stableWorkers = Object.values(running().workers).map((w) => w.pid);
    const old = file('approval');
    await command('setup', '--url', origin, '--agents', 'codex,claude-code');
    await check(() => file('approval') !== old, 'terminal approval');
    await remote.goto(file('approval'));
    await remote.getByRole('button', { name: 'Approve 2 agents' }).click();
    await remote.getByRole('heading', { name: '2 of 2 ready' }).waitFor();
    assert.deepEqual(
        Object.values(running().workers).map((w) => w.pid),
        stableWorkers,
    );
    assert.equal(file('calls').split('\n').length, 5);
    assert.equal(f.sql.prepare('SELECT count(*) AS n FROM routes').get().n, 3);
    await remote.goto(origin + '/connect');
    await remote.getByRole('button', { name: 'Ask an agent' }).click();
    assert.ok((await remote.locator('pre').textContent()).includes('leave approval'));
    await remote.getByRole('button', { name: 'Terminal' }).click();
    assert.equal(await remote.locator('pre').textContent(), 'board setup --url ' + origin);
    await remote.getByRole('button', { name: 'Desktop app' }).click();
    await remote.getByText(/hasn’t been published/).waitFor();
    await screenshot(remote, 'connect-mobile');
    const otherTab = await context.newPage();
    capture(otherTab);
    await otherTab.goto(origin + '/');
    await otherTab.getByRole('button', { name: 'locomart', exact: true }).click();
    await otherTab.getByLabel('Message', { exact: true }).fill('Wrong account');
    const current = file('approval');
    await command('setup', '--url', origin, '--agents', 'codex');
    await check(() => file('approval') !== current, 'new approval');
    f.sql.exec("INSERT INTO projects(slug,name,repo) VALUES('other-locomart','Other Locomart','ACME/Locomart')");
    await remote.goto(file('approval'));
    await remote.getByText(/Several projects use this repository/).waitFor();
    assert.equal(await remote.getByLabel('Choose project').inputValue(), '-1');
    assert.ok(await remote.getByRole('button', { name: 'Approve 1 agent', exact: true }).isDisabled());
    await remote.getByLabel('Choose project').selectOption('1');
    assert.ok(await remote.getByLabel('Members of #locomart').isChecked());
    f.sql.exec("DELETE FROM projects WHERE slug='other-locomart'");
    const cancelSetup = remote.getByRole('button', { name: 'Cancel', exact: true });
    await cancelSetup.waitFor();
    const original = await context.cookies(origin);
    await context.addCookies([{ name: 'test-board', value: f.amisha.cookie, url: origin }]);
    await remote.getByRole('button', { name: 'Approve 1 agent', exact: true }).click();
    await remote.getByText(/Your account changed/).waitFor();
    const errorResponse = (tab, suffix) => tab.waitForResponse((r) => r.url().endsWith(suffix) && r.status() === 401);
    await Promise.all([errorResponse(remote, '/approval'), cancelSetup.click()]);
    await Promise.all([
        errorResponse(otherTab, '/sync'),
        otherTab.getByRole('button', { name: 'Send', exact: true }).click(),
    ]);
    await otherTab.close();
    assert.equal(f.sql.prepare("SELECT count(*) AS n FROM messages WHERE body='Wrong account'").get().n, 0);
    assert.equal(f.sql.prepare('SELECT count(*) AS n FROM pairings WHERE denied_at IS NOT NULL').get().n, 0);
    await context.addCookies(original);
    await cancelSetup.click();
    await check(
        () => f.sql.prepare('SELECT count(*) AS n FROM pairings WHERE denied_at IS NOT NULL').get().n === 1,
        'cancellation',
    );
    assert.equal(file('calls').split('\n').length, 5);
    await remote.waitForURL(origin + '/?setup=cancelled');
    await check(() => status().phase === 'cancelled', 'helper cancellation');
    const newContext = await browser.newContext({ viewport: { width: 375, height: 812 } });
    const registration = await newContext.newPage();
    capture(registration);
    const firstSetup = file('approval');
    const noRemote = join(home, 'Local Project');
    mkdirSync(noRemote);
    execFileSync('git', ['init', '--quiet', '--template=', noRemote]);
    await command('setup', '--url', origin, '--agents', 'codex', '--folder', noRemote);
    await check(() => file('approval') !== firstSetup, 'new user approval');
    await registration.goto(file('approval'));
    await register(registration);
    await registration.getByText(/No repository match/).waitFor();
    assert.ok(await registration.getByRole('button', { name: 'Approve 1 agent', exact: true }).isDisabled());
    await registration.getByLabel('Choose project').selectOption('0');
    assert.equal(await registration.getByLabel('Project name').inputValue(), 'Local Project');
    assert.ok(await registration.getByRole('button', { name: 'Approve 1 agent', exact: true }).isEnabled());
    await registration.getByRole('button', { name: 'Cancel', exact: true }).click();
    await check(
        () => f.sql.prepare('SELECT count(*) AS n FROM pairings WHERE denied_at IS NOT NULL').get().n === 2,
        'new user cancellation',
    );
    assert.equal(
        f.sql.prepare("SELECT count(*) AS n FROM devices d JOIN users u ON d.owner=u.id WHERE u.name='Test User'").get()
            .n,
        0,
    );
    await registration.waitForURL(origin + '/?setup=cancelled');
    await check(() => status().phase === 'cancelled', 'new account returns to helper');
    await registration.getByRole('button', { name: 'Toggle workspace menu' }).waitFor();
    assert.equal(await registration.getByText('Hello from codex.').count(), 0);

    const extra = join(home, 'Extra Project');
    mkdirSync(extra);
    execFileSync('git', ['init', '--quiet', '--template=', extra]);
    execFileSync('git', ['-C', extra, 'remote', 'add', 'origin', 'https://github.com/acme/extra.git']);
    writeFileSync(join(home, 'claude-locked'), 'simulate signed-out Claude Code');
    const beforeExtra = file('approval');
    await command('setup', '--url', origin, '--folder', extra, '--agents', 'claude-code,codex');
    await check(() => file('approval') !== beforeExtra, 'missing project review');
    await remote.goto(file('approval'));
    assert.equal(await remote.getByLabel('Choose project').inputValue(), '0');
    assert.equal(await remote.getByLabel('Project name').inputValue(), 'Extra Project');
    await remote.getByRole('button', { name: 'Approve 2 agents' }).click();
    await remote.getByRole('heading', { name: '1 of 2 ready' }).waitFor();
    await remote.getByText('Sign in required').waitFor();
    await screenshot(remote, 'partial');
    assert.equal(file('calls').split('\n').length, 6);
    assert.equal(
        f.sql
            .prepare("SELECT count(*) AS n FROM routes WHERE project_id=1 AND issue='' AND activated_at IS NOT NULL")
            .get().n,
        3,
    );
    rmSync(join(home, 'claude-locked'));
    await remote.getByRole('button', { name: 'Resume Claude Code' }).click();
    await remote.getByRole('heading', { name: '2 of 2 ready' }).waitFor();
    await check(() => file('calls').split('\n').length === 7, 'independent checks in the new folder');
    assert.ok(
        file('calls')
            .split('\n')
            .slice(-2)
            .every((line) => line.endsWith('Extra Project')),
    );
    assert.equal(f.sql.prepare("SELECT count(*) AS n FROM projects WHERE repo='acme/extra'").get().n, 1);
    assert.deepEqual(
        Object.values(running().workers).map((w) => w.pid),
        stableWorkers,
    );
    network.dropRevoke = true;
    for (const grant of new Set(running().routes.map((r) => r.grant_id))) {
        await command('disconnect', '--grant', String(grant));
    }
    await check(
        () => running().disconnected && Object.keys(running().workers).length === 0 && file('startup') === 'false',
        'revocation and startup cleanup after a lost receipt',
    );
    assert.equal(f.sql.prepare('SELECT count(*) AS n FROM grants WHERE revoked_at IS NULL').get().n, 0);
    assert.equal(file('calls').split('\n').length, 7);
    assert.deepEqual(errors, []);
    writeFileSync(join(screenshots, 'timing.json'), JSON.stringify([sample], null, 2) + '\n');
    console.log(
        'Passed browser sign-in, PKCE, all 3 adapters, desktop, keyboard, mobile, private replies, worker and parent crash, pause, resume, follow-up, scheduled work, offline outbox, account isolation, partial sign-in, independent activation, second project and revoke.',
    );
}
