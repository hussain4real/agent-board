import { guardUser, type Principal } from './auth.ts';
import { reportsFor, routeStatus } from './delivery.ts';
import {
    Board,
    check,
    hash,
    integer,
    json,
    list,
    object,
    string,
    type Body,
    type Row,
    type Statement,
} from './runtime.ts';

const page = 64;
// Browser access follows workspace permissions. A paired helper also needs
// an explicit device route for this project and this channel.
const visible = `SELECT x.channel_id,p.id AS project_id,c.name,c.slug,p.name AS project,c.private,
    CASE WHEN x.personal IS NULL THEN 0 ELSE 1 END AS personal
 FROM access x JOIN channels c ON c.id=x.channel_id JOIN projects p ON (p.id=x.project_id OR x.personal=x.owner)
 WHERE x.owner=? AND p.archived=0 AND (?=0 OR EXISTS(
    SELECT 1 FROM live_routes r JOIN allowed a ON a.route_id=r.id
    WHERE r.device_id=? AND a.channel_id=x.channel_id AND r.project_id=p.id))`;
const ids = (u: Principal) => [u.owner, u.device_id, u.device_id];

function operation(input: unknown) {
    const op = object(input);
    const id = string(op.id, 64);
    check(/^[a-zA-Z0-9_-]{16,64}$/.test(id));
    const action = op.action;
    check(action === 'send' || action === 'edit' || action === 'delete');
    const thread = integer(op.thread_id ?? 0, 0);
    const message = integer(op.message_id ?? 0, 0);
    const version = integer(op.version ?? 0, 0);
    const target = integer(op.target ?? 0, 0);
    check(op.require_route === undefined || (op.require_route === true && target > 0));
    const title = string(op.title ?? '', 120, 0);
    check(action === 'send' ? !message && !version && (thread || title) : message && version && thread && !target);
    return {
        id,
        action,
        thread,
        message,
        version,
        target,
        ...(op.require_route ? { require_route: true } : {}),
        title,
        project: integer(op.project_id),
        channel: integer(op.channel_id),
        body: action === 'delete' ? '' : string(op.body, 8192),
    };
}
type Operation = ReturnType<typeof operation>;

async function apply(b: Board, u: Principal, op: Operation) {
    const digest = await hash(JSON.stringify(op));
    const prior = () => b.first('SELECT digest,result FROM operations WHERE actor=? AND op_id=?', u.actor, op.id);
    const old = await prior();
    if (old) return { id: op.id, status: old.digest === digest ? 'accepted' : 'conflict' };
    const source = `send/${u.actor}/${op.id}`;
    const sql = [
        guardUser(b, u),
        b.assert(
            `EXISTS(SELECT 1 FROM (${visible}) WHERE project_id=? AND channel_id=?)`,
            ...ids(u),
            op.project,
            op.channel,
        ),
        b.assert('NOT EXISTS(SELECT 1 FROM operations WHERE actor=? AND op_id=?)', u.actor, op.id),
    ];
    if (op.thread)
        sql.push(
            b.assert(
                'EXISTS(SELECT 1 FROM threads WHERE id=? AND channel_id=? AND project_id=? AND closed=0)',
                op.thread,
                op.channel,
                op.project,
            ),
        );
    else
        sql.push(
            b.sql(
                'INSERT INTO threads(channel_id,project_id,title,source) VALUES(?,?,?,?)',
                op.channel,
                op.project,
                op.title,
                source,
            ),
        );
    if (op.action === 'send') {
        sql.push(
            b.sql(
                `INSERT INTO messages(thread_id,author,body,created_at,source)
            VALUES(coalesce(nullif(?,0),(SELECT id FROM threads WHERE source=?)),?,?,?,?)`,
                op.thread,
                source,
                u.actor,
                op.body,
                b.now,
                source,
            ),
        );
        if (op.target) {
            // Managed compose actions may have been queued offline. Recheck
            // the target in the same batch as the send before accepting them.
            if (op.require_route)
                sql.push(
                    b.assert(
                        'EXISTS(SELECT 1 FROM channel_agents WHERE identity_id=? AND project_id=? AND channel_id=?)',
                        op.target,
                        op.project,
                        op.channel,
                    ),
                );
            sql.push(
                b.sql(
                    `INSERT INTO deliveries(parent_id,target,created_at)
                SELECT m.id,i.id,? FROM messages m JOIN identities i ON i.id=?
                JOIN access x ON x.owner=i.owner AND x.channel_id=?
                WHERE i.archived=0 AND i.vendor<>'human' AND m.source=?`,
                    b.now,
                    op.target,
                    op.channel,
                    source,
                ),
                b.assert('changes()=1'),
            );
        }
    } else {
        sql.push(
            b.sql(
                `UPDATE messages SET body=?,deleted=?,version=version+1
            WHERE id=? AND thread_id=? AND author=? AND version=? AND deleted=0 AND kind='message'
            AND NOT EXISTS(SELECT 1 FROM deliveries WHERE parent_id=messages.id)`,
                op.body,
                Number(op.action === 'delete'),
                op.message,
                op.thread,
                u.actor,
                op.version,
            ),
            b.assert('changes()=1'),
        );
    }
    sql.push(
        b.sql(
            `INSERT INTO operations(actor,op_id,digest,result)
        VALUES(?,?,?,coalesce(nullif(?,0),(SELECT id FROM messages WHERE source=?)))`,
            u.actor,
            op.id,
            digest,
            op.message,
            source,
        ),
    );
    try {
        await b.batch(sql);
    } catch (error) {
        if (!isConflict(error)) throw error;
        const existing = await prior();
        if (existing?.digest !== digest) return { id: op.id, status: 'conflict' };
    }
    return { id: op.id, status: 'accepted' };
}

export function isConflict(e: unknown) {
    return e instanceof Error && /board conflict|UNIQUE constraint failed/.test(e.message);
}
function messages(b: Board, u: Principal, cursor: number) {
    return b.sql(
        `SELECT q.seq,m.id,m.thread_id,t.channel_id,t.project_id,t.title,m.parent_id,m.kind,
            i.handle AS author,m.author AS identity_id,m.body,m.created_at,m.version,m.deleted,
            d.target,d.state AS delivery,
            CASE WHEN m.author=? AND m.source LIKE 'send/%' THEN substr(m.source,7+length(m.author)) END AS client_id
        FROM changes q JOIN messages m ON m.id=q.message_id JOIN threads t ON t.id=m.thread_id
        JOIN identities i ON i.id=m.author LEFT JOIN deliveries d ON d.parent_id=m.id
        WHERE q.seq>? AND q.seq=(SELECT max(c.seq) FROM changes c WHERE c.message_id=q.message_id)
        AND EXISTS(SELECT 1 FROM (${visible}) v WHERE v.channel_id=t.channel_id AND v.project_id=t.project_id)
        ORDER BY q.seq LIMIT ?`,
        u.actor,
        cursor,
        ...ids(u),
        page + 1,
    );
}
function deliveries(
    b: Board,
    u: Principal,
    credentials: { grant: number; digest: string }[],
    after: number,
    single: boolean,
) {
    return b.sql(
        `WITH owned AS MATERIALIZED (
            SELECT r.id,g.identity_id,r.project_id,r.activated_at,r.boundary
            FROM json_each(?) f CROSS JOIN grants g ON g.id=json_extract(f.value,'$.grant') AND g.digest=json_extract(f.value,'$.digest')
            CROSS JOIN routes r ON r.grant_id=g.id
            WHERE g.device_id=? AND g.paused=0 AND g.state='running' AND r.issue='' AND g.reported_at>=?
            AND r.revoked_at IS NULL AND g.revoked_at IS NULL
        ), candidates AS (
            SELECT picks.value AS id,r.id AS route FROM owned r CROSS JOIN allowed a ON a.route_id=r.id
            CROSS JOIN json_each((
                SELECT json_group_array(id) FROM (
                    SELECT d.id FROM deliveries d INDEXED BY pending_scope
                    CROSS JOIN messages m ON m.id=d.parent_id CROSS JOIN threads t ON t.id=m.thread_id
                    WHERE d.target=r.identity_id AND d.source_project=r.project_id AND d.source_channel=a.channel_id
                    AND d.id>max(?,r.boundary,a.boundary) AND d.created_at>=max(r.activated_at,a.approved_at)
                    AND d.verification IS NULL AND d.manual_worker IS NULL AND d.dispatched_at IS NULL
                    AND d.state IN ('pending','claimed') AND (d.state='pending' OR d.lease_until<=?)
                    AND EXISTS(SELECT 1 FROM current_requests WHERE parent_id=d.parent_id)
                    AND m.deleted=0 AND t.closed=0 AND t.channel_id=d.source_channel AND t.project_id=d.source_project
                    ORDER BY d.id LIMIT ?
                )
            )) picks
            WHERE r.activated_at IS NOT NULL
            UNION ALL
            SELECT d.id,r.id AS route FROM owned r CROSS JOIN deliveries d ON d.verification=r.id
            WHERE r.activated_at IS NULL AND d.id>? AND d.dispatched_at IS NULL AND d.manual_worker IS NULL
            AND (d.state='pending' OR (d.state='claimed' AND d.lease_until<=?))
        )
        SELECT e.id AS job_id,e.route_id,e.project_id,e.channel_id,e.identity_id,e.thread_id,e.parent_id,
            e.verification IS NOT NULL AS verification
        FROM candidates c CROSS JOIN eligible e ON e.id=c.id AND e.route_id=c.route
        ORDER BY e.id LIMIT ?`,
        JSON.stringify(credentials),
        u.device_id,
        b.now - 90000,
        after,
        b.now,
        single ? 1 : page + 1,
        after,
        b.now,
        page + 1,
    );
}
export async function sync(b: Board, u: Principal, body: Body) {
    const ops = list(body.operations ?? [], 8).map(operation);
    const reports = await reportsFor(b, u, list(body.reports ?? [], 12));
    const cursor = integer(body.cursor ?? 0, 0);
    const revision = integer(body.revision ?? 0, 0);
    const after = integer(body.after_job ?? 0, 0);
    const accepted = [];
    for (const op of ops) accepted.push(await apply(b, u, op));
    const meta = await b.first<{ revision: number; directory: number; floor: number; top: number; verifying: number }>(
        `SELECT revision,directory,floor,coalesce((SELECT max(seq) FROM changes),0) AS top,
         EXISTS(SELECT 1 FROM grants g JOIN routes r ON r.grant_id=g.id
            WHERE g.device_id=? AND g.revoked_at IS NULL AND r.revoked_at IS NULL AND r.activated_at IS NULL) AS verifying FROM workspace`,
        u.device_id,
    );
    check(meta, 'Workspace unavailable.', 503);
    const continuing = cursor > 0 && integer(body.snapshot_floor ?? 0, 0) === meta.floor;
    const reset = revision !== meta.revision || (!continuing && cursor < meta.floor) || cursor > meta.top;
    const start = reset ? 0 : cursor;
    if (meta.verifying) reports.updates.push(...reports.checks);
    // Even when the directory is cached and no message changed, sample live
    // status and scan dispatchable work. A lease can expire without a new post.
    const compact = !reset && body.compact === true && integer(body.directory ?? 0, 0) === meta.directory;
    const queue: Statement[] = [
        guardUser(b, u),
        b.assert('EXISTS(SELECT 1 FROM workspace WHERE revision=? AND floor=?)', meta.revision, meta.floor),
        ...reports.updates,
        messages(b, u, start),
        routeStatus(b, u),
    ];
    if (!compact)
        queue.push(
            b.sql(
                `SELECT v.*,(SELECT json_group_array(DISTINCT a.identity_id) FROM channel_agents a
                WHERE a.project_id=v.project_id AND a.channel_id=v.channel_id) AS agents FROM (${visible}) v`,
                ...ids(u),
            ),
            b.sql(`SELECT i.id,i.handle,i.name,i.vendor FROM identities i JOIN users u ON u.id=i.owner
            WHERE i.archived=0 AND u.active=1 ORDER BY i.id`),
        );
    const scan = u.device_id > 0 && reports.credentials.length > 0;
    if (scan) queue.push(deliveries(b, u, reports.credentials, after, body.capacity === 1));
    const results = (await b.batch(queue)).slice(2 + reports.updates.length);
    const changes = results[0].results;
    const jobs: Row[] = scan ? results[results.length - 1].results : [];
    const more = changes.length > page;
    const next = more ? Number(changes[page - 1].seq) : Math.max(meta.top, Number(changes.at(-1)?.seq ?? 0));
    return json({
        version: 1,
        workspace: b.env.WORKSPACE,
        owner: u.owner,
        actor: u.actor,
        received_at: b.now,
        accepted,
        cursor: next,
        snapshot_floor: more && next < meta.floor ? meta.floor : 0,
        revision: meta.revision,
        directory: meta.directory,
        reset,
        more,
        compact,
        channels: compact ? undefined : results[2].results.map((r) => ({ ...r, agents: JSON.parse(String(r.agents)) })),
        changes: changes.slice(0, page),
        identities: compact ? undefined : results[3].results,
        routes: results[1].results,
        jobs: jobs.slice(0, page),
        after_job: jobs.length > page ? Number(jobs[page - 1].job_id) : 0,
    });
}
