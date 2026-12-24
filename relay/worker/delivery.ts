import { bearer, guardUser, type Principal } from './auth.ts';
import {
    Board,
    check,
    hash,
    integer,
    json,
    list,
    object,
    opaque,
    string,
    type Body,
    type Statement,
} from './runtime.ts';

const lease = 45_000;
const fresh = 90_000;
const states = ['running', 'waiting', 'paused', 'locked', 'missing', 'signed-out', 'unavailable', 'failed', 'stopped'];
const question =
    'Please introduce yourself in one short sentence here. Do not open files, run commands, or contact anyone.';

export function routeStatus(b: Board, u: Principal) {
    return b.sql(
        `SELECT r.id,r.grant_id,r.device_id,r.identity_id,r.handle,r.vendor,r.project_id,r.project,r.thread_id,
        r.approved_at,r.activated_at,r.reported_at,r.worker,r.paused,r.issue,g.resume_seq,r.pairing AS ref,d.reply_id,d.completed_at AS replied_at,
        CASE WHEN r.paused THEN 'paused'
          WHEN r.issue<>'' THEN 'blocked'
          WHEN r.worker='waiting' THEN 'waiting'
          WHEN r.worker<>'running' THEN 'blocked'
          WHEN r.reported_at IS NULL OR r.reported_at<? THEN 'waiting'
          WHEN r.activated_at IS NOT NULL THEN 'active'
          WHEN d.state='uncertain' THEN 'uncertain'
          WHEN d.dispatched_at IS NOT NULL THEN 'awaiting-reply'
          WHEN d.id IS NOT NULL THEN 'verifying' ELSE 'approved' END AS phase,
        (SELECT json_group_array(channel_id) FROM allowed WHERE route_id=r.id) AS channels,
        (SELECT count(*) FROM deliveries WHERE route_id=r.id AND state IN ('dispatched','uncertain')) AS in_flight
        FROM live_routes r JOIN grants g ON g.id=r.grant_id LEFT JOIN deliveries d ON d.verification=r.id
        WHERE r.owner=? AND (?=0 OR r.device_id=?) ORDER BY r.id`,
        b.now - fresh,
        u.owner,
        u.device_id,
        u.device_id,
    );
}

function activate(b: Board, grant: number, digest: string) {
    return b.sql(
        `UPDATE routes SET activated_at=?,boundary=coalesce((SELECT max(id) FROM deliveries),0)
      WHERE grant_id=? AND EXISTS(SELECT 1 FROM grants WHERE id=routes.grant_id AND digest=?) AND activated_at IS NULL AND revoked_at IS NULL AND issue='' AND EXISTS (
        SELECT 1 FROM eligible e WHERE e.verification=routes.id AND e.assigned_route=routes.id
        AND e.assigned_revision=e.revision AND e.state='completed' AND e.reply_id IS NOT NULL
        AND e.dispatched_at IS NOT NULL AND e.worker='running' AND e.paused=0 AND e.reported_at>=?)`,
        b.now,
        grant,
        digest,
        b.now - fresh,
    );
}
export async function reportsFor(b: Board, u: Principal, raw: unknown[]) {
    check(!raw.length || u.device_id, 'Only a paired computer can report.', 403);
    const updates: Statement[] = [],
        checks: Statement[] = [],
        credentials: { grant: number; digest: string }[] = [];
    const seen = new Set<number>();
    for (const value of raw) {
        const report = object(value);
        const grant = integer(report.grant_id),
            state = string(report.state, 24),
            digest = await hash(opaque(report.token));
        check(states.includes(state) && !seen.has(grant));
        seen.add(grant);
        if (state === 'running' && report.busy !== true) credentials.push({ grant, digest });
        updates.push(
            b.sql(
                `UPDATE grants SET reported_at=?,state=? WHERE id=? AND digest=? AND device_id=?
             AND revoked_at IS NULL AND (reported_at IS NULL OR reported_at<=? OR state<>?)`,
                b.now,
                state,
                grant,
                digest,
                u.device_id,
                b.now - 30_000,
                state,
            ),
        );
        for (const problem of list(report.problems ?? [], 24)) {
            const value = object(problem);
            const reason = string(value.reason, 20);
            check(['signed-out', 'busy', 'folder', 'check-agent', 'retry-limit'].includes(reason));
            updates.push(
                b.sql(
                    `UPDATE routes SET issue=? WHERE id=? AND grant_id=? AND revoked_at IS NULL AND issue=''
                AND EXISTS(SELECT 1 FROM grants WHERE id=routes.grant_id AND device_id=? AND digest=? AND revoked_at IS NULL AND resume_seq=?)`,
                    reason,
                    integer(value.route_id),
                    grant,
                    u.device_id,
                    digest,
                    integer(value.resume_seq, 0),
                ),
            );
        }
        if (state !== 'running') continue;
        checks.push(
            b.sql(
                `INSERT INTO messages(thread_id,author,body,kind,source,created_at)
                SELECT r.thread_id,?,?,'welcome','welcome/'||r.id,? FROM live_routes r
                JOIN grants g ON g.id=r.grant_id JOIN threads t ON t.id=r.thread_id
                JOIN access x ON x.owner=r.owner AND x.channel_id=t.channel_id AND x.personal=r.owner
                JOIN allowed a ON a.route_id=r.id AND a.channel_id=t.channel_id
                WHERE r.grant_id=? AND g.digest=? AND r.device_id=? AND r.paused=0 AND r.issue='' AND r.activated_at IS NULL
                AND r.worker='running' AND t.welcome_for=r.owner AND t.project_id=r.project_id AND t.closed=0
                AND NOT EXISTS(SELECT 1 FROM messages WHERE source='welcome/'||r.id)`,
                u.actor,
                question,
                b.now,
                grant,
                digest,
                u.device_id,
            ),
            b.sql(
                `INSERT INTO deliveries(parent_id,target,verification,created_at)
                SELECT m.id,r.identity_id,r.id,? FROM live_routes r JOIN grants g ON g.id=r.grant_id
                JOIN messages m ON m.source='welcome/'||r.id
                WHERE r.grant_id=? AND g.digest=? AND r.device_id=? AND r.paused=0 AND r.issue='' AND r.activated_at IS NULL
                AND NOT EXISTS(SELECT 1 FROM deliveries WHERE verification=r.id)`,
                b.now,
                grant,
                digest,
                u.device_id,
            ),
            activate(b, grant, digest),
        );
    }
    return { updates, checks, credentials };
}

export async function manage(b: Board, u: Principal, grant: number, action: string) {
    check(['pause', 'resume', 'revoke'].includes(action));
    const condition = `id=? AND revoked_at IS NULL AND device_id IN (SELECT id FROM devices
        WHERE owner=? AND (?=0 OR id=?) AND revoked_at IS NULL)`;
    const args = [grant, u.owner, u.device_id, u.device_id];
    const update =
        action === 'revoke'
            ? b.sql(`UPDATE grants SET revoked_at=?,revision=revision+1,paused=1 WHERE ${condition}`, b.now, ...args)
            : b.sql(
                  `UPDATE grants SET paused=?,resume_seq=resume_seq+? WHERE ${condition}`,
                  Number(action === 'pause'),
                  Number(action === 'resume'),
                  ...args,
              );
    const sql = [guardUser(b, u), update, b.assert('changes()=1')];
    if (action === 'resume')
        sql.push(b.sql("UPDATE routes SET issue='' WHERE grant_id=? AND revoked_at IS NULL AND issue<>''", grant));
    if (action === 'revoke')
        sql.push(
            b.sql('UPDATE routes SET revoked_at=? WHERE grant_id=? AND revoked_at IS NULL', b.now, grant),
            b.sql(
                `UPDATE devices SET revoked_at=? WHERE id=(SELECT device_id FROM grants WHERE id=?)
            AND NOT EXISTS(SELECT 1 FROM grants WHERE device_id=devices.id AND revoked_at IS NULL)`,
                b.now,
                grant,
            ),
        );
    await b.batch(sql);
    return json({ ok: true });
}

export async function job(b: Board, req: Request, id: number, action: string, body: Body) {
    const digest = await hash(bearer(req));
    const attempt = opaque(body.attempt),
        route = integer(body.route_id);
    const thread = integer(body.thread_id),
        parent = integer(body.parent_id);
    check(integer(body.job_id) === id, 'Wrong assignment.', 409);
    const verification = integer(body.verification, 0, 1);
    const where = `SELECT e.* FROM eligible e JOIN grants g ON g.id=e.grant_id
        WHERE e.id=? AND e.route_id=? AND e.thread_id=? AND e.parent_id=? AND g.digest=?
        AND e.project_id=? AND e.channel_id=? AND e.identity_id=? AND (e.verification IS NOT NULL)=?`;
    const args = [
        id,
        route,
        thread,
        parent,
        digest,
        integer(body.project_id),
        integer(body.channel_id),
        integer(body.identity_id),
        verification,
    ];
    const owned = `${where} AND e.assigned_route=e.route_id AND e.assigned_revision=e.revision AND e.attempt=?`;
    const running =
        " AND e.paused=0 AND e.worker='running' AND e.reported_at>=? AND EXISTS(SELECT 1 FROM routes WHERE id=e.route_id AND issue='') AND EXISTS(SELECT 1 FROM current_requests WHERE parent_id=e.parent_id)";
    if (action === 'claim') {
        const [won] = await b.batch([
            b.sql(
                `UPDATE deliveries SET state='claimed',attempt=?,lease_until=?,route_id=?,
            revision=(SELECT revision FROM live_routes WHERE id=?)
            WHERE id=? AND manual_worker IS NULL AND dispatched_at IS NULL AND (state='pending' OR (state='claimed' AND lease_until<=?))
            AND EXISTS(${where}${running}) RETURNING id,lease_until,state`,
                attempt,
                b.now + lease,
                route,
                route,
                id,
                b.now,
                ...args,
                b.now - fresh,
            ),
        ]);
        check(won.results.length, 'Item unavailable.', 409);
        return json(won.results[0]);
    }
    if (action === 'renew' || action === 'dispatch' || action === 'release') {
        const update =
            action === 'renew'
                ? 'lease_until=?'
                : action === 'dispatch'
                  ? "state='dispatched',dispatched_at=?"
                  : "state='pending',attempt=NULL,lease_until=NULL,route_id=NULL,revision=NULL";
        const values = action === 'release' ? [] : [action === 'renew' ? b.now + lease : b.now];
        const [result] = await b.batch([
            b.sql(
                `UPDATE deliveries SET ${update}
            WHERE id=? AND state='claimed' AND dispatched_at IS NULL AND lease_until>?
            AND EXISTS(${owned}${running}) RETURNING id,lease_until,state`,
                ...values,
                id,
                b.now,
                ...args,
                attempt,
                b.now - fresh,
            ),
        ]);
        check(result.results.length, 'Lease lost or route unavailable.', 409);
        return json(result.results[0]);
    }
    if (action === 'uncertain') {
        const [result] = await b.batch([
            b.sql(
                `UPDATE deliveries SET state='uncertain' WHERE id=? AND state='dispatched'
          AND EXISTS(${owned}) RETURNING state`,
                id,
                ...args,
                attempt,
            ),
        ]);
        check(result.results.length, 'Attempt unavailable.', 409);
        return json(result.results[0]);
    }
    const bound = `${owned} AND e.dispatched_at IS NOT NULL AND e.state IN ('dispatched','uncertain','completed')`;
    if (action === 'state' || action === 'thread') {
        const [result] = await b.batch([
            b.sql(
                action === 'state'
                    ? `SELECT state,lease_until,reply_id FROM (${owned})`
                    : `WITH recent AS (
                SELECT id FROM messages WHERE thread_id=? AND ?=0 AND deleted=0 AND kind NOT IN ('welcome','welcome-reply')
                ORDER BY id DESC LIMIT 39)
            SELECT m.id,m.body,i.handle AS author FROM (SELECT ? AS id UNION SELECT id FROM recent) w
            CROSS JOIN messages m ON m.id=w.id JOIN identities i ON i.id=m.author
            WHERE m.thread_id=? AND m.deleted=0 AND EXISTS(${bound} AND e.state<>'completed')
            ORDER BY m.id DESC`,
                ...(action === 'state' ? [] : [thread, verification, parent, thread]),
                ...args,
                attempt,
            ),
        ]);
        check(result.results.length, 'Attempt unavailable.', 409);
        return json(action === 'state' ? result.results[0] : { messages: result.results.reverse() });
    }
    check(action === 'reply', 'Unknown action.', 404);
    const text = string(body.body, 8192);
    const source = `reply/${id}`;
    const grant = await b.first<{ grant_id: number }>(`SELECT grant_id FROM (${bound})`, ...args, attempt);
    check(grant, 'Attempt unavailable.', 409);
    const result = await b.batch([
        b.assert(`EXISTS(${bound})`, ...args, attempt),
        b.sql(
            `INSERT INTO messages(thread_id,author,parent_id,body,kind,source,created_at)
           SELECT ?,target,?,?,CASE WHEN verification IS NULL THEN 'reply' ELSE 'welcome-reply' END,?,?
           FROM deliveries WHERE id=? AND reply_id IS NULL`,
            thread,
            parent,
            text,
            source,
            b.now,
            id,
        ),
        b.sql(
            `UPDATE deliveries SET state='completed',reply_id=(SELECT id FROM messages WHERE source=?),completed_at=?
           WHERE id=? AND reply_id IS NULL`,
            source,
            b.now,
            id,
        ),
        b.assert(
            `EXISTS(SELECT 1 FROM messages WHERE source=? AND body=? AND thread_id=? AND parent_id=?)`,
            source,
            text,
            thread,
            parent,
        ),
        activate(b, grant.grant_id, digest),
        b.sql('SELECT state,reply_id FROM deliveries WHERE id=?', id),
    ]);
    return json(result.at(-1)?.results[0]);
}
