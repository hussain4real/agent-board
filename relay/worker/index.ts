import { manual, manualHeader } from './manual.ts';
import { Board, Problem, check, json, readBody, type Env } from './runtime.ts';
import { RevokedDevice, invite, principal, signIn, signOut } from './auth.ts';
import { beginLogin, finishLogin } from './github.ts';
import { cancelSchedule, createSchedule, tick } from './cron.ts';
import { job, manage } from './delivery.ts';
import { ExpiredPairing, approve, confirm, exchange, preview, review, start } from './pairing.ts';
import { isConflict, sync } from './sync.ts';

async function api(b: Board, req: Request) {
    const url = new URL(req.url),
        path = url.pathname;
    check(url.origin === b.env.ORIGIN, 'Unexpected workspace.', 403);
    const name = await b.authorized();
    const origin = req.headers.get('origin');
    const post = req.method === 'POST';
    check(!origin || origin === url.origin, 'Wrong origin.', 403);
    if (post && req.headers.has('cookie') && !req.headers.has('authorization'))
        check(origin === url.origin, 'Expected browser origin.', 403);
    if (path === '/mcp' || (path.startsWith('/api/v1/') && manualHeader.test(req.headers.get('authorization') ?? '')))
        return manual(b, req);
    if (req.method === 'GET' && path === '/api/v1/capabilities')
        return json({
            name,
            workspace: b.env.WORKSPACE,
            version: 1,
            github: Boolean(b.env.GITHUB_CLIENT_ID && b.env.GITHUB_CLIENT_SECRET),
        });
    if (req.method === 'GET' && path === '/api/v1/account') {
        const u = await principal(b, req);
        return json({ name: u.name, handle: u.handle, owner: u.owner, actor: u.actor });
    }
    if (req.method === 'GET' && path === '/api/v1/github/callback') return finishLogin(b, req);
    const pairing = /^\/api\/v1\/setup-sessions\/([\w-]{43})(\/approval)?$/.exec(path);
    if (req.method === 'GET' && pairing && !pairing[2]) return review(b, await principal(b, req), pairing[1]);
    check(post, 'Endpoint unavailable.', 404);
    const body = await readBody(req);
    if (path === '/api/v1/setup-sessions') return start(b, req, body);
    if (pairing && pairing[2]) return approve(b, await principal(b, req), pairing[1], body);
    if (path === '/api/v1/setup-exchanges') return exchange(b, req, body);
    if (path === '/api/v1/setup-preview') return preview(b, req, body);
    if (path === '/api/v1/setup-confirmations') return confirm(b, req, body);
    if (['/api/v1/login', '/api/v1/github', '/api/v1/invitations'].includes(path))
        check(origin === url.origin, 'Browser required.', 403);
    if (path === '/api/v1/github') return beginLogin(b, req, body);
    if (path === '/api/v1/login') return signIn(b, req, body);
    if (path === '/api/v1/invitations') return invite(b, req, body);
    if (path === '/api/v1/logout') return signOut(b, await principal(b, req));
    if (path === '/api/v1/sync') return sync(b, await principal(b, req, true), body);
    if (path === '/api/v1/schedules') return createSchedule(b, await principal(b, req), body);
    const cancel = /^\/api\/v1\/schedules\/(\d+)\/cancel$/.exec(path);
    if (cancel) return cancelSchedule(b, await principal(b, req), Number(cancel[1]));
    const work = /^\/api\/v1\/jobs\/(\d+)\/([a-z]+)$/.exec(path);
    if (work) return job(b, req, Number(work[1]), work[2], body);
    const grant = /^\/api\/v1\/grants\/(\d+)\/(pause|resume|revoke)$/.exec(path);
    if (grant) return manage(b, await principal(b, req, true), Number(grant[1]), grant[2]);
    throw new Problem(404, 'Endpoint unavailable.');
}
export async function handle(req: Request, b: Board) {
    try {
        return await api(b, req);
    } catch (e) {
        if (e instanceof Problem) {
            if (e instanceof ExpiredPairing)
                return json({ error: e.message, code: 'setup_expired', workspace: b.env.WORKSPACE, ref: e.ref }, 410);
            if (e instanceof RevokedDevice)
                return json(
                    { error: e.message, code: 'device_revoked', workspace: b.env.WORKSPACE, device_id: e.device },
                    401,
                );
            return json({ error: e.message }, e.status);
        }
        if (isConflict(e)) return json({ error: 'The request changed. Refresh to review it.' }, 409);
        if (e instanceof RangeError) return json({ error: 'Check the schedule and time zone.' }, 400);
        if (b.env.METRICS === 'on') console.error(JSON.stringify({ kind: 'relay_unavailable' }));
        return json({ error: 'Sync paused. Pending changes are saved on this device.' }, 503, { 'Retry-After': '60' });
    } finally {
        b.log('request');
    }
}
export default {
    fetch(req: Request, env: Env) {
        return handle(req, new Board(env));
    },
    async scheduled(event: { scheduledTime: number }, env: Env) {
        const board = new Board(env, event.scheduledTime);
        try {
            await tick(board);
        } finally {
            board.log('cron');
        }
    },
};
