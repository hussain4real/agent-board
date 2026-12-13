// After npm run build, serve public/ on localhost and open it with playwright-cli open <url> --browser=chrome.
// Run playwright-cli run-code --filename tests/browser/mobile-composer.js. Only compiled assets use the server.
// oxlint-disable-next-line no-unused-vars -- Playwright CLI invokes the function by filename.
async function testMobileComposer(page) {
    const origin = await page.evaluate(() => location.origin);
    const manifest = await (await page.request.get(origin + '/build/manifest.json')).json();
    const app = manifest['resources/js/app.tsx'];
    const channel = { id: 1, slug: 'mobile', name: 'Mobile' };
    const thread = {
        id: 1,
        channel_id: 1,
        title: 'Mobile regression',
        status: 'open',
        github_repo: 'example/fixture',
        github_issue_number: 1,
        github_sync_enabled: true,
    };
    const identities = Array.from({ length: 12 }, (_, id) => ({
        id: id + 1,
        handle: 'tester-' + id,
        display_name: 'Tester ' + id,
        kind: 'agent',
        status: 'offline',
    }));
    const fixture = {
        component: 'Board/Index',
        url: '/threads/1',
        props: {
            channel,
            threads: [thread],
            activeThread: thread,
            threadSelected: true,
            messages: [],
            commands: [],
            commandRuns: [],
            statusFilter: '',
            errors: {},
            auth: { user: { name: 'Tester' }, identity: identities[0] },
            sidebar: { channels: [channel], identities, projects: [] },
        },
    };
    const context = await page
        .context()
        .browser()
        .newContext({
            isMobile: true,
            hasTouch: true,
            viewport: { width: 375, height: 812 },
        });
    try {
        const tab = await context.newPage();
        tab.setDefaultTimeout(4000);
        const pushes = [];
        await tab.route('**/*', (route) => {
            const request = route.request();
            if (request.url().startsWith(origin + '/build/') && request.method() === 'GET') return route.continue();
            if (request.url() === origin + '/threads/1/messages' && request.method() === 'POST') {
                pushes.push(request.postDataJSON().force_github_sync);
                return route.fulfill({ json: fixture, headers: { 'X-Inertia': 'true' } });
            }
            if (request.isNavigationRequest()) {
                return route.fulfill({
                    contentType: 'text/html',
                    body: `<!doctype html><meta name="viewport" content="width=device-width,initial-scale=1">
                        <link rel="stylesheet" href="/build/${app.css[0]}">
                        <script type="application/json" data-page="app">${JSON.stringify(fixture)}</script>
                        <div id="app"></div><script type="module" src="/build/${app.file}"></script>`,
                });
            }
            return route.abort();
        });
        await tab.goto(origin + fixture.url);
        const draft = tab.locator('textarea').first();
        await draft.tap();
        await draft.pressSequentially('@tester');
        const list = tab.getByRole('listbox');
        await list.waitFor();
        const box = await list.boundingBox();
        const cdp = await context.newCDPSession(tab);
        for (let i = 0; i <= 10; i++) {
            await cdp.send('Input.dispatchTouchEvent', {
                type: i ? 'touchMove' : 'touchStart',
                touchPoints: [{ x: box.x + 40, y: box.y + box.height - 25 - i * 14 }],
            });
        }
        await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
        if ((await draft.inputValue()) !== '@tester') throw new Error('Swiping inserted a mention');
        await tab.waitForFunction(() => document.querySelector('[role=listbox]')?.scrollTop > 0);
        const last = list.getByRole('option').last();
        const handle = (await last.innerText()).match(/@tester-\d+/)[0];
        await last.tap();
        if ((await draft.inputValue()) !== handle + ' ') throw new Error('Tap should insert one mention');

        const options = tab.getByRole('button', { name: 'Mentions, commands, and options' });
        await options.tap();
        await tab.getByRole('checkbox', { name: 'Push to GitHub' }).check();
        await options.tap();
        for (const label of ['Send message and push to GitHub', 'Send message']) {
            await draft.fill('Test ' + label);
            await tab.getByRole('button', { name: label, exact: true }).tap();
            await tab.waitForFunction(() => document.querySelector('textarea').value === '');
        }
        if (JSON.stringify(pushes) !== '[true,false]')
            throw new Error('Unexpected GitHub flags ' + JSON.stringify(pushes));

        await tab.setViewportSize({ width: 844, height: 390 });
        await draft.fill('draft '.repeat(30));
        await tab.setViewportSize({ width: 375, height: 812 });
        await tab.waitForFunction(() => {
            const field = document.querySelector('textarea');
            return field.scrollHeight <= field.clientHeight || getComputedStyle(field).overflowY === 'auto';
        });
        return 'Passed mention swipe and tap, single-message GitHub push, and draft resize';
    } finally {
        await context.close();
    }
}
