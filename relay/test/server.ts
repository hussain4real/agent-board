import { createServer } from 'node:http';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { Board, hash, secret } from '../worker/runtime.ts';
import { handle } from '../worker/index.ts';
import { fixture } from './local.ts';

// Disposable development origin. No administrative or credential endpoints
// are exposed. The test parent receives its fixture via a private pipe.
export async function listen(worker?: (request: Request) => Promise<Response>) {
    const f = await fixture('http://127.0.0.1', false);
    const origin = () => f.env.ORIGIN;
    const invite = secret(),
        login = secret(),
        erastusLogin = secret();
    for (const [key, email] of [
        [invite, 'new@example.invalid'],
        [login, 'a@example.invalid'],
        [erastusLogin, 'e@example.invalid'],
    ]) {
        f.sql
            .prepare('INSERT INTO invitations(digest,email,expires_at) VALUES(?,?,?)')
            .run(await hash(key), email, Date.now() + 600000);
    }
    f.sql.prepare('UPDATE sessions SET expires_at=?').run(Date.now() + 3600000);
    const network = { offline: false, dropRevoke: false };
    const headersFile = readFileSync(new URL('../web/_headers', import.meta.url), 'utf8');
    const policy = headersFile.match(/Content-Security-Policy: ([^\n]+)/)?.[1] ?? "default-src 'self'";
    const server = createServer(async (req, res) => {
        if ('http://' + req.headers.host !== origin()) {
            res.writeHead(403);
            res.end();
            return;
        }
        const path = req.url ?? '/';
        if (network.offline && req.headers.authorization) {
            res.destroy();
            return;
        }
        if (!path.startsWith('/api/') && path !== '/mcp') {
            try {
                const asset = path === '/logo.svg' || /^\/assets\/[\w.-]+\.(?:css|js|svg|woff2)$/.test(path);
                const file = asset ? path.substring(1) : 'index.html';
                const bytes = readFileSync(resolve('bin/relay', file));
                const mime: Record<string, string> = {
                    js: 'text/javascript',
                    css: 'text/css',
                    html: 'text/html',
                    svg: 'image/svg+xml',
                    woff2: 'font/woff2',
                };
                res.writeHead(200, {
                    'content-security-policy': policy,
                    'referrer-policy': 'origin',
                    'x-content-type-options': 'nosniff',
                    'content-type': mime[file.split('.').at(-1) ?? 'html'],
                });
                res.end(bytes);
            } catch {
                res.writeHead(404);
                res.end();
            }
            return;
        }
        const chunks: Buffer[] = [];
        for await (const chunk of req) chunks.push(chunk);
        if (req.headers.cookie) req.headers.cookie = req.headers.cookie.replace('test-board=', '__Host-board=');
        const input = new Request(origin() + path, {
            method: req.method,
            headers: req.headers as Record<string, string>,
            body: chunks.length ? Buffer.concat(chunks) : undefined,
        });
        const response = worker ? await worker(input) : await handle(input, new Board(f.env, Date.now()));
        if (network.dropRevoke && path.endsWith('/revoke') && response.ok) {
            network.dropRevoke = false;
            res.destroy();
            return;
        }
        const headers = Object.fromEntries(response.headers);
        // The local-only test harness uses HTTP loopback, with no domain cookies.
        if (headers['set-cookie'])
            headers['set-cookie'] = headers['set-cookie']
                .replace('; Secure', '')
                .replace('__Host-board=', 'test-board=');
        res.writeHead(response.status, headers);
        res.end(Buffer.from(await response.arrayBuffer()));
    });
    await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
    const info = server.address();
    if (typeof info !== 'object' || !info) throw new Error('No local socket');
    f.env.ORIGIN += ':' + info.port;
    return { f, network, server, invite, login, erastusLogin, origin: origin() };
}

if (process.argv.includes('--test-parent')) {
    const { f, server, origin } = await listen();
    process.stdout.write(JSON.stringify({ origin, amisha: f.amisha.cookie, erastus: f.erastus.cookie }) + '\n');
    process.stdin.resume();
    process.stdin.on('end', () => {
        server.closeAllConnections();
        server.close();
    });
}
