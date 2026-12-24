import { guardUser, limit, type Principal } from './auth.ts';
import { routeStatus } from './delivery.ts';
import {
    Board,
    Problem,
    check,
    hash,
    integer,
    json,
    list,
    object,
    opaque,
    secret,
    string,
    type Body,
    type Statement,
} from './runtime.ts';

export class ExpiredPairing extends Problem {
    ref: string;
    constructor(ref: string) {
        super(410, 'Setup expired. Start again from your computer.');
        this.ref = ref;
    }
}

const supported = ['codex', 'claude-code', 'antigravity'];
const validRepo = /^[a-z0-9][a-z0-9-]{0,38}\/[a-z0-9_][a-z0-9._-]{0,99}$/i;
function projectName(value: unknown, optional = false) {
    const name = string(value, 80, optional ? 0 : 1);
    check(!name || /^[\p{L}\p{N}_][\p{L}\p{N} _.-]*$/u.test(name), 'Use a project name without a path.');
    return name;
}
type Pairing = {
    ref: string;
    platform: string;
    device: string;
    repo: string;
    suggested: string;
    vendors: string;
    port: number;
    display_code: string;
    state: string;
    owner: number | null;
    project_id: number;
    approved_at: number;
    exchanged_at: number;
    confirmed_at: number;
    startup: number;
    device_id: number;
    expires_at: number;
    denied_at: number;
};
async function pairing(b: Board, ref: string, u?: Principal, recoverConfirmed = false) {
    const p = await b.first<Pairing>(
        `SELECT ref,platform,device,repo,suggested,vendors,port,display_code,state,
        owner,project_id,approved_at,exchanged_at,confirmed_at,startup,device_id,expires_at,denied_at
        FROM pairings WHERE ref=?`,
        opaque(ref),
    );
    // Cleanup only removes unconfirmed sessions. A committed confirmation
    // remains recoverable even when its original approval window has closed.
    if (recoverConfirmed && (!p || p.denied_at || (!p.confirmed_at && p.expires_at <= b.now)))
        throw new ExpiredPairing(ref);
    check(p && (!u || !p.owner || p.owner === u.owner), 'Setup unavailable.', 404);
    check(
        !p.denied_at && (p.expires_at > b.now || ((u || recoverConfirmed) && p.confirmed_at)),
        'Setup expired. Start again from your computer.',
        410,
    );
    return p;
}
export async function start(b: Board, req: Request, body: Body) {
    await limit(b, req, 'start', 12);
    check(body.version === 1, 'Update the Board helper.', 426);
    const platform = string(body.platform),
        device = opaque(body.device);
    check(['darwin', 'linux', 'windows'].includes(platform));
    const vendors = list(body.vendors, 3).map((v) => string(v));
    check(vendors.length && vendors.every((v) => supported.includes(v)) && new Set(vendors).size === vendors.length);
    const repo = string(body.repo ?? '', 140, 0).toLowerCase();
    check(!repo || validRepo.test(repo), 'Invalid repository.');
    const port = integer(body.port, 1024, 65535);
    const ref = secret();
    const match = Array.from(crypto.getRandomValues(new Uint8Array(4)), (n) => n.toString(16).padStart(2, '0'))
        .join('')
        .toUpperCase();
    await b.batch([
        b.sql(
            `INSERT INTO pairings(ref,device,platform,challenge,state,port,display_code,repo,suggested,vendors,expires_at)
        VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
            ref,
            device,
            platform,
            opaque(body.challenge),
            opaque(body.state),
            port,
            match,
            repo,
            projectName(body.project ?? '', true),
            JSON.stringify(vendors),
            b.now + 600000,
        ),
    ]);
    return json({ ref, match, version: 1, workspace: b.env.WORKSPACE }, 201);
}

export async function review(b: Board, u: Principal, ref: string) {
    const p = await pairing(b, ref, u);
    if (p.confirmed_at) {
        const results = await b.batch([
            guardUser(b, u),
            routeStatus(b, u),
            b.sql('SELECT route_id FROM pairing_agents WHERE ref=?', ref),
        ]);
        const ids = results[2].results.map((a) => a.route_id);
        return json({
            ref,
            phase: 'confirmed',
            approved_at: p.approved_at,
            routes: results[1].results.filter((r) => ids.includes(r.id)),
            count: ids.length,
        });
    }
    if (p.approved_at) return json({ ref, phase: 'waiting', approved_at: p.approved_at });
    const data = await b.batch([
        guardUser(b, u),
        b.sql('SELECT id,name,slug,repo FROM projects WHERE archived=0 ORDER BY name'),
        b.sql(
            `SELECT c.id,c.project_id,c.name,c.slug,c.private FROM channels c JOIN access x ON x.channel_id=c.id
            WHERE x.owner=? AND c.project_id IS NOT NULL ORDER BY c.slug`,
            u.owner,
        ),
        b.sql("SELECT id,vendor,handle FROM identities WHERE owner=? AND archived=0 AND vendor<>'human'", u.owner),
        b.sql("SELECT id FROM projects WHERE archived=1 AND repo=? AND repo<>'' LIMIT 1", p.repo),
    ]);
    return json({
        ref,
        phase: 'review',
        device: p.platform,
        repo: p.repo,
        suggested: p.suggested,
        match: p.display_code,
        expires_at: p.expires_at,
        vendors: JSON.parse(p.vendors),
        projects: data[1].results,
        channels: data[2].results,
        identities: data[3].results,
        archived: data[4].results.length > 0,
    });
}
function callback(p: Pairing, code: string, owner: number) {
    return json({ owner, port: p.port, state: p.state, code });
}
export async function approve(b: Board, u: Principal, ref: string, body: Body) {
    const p = await pairing(b, ref, u);
    check(!p.approved_at, 'This setup was already approved.', 409);
    const consent = [
        guardUser(b, u),
        b.assert(
            `EXISTS(SELECT 1 FROM pairings WHERE ref=? AND expires_at>?
            AND denied_at IS NULL AND approved_at IS NULL AND (owner IS NULL OR owner=?))`,
            ref,
            b.now,
            u.owner,
        ),
    ];
    if (body.deny === true) {
        await b.batch([...consent, b.sql('UPDATE pairings SET owner=?,denied_at=? WHERE ref=?', u.owner, b.now, ref)]);
        return callback(p, 'denied', u.owner);
    }
    check(
        body.match === p.display_code && typeof body.startup === 'boolean' && body.consent === true,
        'Confirm the computer code first.',
    );
    const vendors: string[] = JSON.parse(p.vendors);
    const agents = list(body.agents, 3).map((v) => {
        const a = object(v);
        const vendor = string(a.vendor);
        check(vendors.includes(vendor));
        return { vendor, id: integer(a.identity_id ?? 0, 0) };
    });
    check(agents.length && new Set(agents.map((a) => a.vendor)).size === agents.length, 'Choose at least one agent.');
    const project = integer(body.project_id ?? 0, 0);
    const channels = list(body.channels ?? [], 24).map((c) => integer(c));
    check(new Set(channels).size === channels.length);
    const code = secret();
    const sql: Statement[] = [...consent];
    if (!project) {
        const name = projectName(body.name);
        const slug =
            name
                .toLowerCase()
                .replace(/[^a-z0-9]+/g, '-')
                .replace(/^-|-$/g, '') || 'project-' + ref.slice(0, 8).toLowerCase();
        check(!channels.length && typeof body.include_project === 'boolean');
        sql.push(
            b.assert(`NOT EXISTS(SELECT 1 FROM projects WHERE (repo=? AND repo<>'') OR slug=?)`, p.repo, slug),
            b.sql("INSERT INTO projects(slug,name,repo) VALUES(?,?,nullif(?,''))", slug, name, p.repo),
            b.sql('UPDATE pairings SET project_id=(SELECT id FROM projects WHERE slug=?) WHERE ref=?', slug, ref),
            b.sql('INSERT INTO channels(name,slug,project_id) SELECT name,slug,id FROM projects WHERE slug=?', slug),
        );
        if (body.include_project)
            sql.push(b.sql('INSERT INTO pairing_channels SELECT ?,id FROM channels WHERE slug=?', ref, slug));
    } else {
        sql.push(
            b.assert('EXISTS(SELECT 1 FROM projects WHERE id=? AND archived=0)', project),
            b.sql('UPDATE pairings SET project_id=? WHERE ref=?', project, ref),
        );
        for (const channel of channels)
            sql.push(
                b.assert(
                    'EXISTS(SELECT 1 FROM access WHERE channel_id=? AND owner=? AND project_id=?)',
                    channel,
                    u.owner,
                    project,
                ),
                b.sql('INSERT INTO pairing_channels VALUES(?,?)', ref, channel),
            );
    }
    sql.push(
        b.sql(`INSERT INTO pairing_channels SELECT ?,id FROM channels WHERE personal=?`, ref, u.owner),
        b.assert('changes()=1'),
    );
    for (const agent of agents) {
        if (!agent.id) {
            const handle = u.handle + '-' + agent.vendor;
            sql.push(
                b.assert(
                    'NOT EXISTS(SELECT 1 FROM identities WHERE owner=? AND vendor=? AND archived=0)',
                    u.owner,
                    agent.vendor,
                ),
                b.sql(
                    `INSERT INTO identities(owner,name,handle,vendor) VALUES(?,?,?,?)`,
                    u.owner,
                    u.name + ' ' + agent.vendor,
                    handle,
                    agent.vendor,
                ),
            );
        }
        sql.push(
            b.sql(
                `INSERT INTO pairing_agents(ref,identity_id,vendor)
            SELECT ?,id,vendor FROM identities WHERE owner=? AND vendor=? AND archived=0 AND (?=0 OR id=?)`,
                ref,
                u.owner,
                agent.vendor,
                agent.id,
                agent.id,
            ),
            b.assert('changes()=1'),
        );
    }
    sql.push(
        b.sql(
            `UPDATE pairings SET owner=?,selection=?,approved_at=?,code_hash=?,startup=? WHERE ref=?`,
            u.owner,
            JSON.stringify({ agents, channels }),
            b.now,
            await hash(code),
            Number(body.startup),
            ref,
        ),
    );
    await b.batch(sql);
    return callback(p, code, u.owner);
}

export async function exchange(b: Board, req: Request, body: Body) {
    await limit(b, req, 'exchange');
    const ref = opaque(body.ref);
    const p = await pairing(b, ref);
    const proposed = object(body.credentials);
    const key = opaque(proposed.device);
    const proof = opaque(body.proof);
    check(p.owner === integer(body.owner), 'Check the signed-in account.', 409);
    const sql = [
        b.sql(
            `UPDATE pairings SET exchanged_at=?,device_hash=?,device=?,code_hash=NULL
        WHERE ref=? AND device=? AND code_hash=? AND challenge=? AND exchanged_at IS NULL
        AND denied_at IS NULL AND expires_at>? AND approved_at IS NOT NULL`,
            b.now,
            await hash(key),
            await hash('device/' + key),
            ref,
            await hash('device/' + proof),
            await hash(opaque(body.code)),
            await hash(opaque(body.verifier)),
            b.now,
        ),
        b.assert('changes()=1'),
    ];
    const agents = await b.all<{ vendor: string }>('SELECT vendor FROM pairing_agents WHERE ref=?', ref);
    check(agents.length && p.owner, 'Approval required.', 409);
    const keys = new Set([key]);
    for (const { vendor } of agents) {
        const value = opaque(proposed[vendor]);
        check(!keys.has(value));
        keys.add(value);
        sql.push(
            b.sql('UPDATE pairing_agents SET proposed=? WHERE ref=? AND vendor=?', await hash(value), ref, vendor),
        );
    }
    await b.batch(sql);
    return json({ owner: p.owner, workspace: b.env.WORKSPACE, ref });
}
// Resolve existing device grants before changing anything. Local folders
// and credential references never leave the helper.
export async function preview(b: Board, req: Request, body: Body) {
    await limit(b, req, 'preview');
    const ref = opaque(body.ref),
        digest = await hash(opaque(body.device));
    const p = await pairing(b, ref, undefined, true);
    const [session, existing] = await b.batch([
        b.sql(
            'SELECT owner,project_id,confirmed_at FROM pairings WHERE ref=? AND device_hash=? AND exchanged_at IS NOT NULL AND denied_at IS NULL',
            ref,
            digest,
        ),
        b.sql(
            `SELECT a.vendor,a.identity_id,g.id AS grant_id,g.device_id
        FROM pairing_agents a JOIN devices d ON d.device=? AND d.owner=? AND d.digest=?
        JOIN grants g ON g.device_id=d.id AND g.identity_id=a.identity_id
        WHERE a.ref=? AND g.revoked_at IS NULL AND d.revoked_at IS NULL`,
            p.device,
            p.owner,
            digest,
            ref,
        ),
    ]);
    check(session.results.length, 'Exchange required.', 409);
    return json({ ...session.results[0], workspace: b.env.WORKSPACE, existing: existing.results });
}
// Activate only after the helper proves it still holds the staged vault key.
// A lost confirmation response may be read again without minting another grant.
export async function confirm(b: Board, req: Request, body: Body) {
    await limit(b, req, 'confirm');
    const ref = opaque(body.ref);
    const p = await pairing(b, ref, undefined, true);
    const digest = await hash(opaque(body.device));
    check(p.exchanged_at && p.owner, 'Exchange required.', 409);
    const owner = p.owner;
    const agents = await b.all<{ identity_id: number; vendor: string }>(
        'SELECT identity_id,vendor FROM pairing_agents WHERE ref=?',
        ref,
    );
    const device = '(SELECT device_id FROM pairings WHERE ref=?)';
    const sql: Statement[] = [
        b.assert(
            `EXISTS(SELECT 1 FROM pairings p JOIN projects j ON p.project_id=j.id
        JOIN users u ON u.id=p.owner WHERE p.ref=? AND p.device_hash=? AND (p.expires_at>? OR p.confirmed_at IS NOT NULL)
        AND p.denied_at IS NULL AND j.archived=0 AND u.active=1)`,
            ref,
            digest,
            b.now,
        ),
    ];
    if (!p.confirmed_at) {
        const known = object(body.known ?? {});
        sql.push(
            b.sql('UPDATE pairings SET confirmed_at=? WHERE ref=? AND confirmed_at IS NULL', b.now, ref),
            b.assert('changes()=1'),
            b.assert(
                `NOT EXISTS(SELECT 1 FROM pairing_channels c WHERE c.ref=? AND NOT EXISTS (
                SELECT 1 FROM access x WHERE x.owner=? AND x.channel_id=c.channel_id AND (x.personal=x.owner OR x.project_id=?)))`,
                ref,
                owner,
                p.project_id,
            ),
            b.sql(
                `INSERT INTO devices(owner,device,platform,digest) VALUES(?,?,?,?)
                ON CONFLICT(owner,device) DO NOTHING`,
                owner,
                p.device,
                p.platform,
                digest,
            ),
            b.sql(
                `UPDATE pairings SET device_id=(SELECT id FROM devices WHERE owner=? AND device=? AND digest=? AND revoked_at IS NULL)
                WHERE ref=?`,
                owner,
                p.device,
                digest,
                ref,
            ),
            b.assert(`${device} IS NOT NULL`, ref),
            b.sql(
                `INSERT INTO threads(channel_id,project_id,title,welcome_for)
                SELECT id,?,'Welcome to Agent Board',? FROM channels WHERE personal=?
                ON CONFLICT(welcome_for,project_id) DO NOTHING`,
                p.project_id,
                owner,
                owner,
            ),
            b.assert(
                `EXISTS(SELECT 1 FROM threads t JOIN channels c ON c.id=t.channel_id
                WHERE t.welcome_for=? AND c.personal=? AND t.project_id=? AND t.closed=0)`,
                owner,
                owner,
                p.project_id,
            ),
        );
        for (const { identity_id: id, vendor } of agents) {
            const grant = `(SELECT id FROM grants WHERE device_id=${device} AND identity_id=?)`;
            const route = '(SELECT route_id FROM pairing_agents WHERE ref=? AND identity_id=?)';
            if (Object.hasOwn(known, vendor)) {
                const prior = await hash(opaque(known[vendor]));
                sql.push(
                    b.assert(
                        `EXISTS(SELECT 1 FROM grants WHERE device_id=${device} AND identity_id=? AND digest=? AND revoked_at IS NULL)`,
                        ref,
                        id,
                        prior,
                    ),
                    b.sql('UPDATE pairing_agents SET proposed=? WHERE ref=? AND identity_id=?', prior, ref, id),
                );
            }
            sql.push(
                b.assert(
                    'EXISTS(SELECT 1 FROM identities WHERE id=? AND owner=? AND vendor=? AND archived=0)',
                    id,
                    owner,
                    vendor,
                ),
                b.sql(
                    `INSERT INTO grants(device_id,identity_id,digest)
                    SELECT ${device},identity_id,proposed FROM pairing_agents WHERE ref=? AND identity_id=?
                    ON CONFLICT(device_id,identity_id) DO UPDATE SET digest=excluded.digest,
                    reported_at=NULL,state='waiting',paused=0,revoked_at=NULL WHERE grants.revoked_at IS NOT NULL`,
                    ref,
                    ref,
                    id,
                ),
                b.sql(
                    `INSERT INTO routes(grant_id,project_id,thread_id,pairing,approved_at)
                    SELECT ${grant},?,id,?,? FROM threads WHERE welcome_for=? AND project_id=?
                    ON CONFLICT(grant_id,project_id) WHERE revoked_at IS NULL DO NOTHING`,
                    ref,
                    id,
                    p.project_id,
                    ref,
                    p.approved_at,
                    owner,
                    p.project_id,
                ),
                b.sql(
                    `UPDATE pairing_agents SET route_id=(SELECT id FROM routes WHERE grant_id=${grant} AND project_id=? AND revoked_at IS NULL)
                    WHERE ref=? AND identity_id=?`,
                    ref,
                    id,
                    p.project_id,
                    ref,
                    id,
                ),
                b.assert(`${route} IS NOT NULL`, ref, id),
                b.sql(
                    `DELETE FROM allowed WHERE route_id=${route} AND channel_id NOT IN (SELECT channel_id FROM pairing_channels WHERE ref=?)`,
                    ref,
                    id,
                    ref,
                ),
                b.sql(
                    `INSERT INTO allowed(route_id,channel_id,boundary,approved_at)
                    SELECT ${route},channel_id,coalesce((SELECT max(id) FROM deliveries),0),? FROM pairing_channels WHERE ref=?
                    ON CONFLICT(route_id,channel_id) DO NOTHING`,
                    ref,
                    id,
                    b.now,
                    ref,
                ),
            );
        }
    }
    sql.push(
        b.assert(
            `EXISTS(SELECT 1 FROM devices WHERE id=${device} AND digest=? AND owner=? AND revoked_at IS NULL)`,
            ref,
            digest,
            owner,
        ),
        b.assert(
            `NOT EXISTS(SELECT 1 FROM pairing_agents a WHERE a.ref=? AND NOT EXISTS (
            SELECT 1 FROM live_routes r JOIN grants g ON r.grant_id=g.id WHERE a.route_id=r.id AND g.digest=a.proposed))`,
            ref,
        ),
        b.sql('SELECT device_id FROM pairings WHERE ref=?', ref),
        b.sql('SELECT route_id FROM pairing_agents WHERE ref=?', ref),
        routeStatus(b, { owner, actor: 0, device_id: 0, handle: '', name: '', digest }),
    );
    const [deviceRow, ids, all] = (await b.batch(sql)).slice(-3);
    const routes = all.results.filter((r) => ids.results.some((a) => a.route_id === r.id));
    check(routes.length === agents.length, 'Reapprove this device.', 409);
    return json({
        ref,
        workspace: b.env.WORKSPACE,
        owner,
        device_id: deviceRow.results[0].device_id,
        startup: Boolean(p.startup),
        routes,
    });
}
