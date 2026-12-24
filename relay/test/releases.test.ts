import { mkdirSync, mkdtempSync, rmSync, copyFileSync, writeFileSync, readFileSync, existsSync } from 'node:fs';
import { resolve, join } from 'node:path';
import { spawnSync } from 'node:child_process';
import { createHash, generateKeyPairSync, sign } from 'node:crypto';
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { pilotEnvironment } from '../hosting.ts';
import { releaseAssets } from '../release/assets.ts';
import { command } from '../web/download.ts';
import { verifyManifest, verifiedBytes, packageName, type Manifest, type Download } from '../release/manifest.ts';

const now = Date.now();
const origin = 'https://pilot.example.org';
const { publicKey, privateKey } = generateKeyPairSync('ed25519');
const key = publicKey.export({ format: 'jwk' }).x!;
const data = Buffer.from('demo file');
const file: Download = {
    os: 'linux',
    arch: 'arm64',
    kind: 'cli',
    filename: 'agent-board-1.2.3-linux-arm64',
    minimum: '6.1',
    bytes: data.length,
    sha256: createHash('sha256').update(data).digest('hex'),
};
const manifest: Manifest = {
    protocol: 1,
    version: '1.2.3',
    origin,
    issued_at: now,
    expires_at: now + 1_000_000,
    files: [file],
};
function signed(overrides: Partial<Manifest> = {}) {
    const payload = Buffer.from(JSON.stringify({ ...manifest, ...overrides }));
    return JSON.stringify({
        payload: payload.toString('base64url'),
        signature: sign(null, payload, privateKey).toString('base64url'),
    });
}

void test('downloads require a current signed release for this origin and protocol', async () => {
    assert.deepEqual(await verifyManifest(signed(), origin, key, now), manifest);
    const changed = JSON.parse(signed());
    changed.payload = JSON.parse(signed({ version: '1.3.1' })).payload;
    await assert.rejects(verifyManifest(JSON.stringify(changed), origin, key, now));
    await assert.rejects(verifyManifest(signed(), origin, '', now));
    for (const overrides of [
        { origin: 'https://other.example.org' },
        { protocol: 2 },
        { expires_at: now },
        { issued_at: now + 100_000 },
        { files: [file, file] },
        { files: [{ ...file, filename: "cli'; echo unwanted" }] },
        { files: [{ ...file, filename: '..' }] },
        { files: [{ ...file, minimum: '1; echo' }] },
        { files: [{ ...file, bytes: 25 * 1024 * 1024 + 1 }] },
    ]) {
        await assert.rejects(verifyManifest(signed(overrides), origin, key, now));
    }
    assert.deepEqual(Buffer.from(await verifiedBytes(new Response(data), file)), data);
    for (const res of [
        new Response('changed!!'),
        new Response('longer contents'),
        new Response('short'),
        new Response(data, { status: 404 }),
    ]) {
        await assert.rejects(verifiedBytes(res, file));
    }
});
void test('all six platform and processor pairs have distinct desktop and CLI artifacts and a pinned command', async () => {
    const files: Download[] = [];
    for (const os of ['windows', 'darwin', 'linux'] as const)
        for (const arch of ['amd64', 'arm64'] as const) {
            for (const kind of ['cli', 'desktop'] as const) {
                const f = { ...file, os, arch, kind, filename: packageName({ os, arch, kind }, manifest.version) };
                files.push(f);
                if (kind === 'cli') {
                    const text = command(origin, f);
                    assert.ok(text.includes(origin + '/downloads/' + f.filename));
                    assert.ok(text.includes(f.sha256));
                    assert.ok(text.includes('setup --url'));
                    assert.ok(
                        text.includes(
                            os === 'darwin' ? 'codesign' : os === 'windows' ? 'Get-AuthenticodeSignature' : 'sha256sum',
                        ),
                    );
                }
            }
        }
    assert.equal((await verifyManifest(signed({ files }), origin, key, now)).files.length, 12);
    assert.equal(command(origin), `board setup --url ${origin}`);
    assert.equal(command('https://another.example.org;something'), '');
});
void test('the signing pipeline stages exactly the reviewed files, with no partial staging after modification', async (t) => {
    mkdirSync('bin', { recursive: true });
    const work = mkdtempSync(resolve('bin/signing-'));
    t.after(() => rmSync(work, { recursive: true, force: true }));
    const scripts = join(work, 'relay/release');
    const tree = join(work, 'bin/releases', manifest.version);
    const web = join(work, 'bin/relay');
    mkdirSync(scripts, { recursive: true });
    mkdirSync(web, { recursive: true });
    writeFileSync(join(web, 'index.html'), 'test');
    writeFileSync(join(work, 'package.json'), '{"type":"module"}');
    for (const name of ['index.mjs', 'manifest.ts', 'build.mjs']) {
        copyFileSync(resolve('relay/release', name), join(scripts, name));
    }
    for (const os of ['linux', 'darwin', 'windows'] as const)
        for (const arch of ['arm64', 'amd64'] as const) {
            const dir = join(tree, os + '-' + arch);
            mkdirSync(dir, { recursive: true });
            writeFileSync(
                join(dir, 'build.json'),
                JSON.stringify({ os, arch, key, origin, version: manifest.version, minimum: '6.1' }),
            );
            for (const kind of ['cli', 'desktop'] as const)
                writeFileSync(join(dir, packageName({ os, arch, kind }, manifest.version)), data);
        }
    const run = (mode: string, script = 'index.mjs') =>
        spawnSync(process.execPath, [join(scripts, script), mode], {
            cwd: work,
            encoding: 'utf8',
            env: {
                PATH: process.env.PATH,
                SystemRoot: process.env.SystemRoot,
                BOARD_RELEASE_VERSION: manifest.version,
                BOARD_RELEASE_ORIGIN: origin,
                VITE_BOARD_RELEASE_KEY: key,
                BOARD_RELEASE_MINIMUM: '6.2',
            },
        });
    assert.match(run('--package', 'build.mjs').stderr, /Release metadata differs/);
    assert.equal(run('--prepare').status, 0);
    assert.notEqual(run('--prepare').status, 0);
    const payload = readFileSync(join(tree, 'manifest.payload'));
    writeFileSync(join(tree, 'manifest.sig'), sign(null, payload, privateKey));
    const target = join(tree, 'linux-arm64', file.filename);
    writeFileSync(target, 'different');
    assert.notEqual(run('--verify').status, 0);
    const downloads = join(web, 'downloads');
    assert.ok(!existsSync(downloads));
    writeFileSync(target, data);
    assert.equal(run('--verify').status, 0);
    const verified = await verifyManifest(readFileSync(join(downloads, 'manifest.json'), 'utf8'), origin, key);
    assert.equal(verified.files.length, 12);
    for (const asset of verified.files) assert.deepEqual(readFileSync(join(downloads, asset.filename)), data);
    assert.notEqual(run('--verify').status, 0);
    const included: string[] = [];
    writeFileSync(join(downloads, 'secret.env'), 'never include');
    await releaseAssets(downloads, origin, key, (name) => included.push(name));
    assert.deepEqual(included, [...verified.files.map((file) => file.filename), 'manifest.json']);
    await assert.rejects(releaseAssets(downloads, 'https://other.test', key, () => {}));
    writeFileSync(join(downloads, file.filename), 'corrupt');
    await assert.rejects(releaseAssets(downloads, origin, key, () => {}));
});

void test('hosted builds require an explicit pilot with a canonical HTTPS origin, generation and database', () => {
    const env = {
        BOARD_CF_BUILD: 'pilot',
        BOARD_PILOT_ORIGIN: origin,
        BOARD_PILOT_DATABASE: crypto.randomUUID(),
        BOARD_PILOT_GENERATION: '2',
    };
    assert.equal(pilotEnvironment(env).origin, origin);
    for (const changes of [
        { BOARD_CF_BUILD: 'production' },
        { BOARD_PILOT_ORIGIN: 'http://other.example.org' },
        { BOARD_PILOT_ORIGIN: origin + '/path' },
        { BOARD_PILOT_DATABASE: '' },
        { BOARD_PILOT_GENERATION: '0' },
    ]) {
        assert.throws(() => pilotEnvironment({ ...env, ...changes }));
    }
});
