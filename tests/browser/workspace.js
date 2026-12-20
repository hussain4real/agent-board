// Serve a local production build and use playwright-cli run-code --filename tests/browser/workspace.js.
// Only compiled assets are requested from the server. Every workspace response below is synthetic.
// oxlint-disable-next-line no-unused-vars -- Playwright CLI invokes the function by filename.
async function testWorkspace(page) {
    const origin = await page.evaluate(() => location.origin);
    if (!/^https?:\/\/(localhost|127\.0\.0\.1|\[::1\])(:\d+)?$/.test(origin))
        throw new Error('Open a local build first');
    const manifest = await (await page.request.get(origin + '/build/manifest.json')).json();
    const app = manifest['resources/js/app.tsx'];
    const context = await page
        .context()
        .browser()
        .newContext({
            viewport: { width: 1366, height: 860 },
            reducedMotion: 'reduce',
            hasTouch: true,
        });
    const tab = await context.newPage();
    tab.setDefaultTimeout(4000);
    const failures = [];
    tab.on('pageerror', (error) => failures.push(error.message));
    const channel = { id: 1, slug: 'reviews', name: 'Reviews', is_private: true, created_by_user_id: 10 };
    const user = { id: 10, name: 'Reviewer' };
    const human = {
        id: 1,
        handle: 'reviewer',
        display_name: 'Reviewer',
        kind: 'human',
        user_id: 10,
        vendor: 'human',
        status: 'online',
    };
    const agent = {
        id: 2,
        handle: 'runner',
        display_name: 'Runner',
        kind: 'agent',
        user_id: null,
        owner_user_id: 10,
        vendor: 'codex',
        status: 'idle',
    };
    const other = { ...agent, id: 3, handle: 'visitor', owner_user_id: 11 };
    const project = { id: 4, slug: 'demo', name: 'Demo' };
    const thread = { id: 5, channel_id: 1, project_id: 4, project, title: 'Review the parser', status: 'review' };
    const common = {
        errors: {},
        auth: { user, identity: human },
        github: { connected: false, oauthEnabled: false },
        sidebar: { channels: [channel], projects: [project], identities: [human, agent, other], unreadCounts: {} },
    };
    const board = {
        sidebar: {
            ...common.sidebar,
            identities: [
                ...common.sidebar.identities,
                {
                    ...agent,
                    id: 11,
                    handle: 'claude',
                    display_name: 'Claude Code',
                    vendor: 'claude-code',
                    status: 'online',
                },
                { ...agent, id: 12, handle: 'codex', display_name: 'Codex', status: 'offline' },
            ],
        },
        channel,
        threads: [thread],
        activeThread: thread,
        threadSelected: true,
        messages: [],
        commands: [
            { id: 6, name: 'review', description: 'Review the current change', is_enabled: true },
            { id: 7, name: 'outside', target_identity_id: other.id, is_enabled: true },
            { id: 8, name: 'disabled', is_enabled: false },
        ],
        commandRuns: [],
        statusFilter: '',
        canManageChannel: false,
        deliveryStatuses: { '2:4': 'local_spawner' },
    };
    const button = (name, within = tab) => within.getByRole('button', { name, exact: true });
    const dialog = tab.getByRole('dialog');
    const assert = (value, message) => {
        if (!value) throw new Error(message);
    };
    const focused = async (locator) =>
        assert(await locator.evaluate((el) => el === document.activeElement), 'Unexpected focus at ' + locator);
    let fixture;
    const writes = [];
    async function visit(component, url, props, flash = {}) {
        fixture = { component, url, props: { ...common, ...props }, flash };
        await tab.goto(origin + url);
        await tab.locator('main').waitFor();
        await tab.waitForFunction(() => document.title.trim().length > 0);
    }
    async function layout() {
        const issues = await tab.evaluate(() => {
            const shown = (e) => e.getBoundingClientRect().width > 0 && e.checkVisibility({ visibilityProperty: true });
            const root = document.querySelector('dialog[open]') || document.querySelector('main');
            const errors = [];
            if (document.documentElement.scrollWidth > innerWidth + 1) errors.push('document overflow');
            if (!document.querySelector('dialog[open]') && ![...document.querySelectorAll('h1')].some(shown))
                errors.push('missing heading');
            for (const e of root.querySelectorAll('button,select,input,textarea')) {
                if (!shown(e)) continue;
                if (
                    !e.getAttribute('aria-label') &&
                    !e.getAttribute('aria-labelledby') &&
                    !e.labels?.length &&
                    !e.innerText.trim()
                )
                    errors.push('unnamed ' + e.outerHTML.slice(0, 120));
                const box = e.getBoundingClientRect();
                if (box.right > innerWidth + 1 || box.left < -1) errors.push('offscreen ' + e.outerHTML.slice(0, 60));
                if (e.matches('button,select') && (box.height < 43.5 || box.width < 43.5))
                    errors.push('small target ' + e.outerHTML.slice(0, 60));
            }
            return errors;
        });
        assert(!issues.length, issues.join(', '));
    }
    async function checkPhoneViewport() {
        const menu = button('Open menu');
        await menu.tap();
        const channels = dialog.getByRole('navigation', { name: 'Channels' });
        await channels.waitFor();
        if (context.browser().browserType().name() === 'chromium') {
            const { y } = await channels.boundingBox();
            const cdp = await context.newCDPSession(tab);
            for (let i = 0; i <= 12; i++) {
                await cdp.send('Input.dispatchTouchEvent', {
                    type: i ? 'touchMove' : 'touchStart',
                    touchPoints: [{ x: 270 - 20 * i, y: y + 25 }],
                });
            }
            await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
            await cdp.detach();
        } else {
            await button('Close menu', dialog).tap();
        }
        await dialog.waitFor({ state: 'hidden' });

        // Phones can resize the visual viewport without changing CSS media queries.
        await tab.evaluate(() => {
            Object.defineProperty(window.visualViewport, 'height', { value: 256, configurable: true });
            window.visualViewport.dispatchEvent(new Event('resize'));
        });
        const draft = tab.getByRole('textbox', { name: 'Message #reviews' });
        await draft.fill('A long draft\n'.repeat(12));
        const send = await button('Send message').boundingBox();
        assert(send.y >= 0 && send.y + send.height <= 256, 'Keyboard obscured Send');
        await draft.press('Control+k');
        const results = await dialog.getByRole('listbox').boundingBox();
        assert(results.height >= 44 && results.y + results.height <= 256, 'Keyboard obscured quick search');
        await tab.keyboard.press('Escape');
        await tab.evaluate(() => {
            delete window.visualViewport.height;
            window.visualViewport.dispatchEvent(new Event('resize'));
        });
    }
    async function checkDelegationUpdates() {
        const alternative = { ...project, id: 9, slug: 'frontend' };
        const repository = { ...project, github_repo: 'example/demo' };
        const reviewer = { ...agent, id: 12, handle: 'review-bot' };
        const sidebar = {
            ...common.sidebar,
            identities: [human, agent, reviewer],
            projects: [alternative, repository],
        };
        const activeThread = { ...thread, project_id: null, project: null, github_repo: repository.github_repo };
        await visit('Board/Index', '/threads/5', { ...board, sidebar, activeThread });
        await button('Delegate to project').click();
        const target = dialog.getByLabel('Delegate recipient');
        const route = dialog.getByLabel('Delegate project');
        assert((await route.locator('option:checked').innerText()).includes('demo'), 'Missed repository project');
        await dialog.getByText('Local router').waitFor();
        await route.selectOption('9');
        await target.selectOption('12');
        const task = dialog.getByLabel('Delegation task description');
        await task.fill('Check navigation');

        const updates = {
            activeThread: { ...thread, title: 'Updated during delegation' },
            sidebar,
            deliveryStatuses: { '12:9': 'cloud_wake' },
        };
        async function reload(request) {
            const keys = request.request().headers()['x-inertia-partial-data']?.split(',');
            if (!keys) return request.fallback();
            const props = Object.fromEntries(Object.entries(updates).filter(([key]) => keys.includes(key)));
            return request.fulfill({ json: { ...fixture, props }, headers: { 'X-Inertia': 'true' } });
        }
        await tab.route('**/threads/5*', reload);
        await tab.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
        await dialog.getByText(updates.activeThread.title).waitFor();
        assert((await route.inputValue()) === '9', 'Live update replaced an explicit project');
        await dialog.getByText('Cloud wake').waitFor();
        updates.sidebar = { ...sidebar, identities: [human, agent] };
        await tab.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
        await target.locator('option[value="12"]').waitFor({ state: 'detached' });
        const send = button('Send delegation', dialog);
        assert((await send.isDisabled()) && !(await target.inputValue()), 'Silently redirected to another agent');
        await target.selectOption('2');
        assert((await send.isEnabled()) && (await task.inputValue()) === 'Check navigation', 'Lost delegation draft');
        await tab.keyboard.press('Escape');
        await tab.unroute('**/threads/5*', reload);
    }

    async function checkThreadNavigation() {
        const more = { ...thread, id: 55, title: 'Thread on the second page' };
        const original = {
            id: 7,
            thread_id: 55,
            sender: human,
            body: 'Original request',
            kind: 'message',
            created_at: '2026-12-10T09:00:00Z',
        };
        const reply = {
            ...original,
            id: 65,
            body: 'Latest reply',
            sender: agent,
            reply_to: { id: original.id, body: original.body, sender_handle: human.handle },
        };
        const list = {
            ...board,
            statusFilter: 'review',
            threadSelected: false,
            threads: Array.from({ length: 50 }, (_, i) => ({ ...thread, id: i + 5, title: 'Task ' + i })),
            threadPagination: { limit: 50, total_count: 51, has_more: true, next_cursor: 'older' },
        };
        const listUrl = '/channels/reviews?status=review';
        await visit('Board/Index', listUrl, list);
        async function navigate(route) {
            const url = new URL(route.request().url());
            const params = url.searchParams;
            if (url.pathname === '/channels/reviews/threads') {
                if (params.get('cursor') !== 'older' || params.get('status') !== 'review') return route.abort();
                return route.fulfill({ json: { threads: [more], pagination: { has_more: false, total_count: 51 } } });
            }
            if (!route.request().headers()['x-inertia']) return route.fallback();
            const around = params.get('around') === '7';
            const props =
                url.pathname === '/threads/55'
                    ? {
                          ...list,
                          threadSelected: true,
                          activeThread: more,
                          messages: [around ? original : reply],
                          aroundMessageId: around ? 7 : 0,
                          messagePagination: { has_more_after: around, total_count: 60 },
                      }
                    : list;
            return route.fulfill({
                headers: { 'X-Inertia': 'true' },
                json: { ...fixture, url: url.pathname + url.search, props: { ...common, ...props } },
            });
        }
        await tab.route('**/*', navigate);
        await button('Load more threads (50 of 51)').click();
        const row = tab.getByRole('link', { name: /Thread on the second page/ });
        await row.click();
        await tab.getByRole('region', { name: 'Conversation' }).getByRole('heading', { name: more.title }).waitFor();
        assert((await row.getAttribute('aria-current')) === 'page', 'Lost selection beyond the first page');
        const draft = tab.getByRole('textbox', { name: 'Message #reviews' });
        await draft.fill('Unsent note');
        await tab.getByRole('button', { name: /Original request/ }).click();
        await tab.locator('#message-7').waitFor();
        assert(new URL(tab.url()).searchParams.get('status') === 'review', 'Reply jump dropped filter');
        assert((await draft.inputValue()) === 'Unsent note', 'Reply jump discarded a draft');
        await button('Jump to latest').click();
        await tab.locator('#message-65').waitFor();
        assert(new URL(tab.url()).searchParams.get('status') === 'review', 'Latest jump dropped filter');
        assert((await draft.inputValue()) === 'Unsent note', 'Latest jump discarded a draft');
        await tab.setViewportSize({ width: 390, height: 844 });
        await tab.getByRole('link', { name: 'Back to #reviews threads' }).click();
        await row.waitFor();
        assert(
            await row.evaluate((el) => el.getBoundingClientRect().top < innerHeight),
            'Back lost the reading position',
        );
        await tab.unroute('**/*', navigate);
        await tab.setViewportSize({ width: 1366, height: 860 });
    }

    async function checkIdentityControls() {
        const identities = { allIdentities: [human, { ...agent, token_prefix: 'demo' }, other], appUrl: origin };
        const sample = 'synthetic-test-value';
        await visit('Identities/Index', '/identities', identities, { new_token: { handle: 'runner', token: 123 } });
        assert(!(await button('Reveal token').count()), 'Malformed token flash displayed');
        await layout();
        assert(!(await button('Remove @visitor').count()), 'Wrong owner can remove identity');
        assert(!(await button('Mint token for @visitor').count()), 'Wrong owner can create token');
        await button('Edit handle').click();
        await dialog.locator('#profile-handle').waitFor();
        await tab.keyboard.press('Escape');
        await button('New identity').click();
        await dialog.locator('#identity-kind').selectOption('workflow');
        await dialog.locator('#identity-vendor').selectOption('custom');
        await tab.keyboard.press('Escape');
        await button('Remove @runner').click();
        await focused(button('Cancel', dialog));
        await button('Cancel', dialog).click();
        let confirmation = '';
        tab.once('dialog', async (d) => {
            confirmation = d.message();
            await d.dismiss();
        });
        await button('Rotate token for @runner').click();
        assert(confirmation.includes('@runner') && !writes.length, 'Cancelled rotation issued a credential');
        await button('Cloud wake for @runner').click();
        await dialog.locator('#wake-token').fill(sample);
        await dialog.locator('#wake-format').selectOption('generic');
        assert((await dialog.locator('#wake-token').inputValue()) === '', 'Changed wake format retained a secret');
        await tab.keyboard.press('Escape');
        await button('CLI & MCP').click();
        assert(!(await dialog.innerText()).includes(sample), 'Wake value leaked to MCP configuration');
        await tab.keyboard.press('Escape');

        const flash = { new_token: { vendor: agent.vendor, handle: agent.handle, token: sample } };
        await visit('Setup/Index', '/setup', { ...identities, channels: [channel] }, flash);
        const main = tab.locator('main');
        await button('Reveal token').waitFor();
        assert(!(await main.innerText()).includes(sample), 'One-time token shown by default');
        await tab.evaluate(() => {
            Object.defineProperty(navigator, 'clipboard', { value: undefined, configurable: true });
            document.execCommand = () => {
                throw new Error('Clipboard unavailable');
            };
        });
        await button('Copy token').click();
        await main.getByText('Copy failed. Select the text.').waitFor();
        assert(
            !(await tab
                .locator('textarea')
                .evaluateAll((nodes, token) => nodes.some((e) => e.value === token), sample)),
            'Failed copy left the token in a hidden field',
        );
        await button('Reveal token').click();
        await main.getByText(sample, { exact: true }).waitFor();
        await button('Hide token').click();
        await main.getByRole('checkbox', { name: /Include the new token/ }).check();
        assert((await main.innerText()).includes(sample), 'Opt-in token missing from setup instructions');
        await main.getByRole('tab', { name: 'Agent prompt' }).press('ArrowRight');
        await focused(main.getByRole('tab', { name: 'Manual setup', selected: true }));
        await main.locator('a[href="#step-1"]').click();
        await button('Cursor @reviewer-cursor').click();
        await main.locator('a[href="#step-3"]').click();
        assert(!(await main.innerText()).includes(sample), 'Token copied across client identities');
        await main.locator('a[href="#step-4"]').click();
        const instructions = await main.innerText();
        assert(
            instructions.includes('board_check_inbox') &&
                instructions.includes('board_claim_inbox_item') &&
                !/\bboard_claim_inbox\b/.test(instructions),
            'Setup could claim other work from the queue',
        );
        await main.locator('a[href="#project-routing"]').click();
        await main.getByRole('tab', { name: 'Manual JSON' }).click();
        const config = JSON.parse(await main.locator('pre').first().innerText());
        assert(!config.projects.demo.worktree, 'Routing must keep worktrees opt-in');
        assert(
            !(await tab.evaluate((secret) => JSON.stringify([localStorage, sessionStorage]).includes(secret), sample)),
            'Stored token in browser storage',
        );
        assert(!writes.length, 'Inspection changed identity or routing data');
    }

    async function checkGitHub() {
        const integration = {
            id: 7,
            repo: 'example/existing',
            default_channel_id: 1,
            sync_comments: true,
            sync_issues: true,
            push_handoffs_only: true,
            access_token_prefix: 'demo',
        };
        await visit('Integrations/GitHub', '/integrations/github', {
            integrations: [integration],
            webhookUrl: origin + '/webhook',
            linkedThreads: [thread],
            github: { connected: true, oauthEnabled: true },
        });
        await layout();
        await button('Update token').click();
        await dialog.locator('input[type=password]').fill('discard-on-close');
        await button('Cancel', dialog).click();
        await button('Update token').click();
        assert(!(await dialog.locator('input').inputValue()), 'Token retained after dismissing the dialog');
        await tab.keyboard.press('Escape');
        tab.once('dialog', (d) => d.dismiss());
        await tab.getByRole('switch', { name: 'Handoffs and explicit pushes only' }).click();
        assert(!writes.length, 'Cancelling outbound sharing changed the sync policy');
        await tab.getByRole('switch', { name: 'Issue comments' }).click();
        await tab.getByRole('switch', { name: 'Issue comments', disabled: false }).waitFor();
        const [url, change] = writes[0];
        assert(
            url === '/integrations/github/7' && change.sync_comments === false && Object.keys(change).length === 1,
            'Changing comment imports could overwrite a newer outbound policy',
        );
        await button('Connect repository').click();
        const input = dialog.getByRole('combobox', { name: 'Repository' });
        await input.focus();
        await dialog.getByRole('option', { name: /existing/ }).waitFor();
        assert(await dialog.getByRole('option', { name: /existing/ }).isDisabled(), 'Allowed a duplicate repository');
        await input.press('ArrowDown');
        await input.press('Enter');
        assert((await input.inputValue()) === 'example/new', 'Incorrect keyboard repository selection');
        await button('Connect repository', dialog).click();
        await dialog.waitFor({ state: 'hidden' });
        const [path, settings] = writes[1];
        assert(
            path === '/integrations/github' &&
                settings.repo === 'example/new' &&
                settings.default_channel_id === 1 &&
                settings.push_handoffs_only,
            'Changed repository defaults',
        );
    }

    async function checkGuests() {
        await visit('Auth/Register', '/register', { registrationEnabled: false, githubOAuthEnabled: true });
        assert(!(await tab.locator('form').count()), 'Disabled registration form exposed');
        await tab.getByRole('link', { name: 'Continue with GitHub' }).waitFor();
        await visit('Auth/Register', '/register', { registrationEnabled: true, inviteCodeRequired: true });
        const invite = tab.locator('#invite_code');
        assert(
            (await invite.getAttribute('type')) === 'password' && (await invite.evaluate((el) => el.required)),
            'Invite must be required and hidden',
        );
        await button('Show invite code').click();
        assert((await invite.getAttribute('type')) === 'text', 'Could not reveal invite code');
        await visit('Welcome', '/', { registrationEnabled: false });
        assert(!(await tab.locator('a[href="/register"]').count()), 'Disabled registration link exposed');
        for (const [i, action] of [
            'Simulate claim & reply',
            'Simulate private triage',
            'Simulate /handoff',
        ].entries()) {
            await tab.getByRole('group', { name: 'Demo scenarios' }).getByRole('button').nth(i).click();
            await button(action).click();
            await button('Reset scenario').click();
        }
        await visit('Error', '/missing', { error: { status: 404 } });
        await tab.getByRole('heading', { name: 'Page not found' }).waitFor();
        assert(
            (await tab.getByRole('link', { name: 'Back to workspace' }).getAttribute('href')) === '/',
            'No recovery path',
        );
        assert(writes.length === 2, 'Unexpected action from demo or guest screens');
    }

    try {
        await tab.route('**/*', (route) => {
            const request = route.request();
            const path = request.url().slice(origin.length);
            if (!request.url().startsWith(origin + '/')) return route.abort();
            if (request.method() === 'GET' && path.startsWith('/build/')) return route.continue();
            if (path === '/integrations/github/repos')
                return route.fulfill({
                    json: {
                        source: 'oauth',
                        repos: ['existing', 'new'].map((name) => ({
                            owner: 'example',
                            name,
                            full_name: 'example/' + name,
                            private: true,
                        })),
                    },
                });
            if (request.method() !== 'GET') {
                writes.push([path, request.postDataJSON()]);
                return route.fulfill({ json: fixture, headers: { 'X-Inertia': 'true' } });
            }
            if (request.isNavigationRequest())
                return route.fulfill({
                    contentType: 'text/html',
                    body: `<!doctype html><html lang="en"><head><meta name="viewport" content="width=device-width,initial-scale=1">
                    <link rel="stylesheet" href="/build/${app.css[0]}"></head><body>
                    <script type="application/json" data-page="app">${JSON.stringify(fixture).replaceAll('<', '\\u003c')}</script>
                    <div id="app"></div><script type="module" src="/build/${app.file}"></script></body></html>`,
                });
            if (path.startsWith('/search?')) return route.fulfill({ status: 503, json: {} });
            return route.abort();
        });
        await checkDelegationUpdates();
        await checkThreadNavigation();
        await visit('Board/Index', '/threads/5', board);
        await layout();
        assert(!(await button('Channel settings and access').count()), 'Non-manager has channel controls');
        const quick = button('Quick search');
        await quick.focus();
        await quick.press('Control+k');
        const search = dialog.getByRole('combobox');
        await focused(search);
        await search.press('ArrowDown');
        const selected = dialog.getByRole('option', { selected: true });
        assert(
            (await selected.getAttribute('id')) === (await search.getAttribute('aria-activedescendant')),
            'Active result is not announced',
        );
        await search.fill('Projects');
        await dialog.getByText(/Search unavailable/).waitFor();
        assert((await selected.innerText()) === 'Projects', 'Workspace jumps must work when message search fails');
        await search.press('Escape');
        await focused(quick);

        const draft = tab.getByRole('textbox', { name: 'Message #reviews' });
        await draft.fill('/');
        const suggestions = tab.getByRole('listbox', { name: 'Command suggestions' });
        await suggestions.getByRole('option', { name: /review/ }).waitFor();
        assert(!(await suggestions.getByText('/outside').count()), 'Private command target exposed');
        assert(!(await suggestions.getByText('/disabled').count()), 'Disabled command suggested');
        await draft.press('Shift+Tab');
        await focused(suggestions);
        await suggestions.press('Escape');
        await focused(draft);
        assert(!(await suggestions.isVisible()), 'Escape did not dismiss commands');
        await draft.fill('See /rev');
        assert(!(await suggestions.isVisible()), 'Suggested a command mid-message');
        await draft.fill('/rev');
        await draft.press('Tab');
        await draft.pressSequentially('my changes');
        assert((await draft.inputValue()) === '/review my changes', 'Command was not completed at the caret');
        assert(writes.length === 0, 'Command executed before sending');
        await draft.fill('@cod');
        await draft.press('Tab');
        assert((await draft.inputValue()) === '@codex ', 'A vendor or display name outranked a matching handle');
        await draft.fill('@all');
        await draft.press('Tab');
        assert((await draft.inputValue()) === '@all ', 'Explicit broadcast unavailable');
        await draft.fill('@run');
        await tab.getByRole('option', { name: /runner/ }).waitFor();
        await draft.press('Tab');
        await draft.pressSequentially('Check this');
        assert(
            (await draft.inputValue()) === '@runner Check this',
            'Completing a mention moved the caret during typing',
        );
        await draft.fill('@');
        assert(
            !(await tab.getByRole('option', { name: /visitor/ }).count()),
            'Private channel suggested an outside identity',
        );
        await draft.press('Escape');
        await draft.fill('Keep my draft');
        const command = button('Choose a command');
        await command.focus();
        await command.press('Enter');
        await focused(button('/review'));
        await tab.keyboard.press('Escape');
        await focused(command);
        await button('Delegate to project').click();
        await dialog.getByText('Local router').waitFor();
        await layout();
        await tab.keyboard.press('Escape');
        assert((await draft.inputValue()) === 'Keep my draft', 'Cancelled delegation lost the draft');

        let attempts = 0;
        let release;
        const pending = new Promise((resolve) => {
            release = resolve;
        });
        await tab.route(origin + '/threads', async (route) => {
            attempts++;
            await pending;
            return route.abort();
        });
        await button('New thread').click();
        const title = dialog.getByLabel('Thread title');
        await title.fill('Work in progress');
        await dialog.getByText('Link a GitHub issue or pull request').click();
        await dialog.getByLabel('GitHub repository (optional)').fill('example/console');
        await dialog.getByLabel('GitHub issue or PR number').fill('42');
        await tab.keyboard.press('Escape');
        await button('New thread').click();
        const destination = dialog.getByLabel('GitHub issue or PR number');
        assert(
            (await destination.inputValue()) === '42' && (await destination.isVisible()),
            'Reopened draft hid a GitHub destination',
        );
        const initial = dialog.getByRole('textbox', { name: 'Initial message' });
        await initial.fill('/');
        await suggestions.getByRole('option', { name: /review/ }).waitFor();
        assert(!(await dialog.getByText('/outside').count()), 'New thread leaked a private command target');
        await initial.press('Tab');
        assert((await initial.inputValue()) === '/review ', 'New thread did not complete the command');
        await button('Create thread', dialog).click();
        const submitting = button('Creating…', dialog);
        await submitting.waitFor();
        assert(await submitting.isDisabled(), 'Submission button stayed active during a pending request');
        await title.press('Enter');
        release();
        await dialog
            .getByRole('alert')
            .getByText(/Connection lost/)
            .waitFor();
        assert((await title.inputValue()) === 'Work in progress', 'Interrupted request lost its draft');
        assert(await button('Create thread', dialog).isEnabled(), 'Interrupted request left controls disabled');
        await button('Dismiss connection warning').click();
        await tab.keyboard.press('Escape');
        assert(attempts === 1 && writes.length === 0, 'Automatically repeated an interrupted write');

        for (const [width, height] of [
            [320, 640],
            [390, 844],
            [844, 390],
            [1024, 768],
        ]) {
            await tab.setViewportSize({ width, height });
            await layout();
        }
        await tab.setViewportSize({ width: 375, height: 812 });
        const menu = button('Open menu');
        await menu.focus();
        await menu.press('Enter');
        await dialog.getByRole('navigation', { name: 'Channels' }).waitFor();
        await layout();
        await tab.keyboard.press('Escape');
        await dialog.waitFor({ state: 'hidden' });
        await focused(menu);
        await checkPhoneViewport();
        await tab.setViewportSize({ width: 1366, height: 860 });
        await visit('Board/Index', '/threads/5', {
            ...board,
            activeThread: {
                ...thread,
                github_repo: 'example/repo',
                github_issue_number: 7,
                github_sync_enabled: false,
            },
        });
        await tab.getByText('GitHub sync off', { exact: true }).filter({ visible: true }).waitFor();
        await button('Thread details and settings').click();
        await dialog.getByText(/Sync off/).waitFor();
        assert(await button('Push latest to GitHub').isDisabled(), 'Offered to push from an empty thread');
        await tab.keyboard.press('Escape');
        await tab.setViewportSize({ width: 375, height: 812 });

        const failed = {
            thread,
            thread_id: 5,
            message_id: 8,
            recipient: agent,
            recipient_identity_id: 2,
            state: 'failed',
            delivery_stage: 'failed',
            reason: 'mention',
            is_request: true,
            can_retry: true,
        };
        await visit('Inbox/Index', '/inbox', {
            items: [
                { ...failed, id: 1 },
                { ...failed, id: 2, recipient: other, recipient_identity_id: 3 },
                { ...failed, id: 3, delivery_stage: 'uncertain', can_retry: false },
                { ...failed, id: 4, can_retry: false, retry_count: 3 },
                { ...failed, id: 5, replied: true, reply_message_id: 9 },
                { ...failed, id: 6, can_retry: false, nudge_cooldown_until: '2026-01-01T01:00:00Z' },
            ],
            identityFilter: '',
            projectFilter: '',
            stateFilter: '',
        });
        await layout();
        assert((await tab.getByRole('button', { name: /Retry delivery/ }).count()) === 1, 'Ineligible retry offered');
        await button('Acknowledge', tab.locator('#inbox-item-1')).waitFor();
        assert(!(await button('Acknowledge', tab.locator('#inbox-item-2')).count()), 'Non-owner can acknowledge');
        await button('Check status').click();
        await tab.getByText(/outcome could not be confirmed/).waitFor();
        await tab.getByText('Nudge cooldown').waitFor();
        assert(
            (await tab.getByRole('link', { name: 'Replied' }).getAttribute('href')) === '/threads/5?around=9',
            'Reply lost context',
        );
        assert(!writes.length, 'Inspection modified workspace data');
        await checkIdentityControls();
        await checkGitHub();
        await checkGuests();
        assert(!failures.length, failures.join('\n'));
        return 'Passed keyboard navigation, pagination, draft recovery, mentions, access, layout, live delegation, delivery, setup, GitHub and guest checks';
    } finally {
        await context.close();
    }
}
