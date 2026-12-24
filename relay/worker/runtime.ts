export type Value = string | number | null;
export type Row = Record<string, Value>;
export interface Result<T = Row> {
    results: T[];
    meta: { changes: number; rows_read: number; rows_written: number };
}

// The same small D1 surface is exercised by the local SQLite test binding.
export interface Statement {
    bind(...args: Value[]): Statement;
    all<T = Row>(): Promise<Result<T>>;
}
export interface Database {
    prepare(query: string): Statement;
    batch(statements: Statement[]): Promise<Result[]>;
}
export interface Env {
    DB: Database;
    WORKSPACE: string;
    ORIGIN: string;
    GENERATION: string;
    GITHUB_CLIENT_ID?: string;
    GITHUB_CLIENT_SECRET?: string;
    METRICS?: string;
}

export class Problem extends Error {
    status: number;
    constructor(status: number, message: string) {
        super(message);
        this.status = status;
    }
}
export function check(ok: unknown, message = 'Check the information and try again.', status = 400): asserts ok {
    if (!ok) throw new Problem(status, message);
}
export function object(value: unknown): Record<string, unknown> {
    check(value && typeof value === 'object' && !Array.isArray(value));
    return value as Record<string, unknown>;
}
export function integer(value: unknown, min = 1, max = Number.MAX_SAFE_INTEGER): number {
    check(typeof value === 'number' && Number.isSafeInteger(value) && value >= min && value <= max);
    return value;
}
export function string(value: unknown, max = 120, min = 1): string {
    check(
        typeof value === 'string' &&
            value.isWellFormed() &&
            value.trim().length >= min &&
            (value.length <= max || Array.from(value).length <= max) &&
            !value.includes('\0'),
    );
    return value.trim();
}
export function list(value: unknown, max: number): unknown[] {
    check(Array.isArray(value) && value.length <= max);
    return value;
}
export function opaque(value: unknown): string {
    check(typeof value === 'string' && /^[A-Za-z0-9_-]{43}$/.test(value), 'Invalid code.');
    return value;
}
export function base64url(bytes: Uint8Array) {
    return btoa(String.fromCharCode(...bytes))
        .replaceAll('+', '-')
        .replaceAll('/', '_')
        .replace(/=+$/, '');
}
export function secret() {
    return base64url(crypto.getRandomValues(new Uint8Array(32)));
}
export async function hash(input: string) {
    return base64url(new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(input))));
}
export function json(data: unknown, status = 200, headers: Record<string, string> = {}) {
    return Response.json(data, {
        status,
        headers: {
            'Cache-Control': 'no-store',
            'Referrer-Policy': 'no-referrer',
            'X-Content-Type-Options': 'nosniff',
            ...headers,
        },
    });
}
export async function readBody(req: Request) {
    check(req.headers.get('content-type')?.split(';')[0].trim() === 'application/json', 'Expected JSON.', 415);
    const reader = req.body?.getReader();
    check(reader);
    const decoder = new TextDecoder('utf-8', { fatal: true });
    let body = '',
        size = 0;
    for (;;) {
        const { done, value } = await reader.read();
        if (done) break;
        size += value.length;
        if (size > 128 * 1024) {
            await reader.cancel();
            throw new Problem(413, 'Request too large.');
        }
        body += decoder.decode(value, { stream: true });
    }
    try {
        return object(JSON.parse(body + decoder.decode()));
    } catch {
        throw new Problem(400, 'Invalid JSON.');
    }
}
export type Body = Record<string, unknown>;

export class Board {
    readonly env: Env;
    readonly now: number;
    reads = 0;
    writes = 0;
    calls = 0;
    constructor(env: Env, now = Date.now()) {
        this.env = env;
        this.now = now;
    }
    sql(query: string, ...args: Value[]) {
        const stmt = this.env.DB.prepare(query);
        return args.length ? stmt.bind(...args) : stmt;
    }
    assert(predicate: string, ...args: Value[]) {
        return this.sql(`INSERT INTO assertion(valid) SELECT (${predicate})`, ...args);
    }
    fence() {
        return this.assert(
            "EXISTS(SELECT 1 FROM workspace WHERE id=? AND generation=? AND authority='pilot')",
            this.env.WORKSPACE,
            this.env.GENERATION,
        );
    }
    measure(result: Result<unknown>) {
        this.reads += result.meta.rows_read;
        this.writes += result.meta.rows_written;
    }
    async batch(statements: Statement[]) {
        this.calls++;
        const results = await this.env.DB.batch([this.fence(), ...statements]);
        for (const result of results) this.measure(result);
        return results.slice(1);
    }
    async all<T = Row>(query: string, ...args: Value[]) {
        this.calls++;
        const result = await this.sql(query, ...args).all<T>();
        this.measure(result);
        return result.results;
    }
    async first<T = Row>(query: string, ...args: Value[]) {
        return (await this.all<T>(query, ...args))[0] as T | undefined;
    }
    async authorized() {
        check(this.env.WORKSPACE?.startsWith('pilot-') && this.env.GENERATION && this.env.ORIGIN, 'Relay fenced.', 503);
        const ws = await this.first(
            "SELECT name FROM workspace WHERE id=? AND generation=? AND authority='pilot'",
            this.env.WORKSPACE,
            this.env.GENERATION,
        );
        check(ws, 'Relay fenced.', 503);
        return String(ws.name);
    }
    log(kind: string) {
        if (this.env.METRICS === 'on')
            console.log(
                JSON.stringify({ kind, queries: this.calls, rows_read: this.reads, rows_written: this.writes }),
            );
    }
}
