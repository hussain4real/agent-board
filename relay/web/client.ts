import type { Vendor } from './vendors.ts';
export { label, vendors, type Vendor } from './vendors.ts';
export type Identity = { id: number; vendor: Vendor | 'human'; handle: string; name: string };
export type Channel = {
    agents: number[];
    channel_id: number;
    project_id: number;
    slug: string;
    name: string;
    project: string;
    personal: number;
    private: number;
};
export type Message = {
    id: number;
    thread_id: number;
    parent_id?: number;
    channel_id: number;
    project_id: number;
    title: string;
    author: string;
    client_id?: string;
    identity_id: number;
    kind: string;
    body: string;
    version: number;
    created_at: number;
    deleted: number;
    target?: number;
    delivery?: string;
};
export type Route = {
    id: number;
    grant_id: number;
    identity_id: number;
    vendor: Vendor;
    handle: string;
    project_id: number;
    project: string;
    thread_id: number;
    approved_at: number;
    reported_at: number | null;
    replied_at: number | null;
    activated_at: number | null;
    phase: string;
    worker: string;
    issue?: string;
    paused: number;
    channels: string;
    in_flight: number;
};
export type Draft = { channel_id: number; project_id: number; thread_id: number; body: string };
export type Operation = Draft & {
    id: string;
    action: 'send' | 'edit' | 'delete';
    title?: string;
    target?: number;
    require_route?: true;
    version?: number;
    message_id?: number;
    status?: string;
};
export type WorkerInfo = {
    credential_unavailable?: boolean;
    state: string;
    pid?: number;
    busy: boolean;
    outcome: string;
    restarts: number;
};
export type BoardData = {
    actor: number;
    channels: Channel[];
    identities: Identity[];
    routes: Route[];
    messages: Message[];
    received_at: number;
};
export type Account = BoardData & {
    key: string;
    origin: string;
    connection: string;
    history: string;
    startup: boolean;
    disconnected: boolean;
    reply_conflicts: number;
    workers: Record<number, WorkerInfo>;
    drafts: Draft[];
    pending: Operation[];
};
export type LocalState = {
    accounts: Account[];
    origin: string;
    installed: Vendor[];
    phase: string;
    match?: string;
    issue?: string;
    startup_issue: boolean;
};
export type Sync = Omit<BoardData, 'messages'> & {
    revision: number;
    directory: number;
    cursor: number;
    snapshot_floor: number;
    changes: Message[];
    compact: boolean;
    reset: boolean;
    more: boolean;
    accepted: { id: string; status: string }[];
};
export type Workspace = { name: string; workspace: string; github: boolean; version: number };
export type User = { name: string; handle: string; owner: number; actor: number };
export type Review = {
    ref: string;
    phase: 'review';
    device: string;
    repo: string;
    match: string;
    suggested: string;
    vendors: Vendor[];
    archived: boolean;
    projects: { id: number; name: string; repo: string | null; slug: string }[];
    channels: { id: number; project_id: number; name: string; slug: string; private: number }[];
    identities: Identity[];
};
export type Progress = {
    ref: string;
    phase: 'confirmed' | 'waiting';
    approved_at: number;
    routes?: Route[];
    count?: number;
};
export type Control = 'revoke' | 'resume' | 'pause';
export type Command = {
    action: string;
    history?: Record<string, string>;
    key?: string;
    grant_id?: number;
    origin?: string;
    folder?: string;
    agents?: Vendor[];
    on?: boolean;
    operation?: Operation;
    draft?: Draft;
};
type ResponseData = { state?: LocalState; message?: string; folder?: string; error?: string };
export class Failure extends Error {
    status: number;
    constructor(message: string, status: number) {
        super(message);
        this.status = status;
    }
}
async function request<T>(path: string, body?: unknown, headers: Record<string, string> = {}): Promise<T> {
    let response;
    try {
        response = await fetch(path, {
            method: body === undefined ? 'GET' : 'POST',
            headers: { 'Content-Type': 'application/json', ...headers },
            body: body === undefined ? undefined : JSON.stringify(body),
            redirect: 'error',
            cache: 'no-store',
            signal: AbortSignal.timeout(30000),
        });
    } catch {
        throw new Failure('Connection interrupted. Check your network and try again.', 0);
    }
    const data = await response.json().catch(() => null);
    if (!response.ok || !data || data.error)
        throw new Failure(data?.error ?? 'Open Agent Board again to reconnect.', response.status);
    return data as T;
}
export function api<T>(path: string, body?: unknown, user?: User) {
    return request<T>('/api/v1/' + path, body, user ? { 'X-Board-Actor': String(user.actor) } : {});
}
export function local(input: Command) {
    return request<ResponseData>('/local', input, { 'X-Board-Session': sessionStorage.getItem('board.local') ?? '' });
}
export function issue(e: unknown) {
    return e instanceof Error ? e.message : 'Please try again.';
}
export function age(time: number | null, now = Date.now()) {
    if (!time) return 'No report yet';
    const seconds = Math.max(0, Math.round((now - time) / 1000));
    if (seconds < 5) return 'Just now';
    if (seconds < 60) return seconds + 's ago';
    if (seconds < 3600) return Math.floor(seconds / 60) + 'm ago';
    return new Date(time).toLocaleString(undefined, { dateStyle: 'short', timeStyle: 'short' });
}
export const setupRef = /^\/setup\/([A-Za-z0-9_-]{43})$/.exec(location.pathname)?.[1];
export const desktop = location.hostname === '127.0.0.1' && location.pathname === '/desktop';
