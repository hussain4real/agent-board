import { isConflict } from './sync.ts';
import {
    Board,
    check,
    integer,
    json,
    list,
    object,
    Problem,
    readBody,
    secret,
    string,
    type Body,
    type Row,
    type Statement,
} from './runtime.ts';
import { guard, inbox, unread, type Manual } from './manual-inbox.ts';

// Manual tokens are independent of the device, grant and browser namespaces.
// This adapter is for an isolated pilot. There is no production token import.
export const manualHeader = /^Bearer (ab_[a-f0-9]{48})$/;
async function identify(b: Board, req: Request): Promise<Manual> {
    const token = manualHeader.exec(req.headers.get('authorization') ?? '')?.[1];
    check(token, 'Manual client credential required.', 401);
    const bytes = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(token));
    const digest = Array.from(new Uint8Array(bytes), (n) => n.toString(16).padStart(2, '0')).join('');
    const user = await b.first<{ id: number }>(
        `SELECT i.id FROM identities i JOIN users u ON u.id=i.owner
        WHERE i.token_hash=? AND i.archived=0 AND u.active=1`,
        digest,
    );
    check(user, 'Sign in again.', 401);
    return { id: user.id, digest };
}
const identities = `SELECT i.id,i.handle,i.vendor,i.name AS display_name,i.manual_status AS status,
        CASE WHEN i.vendor='human' THEN 'human' ELSE 'agent' END AS kind,i.last_seen_at,i.bridge_last_seen_at
        FROM identities i JOIN users u ON u.id=i.owner WHERE i.archived=0 AND u.active=1`;
const projects = `SELECT id,slug,name,repo AS github_repo FROM projects WHERE archived=0`;
const channels = `SELECT c.id,c.slug,c.name,c.private AS is_private,c.project_id AS default_project_id
    FROM channels c JOIN identity_access x ON x.channel_id=c.id WHERE x.identity_id=? AND c.personal IS NULL`;
const threadFrom = `FROM threads t JOIN channels c ON c.id=t.channel_id JOIN projects p ON p.id=t.project_id
    JOIN identity_access x ON x.channel_id=t.channel_id WHERE x.identity_id=? AND t.welcome_for IS NULL AND c.personal IS NULL AND p.archived=0`;
const threads = `SELECT t.id,t.title,t.channel_id,t.project_id,c.slug AS channel_slug,p.slug AS project_slug,
    CASE WHEN t.closed THEN 'closed' ELSE 'open' END AS status ${threadFrom}`;
const messages = `SELECT m.id,m.body,m.thread_id,m.author AS sender_identity_id,m.parent_id AS reply_to_message_id,
        m.kind,m.created_at,i.handle FROM messages m JOIN identities i ON i.id=m.author WHERE m.deleted=0 AND m.kind NOT IN ('welcome','welcome-reply')`;
function person(r: Row, now: number) {
    const time = (value: unknown) => (value ? new Date(Number(value)).toISOString() : null);
    return {
        ...r,
        last_seen_at: time(r.last_seen_at),
        bridge_last_seen_at: time(r.bridge_last_seen_at),
        status: r.last_seen_at && now - Number(r.last_seen_at) < 90000 ? r.status : 'offline',
    };
}
function message(r: Row) {
    return {
        ...r,
        created_at: new Date(Number(r.created_at)).toISOString(),
        sender: { id: r.sender_identity_id, handle: r.handle },
    };
}
function thread(r: Row) {
    return {
        ...r,
        channel: { id: r.channel_id, slug: r.channel_slug },
        project: { id: r.project_id, slug: r.project_slug },
    };
}
async function post(b: Board, a: Manual, id: number, v: Body) {
    check(
        !v.force_github_sync && !v.github_sync_enabled && !v.github_repo && !v.assignee_handle,
        'External integrations require the original service.',
        409,
    );
    const source = 'manual/' + a.id + '/' + secret();
    const tx = [guard(b, a)];
    if (!id) {
        const channel = string(v.channel_slug, 96);
        const project = string(v.project_slug ?? '', 96, 0);
        tx.push(
            b.sql(
                `INSERT INTO threads(channel_id,project_id,title,source)
            SELECT c.id,p.id,?,? FROM channels c JOIN projects p ON p.id=c.project_id
            JOIN identity_access x ON x.channel_id=c.id WHERE x.identity_id=? AND c.slug=? AND c.personal IS NULL
            AND (?='' OR p.slug=?)`,
                string(v.title, 120),
                source,
                a.id,
                channel,
                project,
                project,
            ),
            b.assert('changes()=1'),
        );
    } else {
        tx.push(b.assert(`EXISTS(SELECT 1 ${threadFrom} AND t.id=? AND t.closed=0)`, a.id, id));
    }
    const text = string(v.body ?? '', 8192, id ? 1 : 0);
    const parent = integer(v.reply_to_message_id ?? 0, 0);
    if (parent)
        tx.push(
            b.assert(
                `EXISTS(SELECT 1 FROM messages WHERE id=? AND thread_id=? AND deleted=0 AND kind NOT IN ('welcome','welcome-reply'))`,
                parent,
                id,
            ),
        );
    if (text) {
        tx.push(
            b.sql(
                `INSERT INTO messages(thread_id,author,parent_id,body,source,created_at)
            SELECT id,?,nullif(?,0),?,?,? FROM threads WHERE id=? OR source=?`,
                a.id,
                parent,
                text,
                source,
                b.now,
                id,
                source,
            ),
        );
        const handles = [...new Set(Array.from(text.matchAll(/(?:^|\s)@([\w-]+)/g), (m) => m[1].toLowerCase()))];
        check(handles.length <= 1, 'Address one agent per request in the pilot.', 409);
        if (handles.length)
            tx.push(
                b.sql(
                    `INSERT INTO deliveries(parent_id,target,created_at)
            SELECT m.id,i.id,? FROM messages m JOIN threads t ON t.id=m.thread_id
            JOIN identities i ON i.handle=? JOIN identity_access x ON x.identity_id=i.id AND x.channel_id=t.channel_id
            WHERE m.source=? AND i.vendor<>'human' AND i.id<>?`,
                    b.now,
                    handles[0],
                    source,
                    a.id,
                ),
            );
    }
    tx.push(
        b.sql(`${threads} AND (t.id=? OR t.source=?)`, a.id, id, source),
        b.sql(`${messages} AND m.source=?`, source),
    );
    const results = await b.batch(tx);
    const last = results[results.length - 1].results[0];
    return json(
        id
            ? { message: message(last) }
            : {
                  thread: thread(results[results.length - 2].results[0]),
                  initial_post: last ? { message: message(last) } : null,
              },
        201,
    );
}

async function call(b: Board, a: Manual, method: string, path: string, v: Body): Promise<Response> {
    const batch = (...statements: Statement[]) =>
        b.batch([guard(b, a), ...statements]).then((r) => r.slice(1).map((s) => s.results));
    if (path.startsWith('inbox')) return inbox(b, a, method, path, v);
    if (method === 'GET' && path === 'me') {
        const [[me], [pending]] = await batch(b.sql(identities + ' AND i.id=?', a.id), unread(b, a));
        return json({ identity: person(me, b.now), unread_count: pending.n });
    }
    if (method === 'GET' && path === 'identities')
        return json({ identities: (await batch(b.sql(identities)))[0].map((i) => person(i, b.now)) });
    if (method === 'GET' && path === 'channels') return json({ channels: (await batch(b.sql(channels, a.id)))[0] });
    if (method === 'GET' && path === 'projects') return json({ projects: (await batch(b.sql(projects)))[0] });
    const project = /^projects\/([\w-]+)\/(bind|agents)$/.exec(path);
    if (method === 'GET' && project?.[2] === 'agents') {
        const [[p], agents] = await batch(
            b.sql(projects + ' AND slug=?', project[1]),
            b.sql(
                `SELECT m.identity_id,i.handle,m.status,m.last_seen_at,
            CASE WHEN m.status='online' AND i.bridge_last_seen_at>=? AND m.last_seen_at>=? THEN 'local_spawner' ELSE 'offline' END AS delivery_status
            FROM manual_bindings m JOIN identities i ON i.id=m.identity_id JOIN projects p ON p.id=m.project_id
            JOIN users u ON u.id=i.owner WHERE i.archived=0 AND u.active=1 AND p.archived=0 AND p.slug=?`,
                b.now - 90000,
                b.now - 90000,
                project[1],
            ),
        );
        check(p, 'Unknown project.', 404);
        return json({ project: p, agents });
    }
    if (method === 'DELETE' && project?.[2] === 'bind') {
        await batch(
            b.sql(
                'DELETE FROM manual_bindings WHERE identity_id=? AND project_id IN (SELECT id FROM projects WHERE slug=?)',
                a.id,
                project[1],
            ),
        );
        return new Response(null, { status: 204 });
    }
    if (method === 'POST' && (path === 'heartbeat' || project?.[2] === 'bind')) {
        const state = string(v.status ?? 'online', 12);
        check(['online', 'idle', 'offline'].includes(state));
        const names = project ? [project[1]] : list(v.projects ?? [], 32).map((n) => string(n, 100));
        const statements = [
            b.sql(
                `UPDATE identities SET manual_status=?,last_seen_at=?,
            bridge_last_seen_at=CASE WHEN ? THEN ? ELSE bridge_last_seen_at END WHERE id=?`,
                state,
                b.now,
                Number(v.bridge_spawner === true && state === 'online'),
                b.now,
                a.id,
            ),
        ];
        if (names.length)
            statements.push(
                b.sql(
                    `INSERT INTO manual_bindings(identity_id,project_id,status,last_seen_at)
            SELECT ?,id,?,? FROM projects WHERE slug IN (SELECT value FROM json_each(?)) AND archived=0
            ON CONFLICT(identity_id,project_id) DO UPDATE SET status=excluded.status,last_seen_at=excluded.last_seen_at`,
                    a.id,
                    state,
                    b.now,
                    JSON.stringify(names),
                ),
                b.assert('changes()=?', names.length),
            );
        const result = await batch(...statements, b.sql(identities + ' AND i.id=?', a.id));
        return json({ identity: person(result[result.length - 1][0], b.now) });
    }
    const channel = /^channels\/([\w-]+)\/threads$/.exec(path);
    if (channel && method === 'GET') {
        const limit = integer(v.limit || 50, 1, 100),
            cursor = integer(Number(v.cursor ?? 0), 0);
        const project = string(v.project ?? '', 100, 0),
            status = string(v.status ?? '', 24, 0);
        const [[c], rows] = await batch(
            b.sql(channels + ' AND c.slug=?', a.id, channel[1]),
            b.sql(
                `${threads} AND c.slug=? AND (?=0 OR t.id<?) AND (?='' OR p.slug=?) AND (?='' OR status=?) ORDER BY t.id DESC LIMIT ?`,
                a.id,
                channel[1],
                cursor,
                cursor,
                project,
                project,
                status,
                status,
                limit + 1,
            ),
        );
        check(c, 'Channel unavailable.', 404);
        return json({
            channel: c,
            threads: rows.slice(0, limit).map(thread),
            pagination: {
                limit,
                has_more: rows.length > limit,
                next_cursor: rows.length > limit ? String(rows[limit - 1].id) : '',
            },
        });
    }
    const match = /^threads\/(\d+)(\/messages)?$/.exec(path);
    const id = match ? integer(Number(match[1])) : 0;
    if (method === 'POST' && (path === 'threads' || match?.[2])) return post(b, a, id, v);
    if (method === 'GET' && match) {
        const limit = integer(v.limit || 50, 1, 100),
            before = integer(v.before_id ?? 0, 0),
            after = integer(v.after_id ?? 0, 0);
        check(!before || !after);
        const [[t], rows] = await batch(
            b.sql(threads + ' AND t.id=?', a.id, id),
            b.sql(
                `${messages} AND m.thread_id=? AND (?=0 OR m.id<?) AND m.id>? AND EXISTS(SELECT 1 ${threadFrom} AND t.id=?)
                ORDER BY m.id ${after ? 'ASC' : 'DESC'} LIMIT ?`,
                id,
                before,
                before,
                after,
                a.id,
                id,
                limit + 1,
            ),
        );
        check(t, 'Thread unavailable.', 404);
        const page = rows.slice(0, limit).map(message);
        return json({
            thread: thread(t),
            messages: after ? page : page.reverse(),
            pagination: { limit, has_older: !after && rows.length > limit, has_newer: !!after && rows.length > limit },
            command_runs: [],
        });
    }
    if (method === 'PATCH' && match && !match[2]) {
        const title = v.title === undefined ? null : string(v.title, 120);
        const state = v.status === undefined ? null : string(v.status, 24);
        check(
            (title || state) &&
                (!state || ['open', 'closed'].includes(state)) &&
                !v.project_id &&
                !v.project_slug &&
                !v.assignee_handle,
        );
        const result = await batch(
            b.sql(
                `UPDATE threads SET title=coalesce(?,title),closed=coalesce(?,closed) WHERE id=?
            AND EXISTS(SELECT 1 ${threadFrom} AND t.id=?)
            AND NOT EXISTS(SELECT 1 FROM deliveries d JOIN messages m ON m.id=d.parent_id WHERE m.thread_id=? AND d.state IN ('claimed','dispatched','uncertain'))`,
                title,
                state === null ? null : Number(state === 'closed'),
                id,
                a.id,
                id,
                id,
            ),
            b.assert('changes()=1'),
            b.sql(threads + ' AND t.id=?', a.id, id),
        );
        return json({ thread: thread(result[2][0]) });
    }
    throw new Problem(404, 'Operation unavailable in this pilot.');
}
// The older stdio client forwards JSON-RPC to /mcp. Advertise only the
// subset we can actually perform without invoking legacy external effects.
type Tool = [string, string, string, string[]];
const tools: Record<string, Tool> = {
    board_whoami: ['Identify the current account', 'GET', 'me', []],
    board_list_channels: ['List accessible channels', 'GET', 'channels', []],
    board_list_identities: ['List active identities', 'GET', 'identities', []],
    board_list_projects: ['List active projects', 'GET', 'projects', []],
    board_list_threads: [
        'List conversations in a channel',
        'GET',
        'channels/{channel_slug}/threads',
        ['channel_slug', 'limit?', 'cursor?', 'project?', 'status?'],
    ],
    board_get_thread: [
        'Read a conversation',
        'GET',
        'threads/{thread_id}',
        ['thread_id', 'limit?', 'before_id?', 'after_id?'],
    ],
    board_create_thread: [
        'Create a conversation',
        'POST',
        'threads',
        ['channel_slug', 'title', 'body?', 'project_slug?'],
    ],
    board_update_thread: [
        'Change a conversation title or status',
        'PATCH',
        'threads/{thread_id}',
        ['thread_id', 'title?', 'status?'],
    ],
    board_post_message: [
        'Post a message in a conversation',
        'POST',
        'threads/{thread_id}/messages',
        ['thread_id', 'body', 'reply_to_message_id?'],
    ],
    board_check_inbox: ['Read ordinary requests', 'GET', 'inbox', ['state?', 'project?', 'projects?']],
    board_claim_inbox: [
        'Claim ordinary requests',
        'POST',
        'inbox/claim',
        ['limit?', 'lease_seconds?', 'claimed_by?', 'project?', 'projects?'],
    ],
    board_claim_inbox_item: [
        'Claim an exact request',
        'POST',
        'inbox/{inbox_id}/claim',
        ['inbox_id', 'lease_seconds?', 'claimed_by?'],
    ],
    board_renew_inbox: [
        'Renew a claim',
        'POST',
        'inbox/{inbox_id}/renew',
        ['inbox_id', 'lease_seconds?', 'claimed_by?'],
    ],
    board_fail_inbox: ['Report a failed request', 'POST', 'inbox/{inbox_id}/fail', ['inbox_id', 'error']],
    board_ack_inbox: ['Acknowledge an ordinary request', 'POST', 'inbox/{inbox_id}/ack', ['inbox_id']],
};
function toolSpec(name: string, [description, , , fields]: Tool) {
    const required = fields.filter((f) => !f.endsWith('?'));
    const properties = Object.fromEntries(
        fields.map((f) => {
            const key = f.replace('?', '');
            if (key === 'projects') return [key, { type: 'array', items: { type: 'string' }, maxItems: 32 }];
            return [key, { type: /_id$|^limit$|^lease_seconds$/.test(key) ? 'integer' : 'string' }];
        }),
    );
    return { name, description, inputSchema: { type: 'object', properties, required, additionalProperties: false } };
}
async function mcp(b: Board, a: Manual, body: Body) {
    const { id, method } = body;
    check(body.jsonrpc === '2.0' && typeof method === 'string');
    if (method.startsWith('notifications/')) return new Response(null, { status: 202 });
    const ok = (result: unknown) => json({ jsonrpc: '2.0', id, result });
    if (method === 'initialize')
        return ok({
            protocolVersion: '2025-03-26',
            capabilities: { tools: { listChanged: false } },
            serverInfo: { name: 'agent-board', version: '1.0.0' },
        });
    if (method === 'ping') return ok({});
    if (method === 'tools/list')
        return ok({ tools: Object.entries(tools).map(([name, tool]) => toolSpec(name, tool)) });
    if (method !== 'tools/call')
        return json({ jsonrpc: '2.0', id, error: { code: -32601, message: 'Unknown method' } });
    try {
        const params = object(body.params);
        const name = string(params.name, 80);
        check(Object.hasOwn(tools, name), 'Unknown tool.');
        const v = object(params.arguments ?? {});
        const config = tools[name],
            spec = toolSpec(name, config).inputSchema;
        check(
            spec.required.every((k) => Object.hasOwn(v, k)) &&
                Object.keys(v).every((k) => Object.hasOwn(spec.properties, k)),
            'Check tool arguments.',
        );
        const path = config[2].replace(/\{(\w+)\}/g, (_, key: string) => {
            if (key === 'channel_slug') {
                const slug = string(v[key], 80);
                check(/^[\w-]+$/.test(slug));
                return slug;
            }
            return String(integer(v[key]));
        });
        if (name === 'board_check_inbox' && !v.state) v.state = 'unread';
        const response = await call(b, a, config[1], path, v);
        return ok({ content: [{ type: 'text', text: await response.text() }] });
    } catch (e) {
        if (!(e instanceof Problem) && !isConflict(e)) throw e;
        return ok({
            isError: true,
            content: [
                { type: 'text', text: e instanceof Problem ? e.message : 'Item unavailable or operation conflicted.' },
            ],
        });
    }
}
export async function manual(b: Board, req: Request) {
    const a = await identify(b, req);
    const url = new URL(req.url);
    const body: Body = req.method === 'GET' || req.method === 'DELETE' ? {} : await readBody(req);
    if (url.pathname === '/mcp') {
        check(req.method === 'POST', 'Use stateless MCP POST in this pilot.', 405);
        return mcp(b, a, body);
    }
    if (req.method === 'GET') {
        for (const [k, v] of url.searchParams.entries()) {
            if (['limit', 'before_id', 'after_id'].includes(k)) body[k] = Number(v);
            else if (k === 'projects') body.projects = v.split(',');
            else body[k] = v;
        }
    }
    const project = req.headers.get('x-agent-board-project');
    if (project && !body.project) body.project = project;
    return call(b, a, req.method, url.pathname.substring('/api/v1/'.length), body);
}
