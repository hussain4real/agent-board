import assert from 'node:assert/strict';
import { createHash, generateKeyPairSync, sign } from 'node:crypto';
import { mkdirSync, mkdtempSync, readFileSync, rmSync } from 'node:fs';
import { createRequire } from 'node:module';
import { resolve, join } from 'node:path';
import { test } from 'node:test';
import { build } from 'vite';
import { packageName } from '../release/manifest.ts';
import { command } from '../web/download.ts';
import { fixture } from './local.ts';

const { chromium } = createRequire(import.meta.url)('playwright');
const origin = 'https://pilot.example.invalid';

void test('mobile setup copies the complete pinned command and withholds invalid or expired downloads', async (t) => {
    const { publicKey, privateKey } = generateKeyPairSync('ed25519');
    const bytes = Buffer.from('inert test data');
    const files = ['cli', 'desktop'].map((kind) => {
        const target = { os: 'darwin', arch: 'arm64', kind };
        return {
            ...target,
            filename: packageName(target, '1.2.3'),
            minimum: '14.0',
            bytes: bytes.length,
            sha256: createHash('sha256').update(bytes).digest('hex'),
        };
    });
    const now = Date.now();
    const payload = Buffer.from(
        JSON.stringify({ protocol: 1, origin, version: '1.2.3', issued_at: now, expires_at: now + 60000, files }),
    );
    const envelope = {
        payload: payload.toString('base64url'),
        signature: sign(null, payload, privateKey).toString('base64url'),
    };
    const output = resolve('bin/output/playwright');
    mkdirSync(output, { recursive: true });
    const dir = mkdtempSync(resolve('bin/signed-client-'));
    t.after(() => rmSync(dir, { recursive: true, force: true }));
    await build({
        configFile: resolve('relay/vite.config.ts'),
        define: { 'import.meta.env.VITE_BOARD_RELEASE_KEY': JSON.stringify(publicKey.export({ format: 'jwk' }).x) },
        build: { outDir: dir },
        logLevel: 'error',
    });
    const f = await fixture(origin);
    f.clock.now = now;
    t.after(() => f.sql.close());
    const browser = await chromium.launch();
    t.after(() => browser.close());
    const page = await browser.newPage({ viewport: { width: 360, height: 760 } });
    page.setDefaultTimeout(5000);
    await page.clock.install({ time: now });
    // Keep the system clipboard untouched.
    await page.addInitScript(() =>
        Object.defineProperty(navigator, 'clipboard', {
            value: {
                writeText: async (value) => {
                    window.copied = value;
                },
            },
        }),
    );
    let corrupt = false,
        invalid = false;
    const downloads = [];
    page.on('download', (d) => downloads.push(d));
    await page.route('**/*', async (route) => {
        const req = route.request();
        const url = new URL(req.url());
        const path = url.pathname;
        if (url.origin !== origin) return route.abort();
        if (path === '/downloads/manifest.json')
            return route.fulfill({ json: invalid ? { ...envelope, signature: 'tampered' } : envelope });
        if (path === '/downloads/' + files[1].filename)
            return route.fulfill({
                body: corrupt ? Buffer.alloc(bytes.length) : bytes,
                contentType: 'application/octet-stream',
            });
        if (path.startsWith('/api/v1/')) {
            const res = await f.request(f.erastus, path.slice(8), req.postData() ? req.postDataJSON() : undefined);
            return route.fulfill({ status: res.status, body: await res.text(), contentType: 'application/json' });
        }
        if (path === '/connect') return route.fulfill({ path: join(dir, 'index.html') });
        if (/^\/(logo\.svg|assets\/[\w.-]+\.(css|js))$/.test(path)) return route.fulfill({ path: join(dir, path) });
        return route.abort();
    });
    await page.goto(origin + '/connect');
    await page.getByLabel('Operating system').selectOption('darwin');
    await page.getByLabel('Processor').selectOption('arm64');
    const button = (name) => page.getByRole('button', { name, exact: true });
    const expected = command(origin, files[0]);
    await page.getByText(/Version 1.2.3/).waitFor();
    for (const [tab, name] of [
        ['Ask an agent', 'Copy prompt'],
        ['Terminal', 'Copy command'],
    ]) {
        await button(tab).click();
        const pos = await button(name).boundingBox();
        assert.ok(pos && pos.y >= 0 && pos.y + pos.height < 760);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false);
        const visible = await page.locator('pre').textContent();
        assert.ok(visible.endsWith(expected));
        if (tab === 'Terminal') assert.equal(visible, expected);
        else await page.screenshot({ path: join(output, 'prompt-mobile.png') });
        await button(name).click();
        await button('Copied').waitFor();
        assert.equal(await page.evaluate(() => window.copied), visible);
    }
    await button('Desktop app').click();
    const save = button('Download for macOS');
    corrupt = true;
    await save.click();
    await page.getByText(/could not be verified/).waitFor();
    assert.equal(downloads.length, 0);
    corrupt = false;
    const [retrieved] = await Promise.all([page.waitForEvent('download'), save.click()]);
    assert.equal(retrieved.suggestedFilename(), files[1].filename);
    assert.deepEqual(readFileSync(await retrieved.path()), bytes);
    await page.clock.fastForward(61000);
    await page.getByText(/release expired/).waitFor();
    assert.equal(await save.count(), 0);
    await button('Terminal').click();
    assert.equal(await page.locator('pre').count(), 0);
    invalid = true;
    await page.reload();
    await page.getByText(/Release verification failed/).waitFor();
    assert.equal(await page.locator('pre').count(), 0);
    assert.equal(downloads.length, 1);
});
