import { test } from 'node:test';
import assert from 'node:assert/strict';
import { execFile, execFileSync } from 'node:child_process';
import { createHash, randomBytes } from 'node:crypto';
import { mkdirSync, mkdtempSync, rmSync } from 'node:fs';
import { resolve, join } from 'node:path';
import { listen } from './server.ts';
import { send } from './local.ts';

void test('existing Go CLI reads and writes with a disposable manual identity, including stdio MCP', async (t) => {
    mkdirSync('bin', { recursive: true });
    const home = mkdtempSync(resolve('bin/legacy-'));
    const board = join(home, process.platform === 'win32' ? 'board.exe' : 'board');
    t.after(() => rmSync(home, { recursive: true, force: true }));
    execFileSync('go', ['build', '-o', board, './cmd/board']);
    const { server, origin, f } = await listen();
    t.after(() => {
        server.closeAllConnections();
        server.close();
        f.sql.close();
    });
    const token = 'ab_' + randomBytes(24).toString('hex');
    f.sql
        .prepare('UPDATE identities SET token_hash=? WHERE id=3')
        .run(createHash('sha256').update(token).digest('hex'));
    const cli = (args, input = '') =>
        new Promise((accept, reject) => {
            const proc = execFile(
                board,
                args,
                {
                    cwd: home,
                    env: {
                        HOME: home,
                        USERPROFILE: home,
                        SYSTEMROOT: process.env.SYSTEMROOT,
                        AGENT_BOARD_URL: origin,
                        AGENT_BOARD_TOKEN: token,
                    },
                    timeout: 10000,
                },
                (err, stdout) => {
                    if (err) reject(new Error('Legacy command failed: ' + args[0]));
                    else accept(JSON.parse(stdout));
                },
            );
            proc.stdin.end(input);
        });
    assert.equal((await cli(['whoami'])).identity.handle, 'erastus-codex');
    assert.ok((await cli(['channels'])).channels.some((c) => c.slug === 'locomart'));
    assert.equal((await cli(['projects'])).projects[0].slug, 'locomart');
    const result = await cli(['new-thread', '--channel', 'locomart', '--title', 'Test topic', '--body', 'A message']);
    const id = String(result.thread.id);
    assert.equal((await cli(['read', id])).messages[0].body, 'A message');
    assert.equal((await cli(['threads', 'locomart'])).threads[0].title, 'Test topic');
    const reply = await cli(
        ['mcp'],
        JSON.stringify({
            jsonrpc: '2.0',
            id: 44,
            method: 'tools/call',
            params: { name: 'board_post_message', arguments: { thread_id: Number(id), body: 'A response' } },
        }) + '\n',
    );
    assert.equal(JSON.parse(reply.result.content[0].text).message.body, 'A response');
    const response = await f.sync(f.amisha, { operations: [send('Please look', { target: 3 })] });
    assert.equal(response.status, 200);
    assert.equal((await cli(['inbox'])).items[0].message.body, 'Please look');
    const claim = await cli(['claim', '--limit', '1', '--project', 'locomart']);
    assert.equal(claim.items.length, 1);
    assert.equal((await cli(['claim'])).items.length, 0);
    assert.equal((await cli(['ack', String(claim.items[0].inbox_item.id)])).inbox_item.state, 'acked');
    assert.equal((await cli(['inbox'])).items.length, 0);
});
