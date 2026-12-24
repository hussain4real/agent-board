import { limit, sessionCookie } from './auth.ts';
import { Board, check, hash, json, list, object, opaque, secret, string, type Body } from './runtime.ts';

const cookie = '__Host-board-login';
const callback = '/api/v1/github/callback';
const stateCookie = (state: string) =>
    `${cookie}=${state}; Path=/; Secure; HttpOnly; SameSite=Lax; Max-Age=${state ? 600 : 0}`;
export async function beginLogin(b: Board, req: Request, body: Body) {
    await limit(b, req, 'login', 10);
    check(b.env.GITHUB_CLIENT_ID && b.env.GITHUB_CLIENT_SECRET, 'GitHub sign-in is unavailable.', 503);
    const ref = body.ref ? opaque(body.ref) : body.connect === true ? 'connect' : null;
    const state = secret(),
        verifier = secret(),
        browser = secret();
    await b.batch([
        b.sql(
            'INSERT INTO oauth(digest,verifier,expires_at,ref) VALUES(?,?,?,?)',
            await hash(state + '/' + browser),
            verifier,
            b.now + 600000,
            ref,
        ),
    ]);
    const url = new URL('https://github.com/login/oauth/authorize');
    url.search = new URLSearchParams({
        client_id: b.env.GITHUB_CLIENT_ID,
        redirect_uri: b.env.ORIGIN + callback,
        scope: 'user:email',
        state,
        code_challenge: await hash(verifier),
        code_challenge_method: 'S256',
    }).toString();
    return json({ url: url.href }, 200, { 'Set-Cookie': stateCookie(browser) });
}

export async function finishLogin(b: Board, req: Request, provider: typeof fetch = fetch) {
    const { GITHUB_CLIENT_ID: clientId, GITHUB_CLIENT_SECRET: clientSecret, ORIGIN: origin } = b.env;
    check(clientId && clientSecret, 'GitHub sign-in is unavailable.', 503);
    const url = new URL(req.url);
    const state = opaque(url.searchParams.get('state'));
    const binding = req.headers
        .get('cookie')
        ?.split(/;\s*/)
        .find((c) => c.startsWith(cookie + '='))
        ?.slice(cookie.length + 1);
    check(binding, 'Return to the same browser to sign in.', 403);
    const [used] = await b.batch([
        b.sql(
            'DELETE FROM oauth WHERE digest=? AND expires_at>? RETURNING verifier,ref',
            await hash(state + '/' + binding),
            b.now,
        ),
    ]);
    const flow = used.results[0];
    check(flow, 'Sign-in expired. Try again.', 403);
    const location = flow.ref === 'connect' ? '/connect' : flow.ref ? '/setup/' + opaque(flow.ref) : '/';
    const redirect = (ok: boolean, token = '') => {
        const headers = new Headers({
            Location: location + (ok ? '' : '?login=failed'),
            'Cache-Control': 'no-store',
            'Referrer-Policy': 'no-referrer',
        });
        headers.append('Set-Cookie', stateCookie(''));
        if (token) headers.append('Set-Cookie', sessionCookie(token, 7 * 86400));
        return new Response(null, { status: 303, headers });
    };
    if (!url.searchParams.has('code')) return redirect(false);
    const response = await provider('https://github.com/login/oauth/access_token', {
        method: 'POST',
        redirect: 'error',
        headers: { Accept: 'application/json' },
        body: new URLSearchParams({
            client_id: clientId,
            client_secret: clientSecret,
            code: string(url.searchParams.get('code'), 256),
            redirect_uri: origin + callback,
            code_verifier: String(flow.verifier),
        }),
    });
    if (!response.ok) return redirect(false);
    const access = object(await response.json()).access_token;
    if (typeof access !== 'string' || !access) return redirect(false);
    const options = {
        headers: {
            Accept: 'application/vnd.github+json',
            Authorization: 'Bearer ' + access,
            'User-Agent': 'agent-board',
        },
        redirect: 'error',
    } as const;
    const me = await provider('https://api.github.com/user', options);
    if (!me.ok) return redirect(false);
    const id = object(await me.json()).id;
    if (!Number.isSafeInteger(id) || Number(id) <= 0) return redirect(false);
    let owner = await b.first<{ id: number }>('SELECT id FROM users WHERE github_id=? AND active=1', String(id));
    if (!owner) {
        const res = await provider('https://api.github.com/user/emails', options);
        if (!res.ok) return redirect(false);
        const primary = list(await res.json(), 100)
            .map(object)
            .find((e) => e.primary === true && e.verified === true);
        if (!primary) return redirect(false);
        const [bound] = await b.batch([
            b.sql(
                `UPDATE users SET github_id=? WHERE active=1 AND github_id IS NULL AND email=? RETURNING id`,
                String(id),
                string(primary.email, 254),
            ),
        ]);
        if (!bound.results.length) return redirect(false);
        owner = { id: Number(bound.results[0].id) };
    }
    const token = secret();
    await b.batch([
        b.sql(
            `INSERT INTO sessions(digest,owner,expires_at)
        SELECT ?,id,? FROM users WHERE id=? AND github_id=? AND active=1`,
            await hash(token),
            b.now + 7 * 86400000,
            owner.id,
            String(id),
        ),
        b.assert('changes()=1'),
    ]);
    return redirect(true, token);
}
