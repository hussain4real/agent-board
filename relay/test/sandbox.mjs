import { createRequire } from 'node:module';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { assets } from '../hosting.ts';
import { listen } from './server.ts';
import { fixture } from './local.ts';

// Optional native workerd integration. Use installed tools only, with no
// connection to a Cloudflare account or a shared development database.
const require = createRequire(import.meta.url);
const { Miniflare, convertV4MiniflareOptions = (options) => options } = require('miniflare');
const { build } = require('esbuild');
export const origin = 'https://pilot.invalid';
export function statements(sql) {
    const queries = [];
    let statement = '';
    for (const line of sql.split('\n')) {
        if (!line.trim() || line.trimStart().startsWith('--')) continue;
        statement += line + '\n';
        if (!line.endsWith(';')) continue;
        if (statement.startsWith('CREATE TRIGGER') && !line.endsWith('END;')) continue;
        queries.push(statement.trim());
        statement = '';
    }
    assert.equal(statement, '');
    return queries;
}
export async function sandbox(t, prepare = () => Promise.resolve(), directory, source) {
    const seed = source ?? (await fixture());
    if (prepare) await prepare(seed);
    const { outputFiles } = await build({
        entryPoints: ['relay/worker/index.ts'],
        bundle: true,
        format: 'esm',
        write: false,
        target: 'es2024',
    });
    const mf = new Miniflare(
        convertV4MiniflareOptions({
            script: outputFiles[0].text,
            modules: true,
            host: '127.0.0.1',
            port: 0,
            cf: false,
            compatibilityDate: '2026-11-29',
            ...(directory
                ? {
                      assets: {
                          directory,
                          run_worker_first: assets.runWorkerFirst,
                          routerConfig: { has_user_worker: true },
                          assetConfig: { not_found_handling: assets.notFoundHandling },
                      },
                  }
                : {}),
            d1Databases: ['DB'],
            bindings: { WORKSPACE: seed.env.WORKSPACE, GENERATION: '1', ORIGIN: seed.env.ORIGIN },
        }),
    );
    t.after(async () => {
        await mf.dispose();
        seed.sql.close();
    });
    const db = await mf.getD1Database('DB');
    const dir = new URL('../migrations/', import.meta.url);
    for (const f of readdirSync(dir)
        .filter((f) => f.endsWith('.sql'))
        .sort()) {
        const sql = readFileSync(new URL(f, dir), 'utf8');
        await db.batch(statements(sql).map((query) => db.prepare(query)));
    }
    if (!prepare) return { db, mf, seed };
    const inserts = [];
    for (const table of [
        'workspace',
        'users',
        'identities',
        'projects',
        'channels',
        'threads',
        'sessions',
        'invitations',
        'pairings',
        'devices',
        'grants',
        'routes',
        'allowed',
    ]) {
        const rows = seed.sql.prepare(`SELECT * FROM ${table}`).all();
        for (const row of rows) {
            if (table === 'sessions') row.expires_at = Date.now() + 600000;
            inserts.push(
                db
                    .prepare(
                        `INSERT INTO ${table} VALUES (${Object.keys(row)
                            .map(() => '?')
                            .join(',')})`,
                    )
                    .bind(...Object.values(row)),
            );
        }
    }
    await db.batch(inserts);
    return { db, mf, seed };
}
// Run the same Go helper tests through the actual Worker fetch handler and
// local D1 binding. No Cloudflare credentials or deployable routes are used.
if (process.argv.includes('--workerd-parent')) {
    let dispatch;
    const {
        f,
        server,
        origin: local,
    } = await listen((req) => (dispatch ? dispatch(req) : Promise.resolve(new Response(null, { status: 503 }))));
    let close;
    try {
        const { mf } = await sandbox(
            {
                after: (fn) => {
                    close = fn;
                },
            },
            undefined,
            undefined,
            f,
        );
        dispatch = async (req) =>
            mf.dispatchFetch(req.url, {
                method: req.method,
                headers: req.headers,
                body: req.body ? new Uint8Array(await req.arrayBuffer()) : undefined,
            });
        process.stdout.write(
            JSON.stringify({ origin: local, amisha: f.amisha.cookie, erastus: f.erastus.cookie }) + '\n',
        );
        for await (const _ of process.stdin) {
            /* pipe closure ends the test */
        }
    } finally {
        server.closeAllConnections();
        server.close();
        await close?.();
    }
}
