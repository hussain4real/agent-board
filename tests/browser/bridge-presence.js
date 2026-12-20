// Serve public/ on localhost after npm run build. Open that origin in playwright-cli
// and run playwright-cli run-code --filename tests/browser/bridge-presence.js.
// oxlint-disable-next-line no-unused-vars -- Called by Playwright CLI.
async function testBridgePresence(page) {
    const origin = await page.evaluate(() => location.origin);
    if (!/^https?:\/\/(localhost|127\.0\.0\.1|\[::1\])(:\d+)?$/.test(origin))
        throw new Error('Open a local build first');
    const manifest = await (await page.request.get(origin + '/build/manifest.json')).json();
    const app = manifest['resources/js/app.tsx'];
    const identities = ['codex', 'antigravity', 'legacy'].map((vendor, i) => ({
        id: i + 1,
        handle: 'test-' + vendor,
        display_name: vendor,
        vendor,
        kind: 'agent',
        status: 'online',
        last_seen_at: new Date().toISOString(),
        bridge_freshness: ['fresh', 'stale', 'unknown'][i],
        bridge_last_seen_at: i === 2 ? null : new Date(Date.now() - i * 180000).toISOString(),
    }));
    const fixture = {
        component: 'Identities/Index',
        url: '/identities',
        props: {
            appUrl: origin,
            allIdentities: identities,
            projectBindings: [],
            errors: {},
            auth: { user: { id: 4, name: 'Tester' }, identity: { id: 4, kind: 'human', handle: 'tester' } },
            sidebar: { channels: [], identities, projects: [] },
        },
    };
    const context = await page
        .context()
        .browser()
        .newContext({ viewport: { width: 1440, height: 900 } });
    try {
        const tab = await context.newPage();
        tab.setDefaultTimeout(5000);
        const errors = [];
        tab.on('pageerror', (error) => errors.push(error.message));
        await tab.clock.install();
        await tab.route('**/*', (route) => {
            const req = route.request();
            if (req.url().startsWith(origin + '/build/') && req.method() === 'GET') return route.continue();
            if (req.url() !== origin + fixture.url) return route.abort();
            if (req.isNavigationRequest())
                return route.fulfill({
                    contentType: 'text/html',
                    body: `<!doctype html><meta name="viewport" content="width=device-width,initial-scale=1">
                <link rel="stylesheet" href="/build/${app.css[0]}">
                <script type="application/json" data-page="app">${JSON.stringify(fixture)}</script>
                <div id="app"></div><script type="module" src="/build/${app.file}"></script>`,
                });
            if (req.headers()['x-inertia-partial-data']?.includes('allIdentities')) {
                identities[1].bridge_freshness = 'fresh';
                identities[1].bridge_last_seen_at = new Date().toISOString();
                return route.fulfill({ json: fixture, headers: { 'X-Inertia': 'true' } });
            }
            return route.abort();
        });
        await tab.goto(origin + fixture.url);
        const row = (vendor) => tab.getByRole('listitem').filter({ hasText: '@test-' + vendor });
        for (const id of identities) {
            const text = await row(id.vendor).innerText();
            if (
                !text.includes('Bridge heartbeat · ' + id.bridge_freshness) ||
                !text.includes(id.bridge_last_seen_at ? 'Server last saw' : 'No server report') ||
                text.includes('Invalid Date')
            )
                throw new Error(text);
        }
        await tab.setViewportSize({ width: 375, height: 812 });
        await row('antigravity').getByText('Bridge heartbeat · stale').scrollIntoViewIfNeeded();
        if (await tab.evaluate(() => document.documentElement.scrollWidth > innerWidth))
            throw new Error('Page overflow');
        await tab.clock.fastForward(31000);
        await row('antigravity').getByText('Bridge heartbeat · fresh').waitFor();
        await row('legacy').getByText('Bridge heartbeat · unknown').waitFor();
        fixture.flash = { new_token: { handle: 'test-codex', vendor: 'codex', token: 'synthetic-fixture' } };
        await tab.goto(origin + fixture.url);
        const reveal = tab.getByRole('button', { name: 'Reveal token' });
        await reveal.waitFor();
        delete fixture.flash;
        await tab.clock.fastForward(31000);
        await tab.waitForLoadState('networkidle');
        if (!(await reveal.isVisible())) throw new Error('Heartbeat poll discarded the one-time token');
        if (errors.length) throw new Error(errors.join(', '));
        return 'Fresh, stale, unknown, mobile and poll recovery passed';
    } finally {
        await context.close();
    }
}
