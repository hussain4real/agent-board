import { Board, Problem, check, hash, json, opaque, secret, string, type Body } from './runtime.ts';

const sessionName = '__Host-board';
const day = 86_400_000;
export const browserCookie = (req: Request) =>
    req.headers
        .get('cookie')
        ?.split(/;\s*/)
        .find((s) => s.startsWith(sessionName + '='))
        ?.slice(sessionName.length + 1);

export async function limit(b: Board, req: Request, kind: string, max = 20) {
    const window = Math.floor(b.now / 60000);
    const bucket = await hash([kind, req.headers.get('cf-connecting-ip') ?? 'local', window].join('/'));
    const [rate] = await b.batch([
        b.sql(
            `INSERT INTO auth_windows(bucket,count,expires_at) VALUES(?,1,?)
        ON CONFLICT(bucket) DO UPDATE SET count=count+1 WHERE count<? RETURNING count`,
            bucket,
            b.now + 120000,
            max,
        ),
    ]);
    check(rate.results.length, 'Too many attempts. Try again in a minute.', 429);
}
export type Principal = {
    owner: number;
    actor: number;
    device_id: number;
    name: string;
    handle: string;
    digest: string;
};
const validHuman = `SELECT u.id AS owner,i.id AS actor,i.handle,u.name,0 AS device_id,s.digest
 FROM sessions s JOIN users u ON u.id=s.owner JOIN identities i ON i.owner=u.id
 WHERE s.digest=? AND s.expires_at>? AND u.active=1 AND i.vendor='human' AND i.archived=0`;
const validDevice = `SELECT u.id AS owner,i.id AS actor,i.handle,u.name,d.id AS device_id,d.digest
 FROM devices d JOIN users u ON u.id=d.owner JOIN identities i ON i.owner=u.id
 WHERE d.digest=? AND d.revoked_at IS NULL AND u.active=1 AND i.vendor='human' AND i.archived=0
 AND EXISTS (SELECT 1 FROM grants g WHERE g.device_id=d.id AND g.revoked_at IS NULL)`;
export function guardUser(b: Board, user: Principal) {
    const args = user.device_id ? [user.digest] : [user.digest, b.now];
    return b.assert(
        `EXISTS(SELECT 1 FROM (${user.device_id ? validDevice : validHuman}) WHERE owner=? AND actor=? AND device_id=?)`,
        ...args,
        user.owner,
        user.actor,
        user.device_id,
    );
}
export function bearer(req: Request) {
    const match = /^Bearer ([\w-]{43})$/.exec(req.headers.get('authorization') ?? '');
    check(match, 'Sign in again.', 401);
    return match[1];
}
export class RevokedDevice extends Problem {
    device: number;
    constructor(device: number) {
        super(401, 'This device no longer has access.');
        this.device = device;
    }
}

export async function principal(b: Board, req: Request, allowDevice = false): Promise<Principal> {
    const device = req.headers.has('authorization');
    const token = device ? bearer(req) : browserCookie(req);
    check(token && (!device || allowDevice), 'Sign in to continue.', 401);
    const digest = await hash(token);
    const user = device
        ? await b.first<Principal>(validDevice, digest)
        : await b.first<Principal>(validHuman, digest, b.now);
    // A helper may purge its local cache on explicit revocation. Unknown
    // credentials (including a restored database missing a device) cannot signal this.
    if (!user && device && new URL(req.url).pathname === '/api/v1/sync') {
        const revoked = await b.first<{ id: number }>(
            `SELECT d.id FROM devices d JOIN users u ON u.id=d.owner
            WHERE d.digest=? AND (d.revoked_at IS NOT NULL OR u.active=0
                OR EXISTS (SELECT 1 FROM identities i WHERE i.owner=u.id AND i.vendor='human' AND i.archived=1))`,
            digest,
        );
        if (revoked) throw new RevokedDevice(revoked.id);
    }
    check(user, 'Access expired or revoked.', 401);
    // Another tab may switch accounts after the UI renders. Never apply
    // actions or incremental reads to a different actor in that case.
    const expected = req.headers.get('X-Board-Actor');
    check(expected === null || expected === String(user.actor), 'Your account changed. Reload before continuing.', 401);
    return user;
}
export function sessionCookie(value: string, age: number) {
    return `${sessionName}=${value}; Max-Age=${age}; Path=/; Secure; HttpOnly; SameSite=Lax`;
}
export async function signOut(b: Board, user: Principal) {
    await b.batch([b.sql('DELETE FROM sessions WHERE digest=?', user.digest)]);
    return json({ ok: true }, 200, { 'Set-Cookie': sessionCookie('', 0) });
}

// Single-use, high-entropy invitations are issued out of band. No passwords or
// GitHub access tokens are copied from the existing service.
export async function invite(b: Board, req: Request, body: Body) {
    await limit(b, req, 'invite', 8);
    const code = await hash(opaque(body.code));
    const name = string(body.name, 80),
        handle = string(body.handle, 40).toLowerCase();
    check(/^[a-z0-9][a-z0-9_-]*$/.test(handle), 'Use letters, numbers, hyphens or underscores.');
    const token = secret();
    await b.batch([
        b.sql(
            'UPDATE invitations SET used_at=? WHERE digest=? AND expires_at>? AND used_at IS NULL',
            b.now,
            code,
            b.now,
        ),
        b.assert('changes()=1'),
        b.sql(`INSERT INTO users(email,name) SELECT email,? FROM invitations WHERE digest=?`, name, code),
        b.sql(
            `INSERT INTO identities(owner,name,handle,vendor) SELECT id,name,?,'human' FROM users
            WHERE email=(SELECT email FROM invitations WHERE digest=?)`,
            handle,
            code,
        ),
        b.sql(
            `INSERT INTO channels(name,slug,private,personal) SELECT 'Private','private-'||id,1,id FROM users
            WHERE email=(SELECT email FROM invitations WHERE digest=?)`,
            code,
        ),
        b.sql(
            `INSERT INTO sessions(digest,owner,expires_at) SELECT ?,id,? FROM users
            WHERE email=(SELECT email FROM invitations WHERE digest=?)`,
            await hash(token),
            b.now + 7 * day,
            code,
        ),
    ]);
    return json({ ok: true }, 201, { 'Set-Cookie': sessionCookie(token, 7 * 86400) });
}

export async function signIn(b: Board, req: Request, body: Body) {
    await limit(b, req, 'invite', 8);
    const code = await hash(opaque(body.code));
    const token = secret();
    await b.batch([
        b.sql(
            'UPDATE invitations SET used_at=? WHERE digest=? AND expires_at>? AND used_at IS NULL',
            b.now,
            code,
            b.now,
        ),
        b.assert('changes()=1'),
        b.sql(
            `INSERT INTO sessions(digest,owner,expires_at) SELECT ?,id,? FROM users
            WHERE email=(SELECT email FROM invitations WHERE digest=?) AND active=1`,
            await hash(token),
            b.now + 7 * day,
            code,
        ),
        b.assert('changes()=1'),
    ]);
    return json({ ok: true }, 200, { 'Set-Cookie': sessionCookie(token, 7 * 86400) });
}
