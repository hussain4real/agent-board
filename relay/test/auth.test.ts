import assert from 'node:assert/strict';
import { test } from 'node:test';
import { issuePilotSignIn } from '../rehearsal/pilot.ts';
import { beginLogin, finishLogin } from '../worker/github.ts';
import { Board, hash, Problem, secret } from '../worker/runtime.ts';
import { fixture, start } from './local.ts';

async function loginFixture() {
    const f = await fixture();
    const origin = f.env.ORIGIN;
    const board = new Board({ ...f.env, GITHUB_CLIENT_ID: 'fixture', GITHUB_CLIENT_SECRET: secret() }, start);
    async function begin(body: Record<string, unknown>) {
        const response = await beginLogin(
            board,
            new Request(origin + '/api/v1/github', { method: 'POST', headers: { origin } }),
            body,
        );
        const target = new URL((await response.json()).url);
        assert.equal(target.origin, 'https://github.com');
        assert.equal(target.searchParams.get('code_challenge_method'), 'S256');
        const callback = new URL(target.searchParams.get('redirect_uri')!);
        assert.equal(callback.href, origin + '/api/v1/github/callback');
        callback.searchParams.set('state', target.searchParams.get('state')!);
        callback.searchParams.set('code', 'fixture');
        const cookie = response.headers.get('set-cookie')!.split(';')[0];
        const request = (binding = cookie) => new Request(callback, { headers: { cookie: binding } });
        const session = secret();
        let exchanged = 0,
            lookups = 0;
        function provider(verified: boolean, id = 45, email = 'E@example.invalid'): typeof fetch {
            return async (url, opts) => {
                assert.equal(opts?.redirect, 'error');
                if (url === 'https://github.com/login/oauth/access_token') {
                    assert.equal(opts?.method, 'POST');
                    const form = opts?.body as URLSearchParams;
                    assert.equal(await hash(form.get('code_verifier')!), target.searchParams.get('code_challenge'));
                    exchanged++;
                    return Response.json({ access_token: session });
                }
                assert.equal(new Headers(opts?.headers).get('authorization'), 'Bearer ' + session);
                if (url === 'https://api.github.com/user') return Response.json({ id });
                assert.equal(url, 'https://api.github.com/user/emails');
                lookups++;
                return Response.json([
                    { primary: true, verified, email },
                    { primary: false, verified: true, email: 'e@example.invalid' },
                ]);
            };
        }
        return { request, provider, exchanged: () => exchanged, lookups: () => lookups };
    }
    return { ...f, board, begin };
}

const forbidden = (err: unknown) => err instanceof Problem && err.status === 403;

void test('GitHub returns to the originating approval once, with a browser-bound proof and verified email', async (t) => {
    const { board, begin, sql, request } = await loginFixture();
    t.after(() => sql.close());
    const ref = secret();
    const flow = await begin({ ref });
    await assert.rejects(
        finishLogin(board, flow.request('__Host-board-login=' + secret()), flow.provider(true)),
        forbidden,
    );
    assert.equal(flow.exchanged(), 0);
    const response = await finishLogin(board, flow.request(), flow.provider(true));
    assert.equal(response.status, 303);
    assert.equal(response.headers.get('location'), '/setup/' + ref);
    assert.equal(flow.exchanged(), 1);
    const session = response.headers.getSetCookie().find((value) => value.startsWith('__Host-board='))!;
    assert.match(session, /Secure; HttpOnly; SameSite=Lax/);
    const user = await request(null, 'account', undefined, { cookie: session.split(';')[0] });
    assert.equal((await user.json()).owner, 2);
    await assert.rejects(finishLogin(board, flow.request(), flow.provider(true)), forbidden);
    assert.equal(flow.exchanged(), 1);
    const connected = await begin({ connect: true });
    const next = await finishLogin(board, connected.request(), connected.provider(false));
    assert.equal(next.headers.get('location'), '/connect');
    assert.equal(connected.lookups(), 0);
    const collision = await begin({});
    const changed = await finishLogin(board, collision.request(), collision.provider(true, 46));
    assert.equal(changed.headers.get('location'), '/?login=failed');
    assert.equal(sql.prepare('SELECT github_id FROM users WHERE id=2').get()?.github_id, '45');
});

void test('unverified, unknown, disabled and expired sign-ins create no sessions', async (t) => {
    const { begin, board, sql } = await loginFixture();
    t.after(() => sql.close());
    sql.exec('UPDATE users SET active=0 WHERE id=1');
    for (const [verified, email] of [
        [false, 'e@example.invalid'],
        [true, 'user@example.invalid'],
        [true, 'a@example.invalid'],
    ] as const) {
        const flow = await begin({ return_to: 'https://other.invalid/' });
        const result = await finishLogin(board, flow.request(), flow.provider(verified, 45, email));
        assert.equal(result.headers.get('location'), '/?login=failed');
        assert.equal(result.headers.getSetCookie().length, 1);
    }
    const expired = await begin({});
    await assert.rejects(
        finishLogin(new Board(board.env, start + 600001), expired.request(), expired.provider(true)),
        forbidden,
    );
    assert.equal(expired.exchanged(), 0);
    assert.equal(sql.prepare('SELECT count(*) AS n FROM sessions').get()?.n, 2);
    assert.equal(sql.prepare('SELECT count(*) AS n FROM users WHERE github_id IS NOT NULL').get()?.n, 0);
});
void test('pilot sign-in codes are single use, generation scoped and limited to existing active members', async (t) => {
    const { db, sql, request, env, clock } = await fixture();
    t.after(() => sql.close());
    const issue = (name = 'a@example.invalid', generation = 1) => issuePilotSignIn(db, generation, name, clock.now);
    const login = (code: string) => request(null, 'login', { code }, { origin: env.ORIGIN });
    await assert.rejects(issue('other@example.invalid'));
    await assert.rejects(issue('a@example.invalid', 2));
    const superseded = await issue();
    const current = await issue('A@example.invalid');
    assert.equal((await login(superseded)).status, 409);
    assert.equal((await login(current)).status, 200);
    assert.equal((await login(current)).status, 409);
    const expired = await issue();
    clock.now += 600000;
    assert.equal((await login(expired)).status, 409);
    sql.exec('UPDATE users SET active=0 WHERE id=1');
    await assert.rejects(issue());
    sql.exec("UPDATE workspace SET authority='fenced',generation=2");
    await assert.rejects(issue('e@example.invalid', 2));
});
