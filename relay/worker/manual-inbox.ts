import {
    Board,
    check,
    hash,
    integer,
    json,
    list,
    secret,
    string,
    type Body,
    type Row,
    type Statement,
} from './runtime.ts';

export type Manual = { id: number; digest: string };
export function guard(b: Board, a: Manual) {
    return b.assert(
        `EXISTS(SELECT 1 FROM identities i JOIN users u ON u.id=i.owner
        WHERE i.id=? AND i.token_hash=? AND i.archived=0 AND u.active=1)`,
        a.id,
        a.digest,
    );
}
const iso = (value: unknown) => (value ? new Date(Number(value)).toISOString() : null);
const state = `CASE d.state WHEN 'pending' THEN 'unread' WHEN 'completed' THEN 'acked' WHEN 'failed' THEN 'failed' ELSE 'claimed' END`;
const fields = `d.id,d.parent_id,d.target,d.created_at,d.lease_until,d.claimed_at,d.completed_at,d.dispatched_at,d.retry_count,${state} AS state,
    coalesce(d.manual_stage,d.state) AS delivery_stage,m.body,m.kind,m.thread_id,m.author,m.created_at AS posted_at,
    i.handle,i.name,t.title,t.channel_id,c.slug AS channel_slug,p.id AS project_id,p.slug AS project_slug,p.name AS project,p.repo`;
const from = `FROM deliveries d JOIN messages m ON m.id=d.parent_id JOIN identities i ON i.id=m.author
    JOIN threads t ON t.id=m.thread_id JOIN projects p ON p.id=t.project_id
    JOIN channels c ON c.id=t.channel_id JOIN identity_access x ON x.identity_id=d.target AND x.channel_id=c.id
    WHERE d.target=? AND d.source_project=t.project_id AND d.source_channel=t.channel_id AND d.verification IS NULL AND c.personal IS NULL AND t.welcome_for IS NULL
    AND p.archived=0 AND m.deleted=0 AND (d.dispatched_at IS NOT NULL OR EXISTS(SELECT 1 FROM current_requests WHERE parent_id=d.parent_id))`;
function entry(r: Row) {
    const sender = { id: r.author, handle: r.handle, display_name: r.name };
    const project = { id: r.project_id, slug: r.project_slug, name: r.project, github_repo: r.repo };
    const message = {
        id: r.parent_id,
        thread_id: r.thread_id,
        sender_identity_id: r.author,
        kind: r.kind,
        body: r.body,
        sender,
        created_at: iso(r.posted_at),
    };
    return {
        inbox_item: {
            id: r.id,
            recipient_identity_id: r.target,
            message_id: r.parent_id,
            thread_id: r.thread_id,
            project_id: r.project_id,
            state: r.state,
            reason: r.kind === 'schedule' ? 'schedule' : 'mention',
            delivery_stage: r.delivery_stage,
            retry_count: r.retry_count,
            created_at: iso(r.created_at),
            lease_expires_at: iso(r.lease_until),
            dispatched_at: iso(r.dispatched_at),
            claimed_at: iso(r.claimed_at),
            acked_at: iso(r.completed_at),
        },
        sender,
        project,
        message,
        recent_messages: [message],
        thread: {
            id: r.thread_id,
            title: r.title,
            channel_id: r.channel_id,
            project_id: r.project_id,
            project,
            channel: { id: r.channel_id, slug: r.channel_slug },
        },
    };
}
function scope(body: Body) {
    const names = list(body.projects === undefined ? [] : body.projects, 32).map((v) => string(v, 256));
    if (body.project !== undefined) names.push(string(body.project, 256));
    return names.length ? JSON.stringify([...new Set(names.map((n) => n.toLowerCase()))].sort()) : null;
}
// Multiple projects can refer to the same repository. An ambiguous reference
// must not broaden an agent's selection to every project sharing the repo.
const matching = ` AND (? IS NULL OR EXISTS(SELECT 1 FROM json_each(?) j WHERE p.slug=j.value OR
    (p.repo=j.value AND instr(j.value,'/')>0 AND (SELECT count(*) FROM projects q WHERE q.archived=0 AND q.repo=j.value)=1)))`;
async function streamPage(b: Board, a: Manual, projects: string | null, floor: number) {
    // Existing spawners reconnect with the original floor. Scan a bounded
    // snapshot and wrap so retries below the floor and skipped rows resurface.
    const key = await hash(JSON.stringify([floor, projects]));
    const cursor = `SELECT last_id,through_id FROM manual_scans WHERE identity_id=? AND scope=?`;
    const [, saved, high, page] = await b.batch([
        guard(b, a),
        b.sql(cursor, a.id, key),
        b.sql("SELECT MAX(id) AS id FROM deliveries WHERE target=? AND state='pending'", a.id),
        b.sql(
            `WITH scan AS (${cursor}) SELECT ${fields} ${from} ${matching}
            AND d.state='pending' AND d.manual_worker IS NULL AND d.dispatched_at IS NULL AND t.closed=0
            AND (d.id>? OR d.retry_count>0) AND d.id>coalesce((SELECT last_id FROM scan),0)
            AND d.id<=coalesce((SELECT through_id FROM scan),9007199254740991) ORDER BY d.id LIMIT 51`,
            a.id,
            key,
            a.id,
            projects,
            projects,
            floor,
        ),
    ]);
    const prev = saved.results[0];
    const rows = page.results.slice(0, 50);
    if (page.results.length > rows.length) {
        await b.batch([
            guard(b, a),
            b.sql(
                `INSERT INTO manual_scans(identity_id,scope,last_id,through_id,touched_at) VALUES(?,?,?,?,?)
                ON CONFLICT(identity_id,scope) DO UPDATE SET last_id=excluded.last_id,touched_at=excluded.touched_at
                WHERE last_id=? AND through_id=excluded.through_id`,
                a.id,
                key,
                rows[rows.length - 1].id,
                prev?.through_id ?? high.results[0].id,
                b.now,
                prev?.last_id ?? 0,
            ),
        ]);
    } else if (prev) {
        await b.batch([
            guard(b, a),
            b.sql(
                'DELETE FROM manual_scans WHERE identity_id=? AND scope=? AND last_id=? AND through_id=?',
                a.id,
                key,
                prev.last_id,
                prev.through_id,
            ),
        ]);
    }
    return rows;
}
async function read(b: Board, a: Manual, v: Body, stream: boolean) {
    const projects = scope(v);
    if (!stream) {
        const status = string(v.state ?? '', 30, 0);
        const [, result] = await b.batch([
            guard(b, a),
            b.sql(
                `SELECT ${fields} ${from} ${matching} AND (?='' OR ${state}=?) ORDER BY d.id DESC LIMIT 50`,
                a.id,
                projects,
                projects,
                status,
                status,
            ),
        ]);
        return json({ items: result.results.map(entry) });
    }
    check(v.mode === 'spawner', 'This pilot requires a claim-aware spawner.', 409);
    const rows = await streamPage(b, a, projects, integer(v.after_id ?? 0, 0));
    let text = 'retry: 30000\n\n';
    for (const r of rows) {
        const event = {
            inbox_id: r.id,
            retry_count: r.retry_count,
            identity_id: a.id,
            thread_id: r.thread_id,
            channel_slug: r.channel_slug,
            thread_title: r.title,
            message_id: r.parent_id,
            sender_handle: r.handle,
            body: r.body,
            reason: r.kind === 'schedule' ? 'schedule' : 'mention',
            project_id: r.project_id,
            project_slug: r.project_slug,
            github_repo: r.repo ?? '',
            created_at: iso(r.created_at),
        };
        text += `id: ${r.id}\nevent: inbox.item\ndata: ${JSON.stringify(event)}\n\n`;
    }
    return new Response(text, {
        headers: {
            'Content-Type': 'text/event-stream',
            'Cache-Control': 'no-store',
            'X-Content-Type-Options': 'nosniff',
        },
    });
}
export function unread(b: Board, a: Manual) {
    return b.sql(`SELECT count(*) AS n ${from} AND d.state='pending'`, a.id);
}
const duration = (body: Body) => 1000 * integer(body.lease_seconds || 300, 1, 3600);
async function claim(b: Board, a: Manual, body: Body, id: number) {
    const holder = await hash(string(body.claimed_by || 'identity-' + a.id, 256));
    const batch = secret(),
        projects = scope(body);
    const result = await b.batch([
        guard(b, a),
        b.sql(
            `UPDATE deliveries SET route_id=NULL,revision=NULL,state='claimed',manual_stage='claimed',manual_worker=?,claimed_at=?,
          lease_until=?,attempt=?||'/'||id WHERE id IN (SELECT d.id ${from} ${matching}
          AND (?=0 OR d.id=?) AND t.closed=0 AND d.dispatched_at IS NULL AND d.manual_worker IS NULL
          AND (d.state='pending' OR (d.state='claimed' AND d.lease_until<=?))
          ORDER BY d.id LIMIT ?) AND dispatched_at IS NULL AND manual_worker IS NULL`,
            holder,
            b.now,
            b.now + duration(body),
            batch,
            a.id,
            projects,
            projects,
            id,
            id,
            b.now,
            id ? 1 : integer(body.limit || 10, 1, 50),
        ),
        b.sql(`SELECT ${fields} ${from} AND d.attempt=?||'/'||d.id ORDER BY d.id`, a.id, batch),
    ]);
    const items = result[2].results.map(entry);
    check(!id || items.length, 'Item unavailable.', 409);
    return json(id ? { item: items[0] } : { items });
}
export async function inbox(b: Board, a: Manual, method: string, path: string, body: Body) {
    if (method === 'GET' && (path === 'inbox' || path === 'inbox/stream'))
        return read(b, a, body, path === 'inbox/stream');
    const m = /^inbox\/(\d+)\/(claim|renew|delivery|ack|fail|retry)$/.exec(path);
    check(method === 'POST' && (path === 'inbox/claim' || m), 'Endpoint unavailable.', 404);
    if (!m || m[2] === 'claim') return claim(b, a, body, m ? integer(Number(m[1])) : 0);
    const id = integer(Number(m[1]));
    const holder = await hash(string(body.claimed_by || 'identity-' + a.id, 256));
    const rows: Statement[] = [
        guard(b, a),
        b.assert(`EXISTS(SELECT 1 ${from} AND d.id=? AND d.route_id IS NULL)`, a.id, id),
    ];
    switch (m[2]) {
        case 'renew':
            rows.push(
                b.sql(
                    `UPDATE deliveries SET lease_until=? WHERE id=? AND manual_worker=? AND lease_until>?
                AND state IN ('claimed','dispatched')`,
                    b.now + duration(body),
                    id,
                    holder,
                    b.now,
                ),
            );
            break;
        case 'ack':
            rows.push(
                b.sql(
                    `UPDATE deliveries SET state='completed',manual_stage='acked',completed_at=?
                WHERE id=? AND (state='pending' OR (manual_worker IS NOT NULL AND state IN ('claimed','dispatched')))`,
                    b.now,
                    id,
                ),
            );
            break;
        case 'fail':
            rows.push(
                b.sql(
                    `UPDATE deliveries SET state='failed',manual_stage='failed-unconfirmed'
                WHERE id=? AND state='claimed' AND manual_worker IS NOT NULL`,
                    id,
                ),
            );
            break;
        case 'delivery': {
            const stage = string(body.stage, 24);
            check(['dispatching', 'queued', 'dispatched', 'failed', 'uncertain'].includes(stage));
            if (stage === 'dispatching') {
                rows.push(
                    b.sql(
                        `UPDATE deliveries SET state='dispatched',manual_stage='dispatching',dispatched_at=?
                WHERE id=? AND manual_worker=? AND state='claimed' AND manual_stage='claimed' AND dispatched_at IS NULL AND lease_until>?`,
                        b.now,
                        id,
                        holder,
                        b.now,
                    ),
                );
            } else {
                // The original bridge uses "failed" only for a confirmed failure before handoff.
                const next = stage === 'uncertain' || stage === 'failed' ? stage : 'dispatched';
                rows.push(
                    b.sql(
                        `UPDATE deliveries SET state=?,manual_stage=?,dispatched_at=CASE WHEN ?='failed' THEN NULL ELSE dispatched_at END
                WHERE id=? AND manual_worker=? AND state='dispatched' AND manual_stage='dispatching'`,
                        next,
                        stage,
                        stage,
                        id,
                        holder,
                    ),
                );
            }
            break;
        }
        case 'retry':
            rows.push(
                b.sql(
                    `UPDATE deliveries SET state='pending',manual_worker=NULL,manual_stage=NULL,attempt=NULL,lease_until=NULL,
              retry_count=retry_count+1,claimed_at=NULL WHERE id=? AND state='failed' AND manual_stage='failed'
              AND manual_worker=? AND retry_count<2 AND dispatched_at IS NULL`,
                    id,
                    holder,
                ),
            );
            break;
    }
    rows.push(b.assert('changes()=1'), b.sql(`SELECT ${fields} ${from} AND d.id=?`, a.id, id));
    const results = await b.batch(rows);
    return json({ inbox_item: entry(results[results.length - 1].results[0]).inbox_item });
}
