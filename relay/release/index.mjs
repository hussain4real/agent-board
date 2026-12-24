import { createHash } from 'node:crypto';
import {
    cpSync,
    existsSync,
    lstatSync,
    mkdtempSync,
    readdirSync,
    readFileSync,
    renameSync,
    rmSync,
    writeFileSync,
} from 'node:fs';
import { join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { checkManifest, maxFile, packageName, verifyManifest } from './manifest.ts';

// Two local steps around an external signing ceremony. The raw private key
// never enters the workspace. Publishing the resulting assets is separate.
process.chdir(fileURLToPath(new URL('../../', import.meta.url)));
const { BOARD_RELEASE_VERSION: version, BOARD_RELEASE_ORIGIN: origin, VITE_BOARD_RELEASE_KEY: key } = process.env;
if (!/^\d{1,5}(\.\d{1,5}){2}$/.test(version ?? '') || !key || !origin)
    throw new Error('Set the version, HTTPS origin and pinned public key.');
const root = resolve('bin/releases', version);
const payloadPath = join(root, 'manifest.payload');
const dirs = readdirSync(root)
    .filter((d) => /^(darwin|windows|linux)-(arm64|amd64)$/.test(d))
    .sort();
const files = [];
for (const dir of dirs) {
    const build = JSON.parse(readFileSync(join(root, dir, 'build.json'), 'utf8'));
    const { os, arch, minimum } = build;
    if (build.origin !== origin || build.version !== version || build.key !== key || dir !== os + '-' + arch)
        throw new Error('Mismatched build.');
    for (const kind of ['cli', 'desktop']) {
        const filename = packageName({ kind, os, arch }, version);
        const path = join(root, dir, filename);
        const info = lstatSync(path);
        if (!info.isFile() || !info.size || info.size > maxFile) throw new Error('Invalid package.');
        const sha256 = createHash('sha256').update(readFileSync(path)).digest('hex');
        files.push({ os, arch, kind, filename, minimum, sha256, bytes: info.size });
    }
}
if (process.argv[2] === '--prepare') {
    const now = Date.now();
    const manifest = checkManifest(
        { version, origin, protocol: 1, issued_at: now, expires_at: now + 14 * 86400000, files },
        origin,
        now,
    );
    writeFileSync(payloadPath, JSON.stringify(manifest), { flag: 'wx' });
    console.log(
        'Review the package list and sign the exact manifest.payload bytes with the external Ed25519 release key.',
    );
} else if (process.argv[2] === '--verify') {
    const envelope = JSON.stringify({
        payload: readFileSync(payloadPath).toString('base64url'),
        signature: readFileSync(join(root, 'manifest.sig')).toString('base64url'),
    });
    const manifest = await verifyManifest(envelope, origin, key);
    if (manifest.version !== version || JSON.stringify(manifest.files) !== JSON.stringify(files))
        throw new Error('Files changed after signing.');
    const web = resolve('bin/relay');
    if (!existsSync(join(web, 'index.html')) || existsSync(join(web, 'downloads')))
        throw new Error('Build clean hosted assets first.');
    const temp = mkdtempSync(join(web, '.verified-'));
    try {
        for (const f of files) {
            const dest = join(temp, f.filename);
            cpSync(join(root, f.os + '-' + f.arch, f.filename), dest);
            if (createHash('sha256').update(readFileSync(dest)).digest('hex') !== f.sha256)
                throw new Error('Unexpected package hash.');
        }
        writeFileSync(join(temp, 'manifest.json'), envelope);
        renameSync(temp, join(web, 'downloads'));
    } finally {
        rmSync(temp, { recursive: true, force: true });
    }
    console.log('Verified local downloads directory. Nothing was published.');
} else throw new Error('Use --prepare or --verify.');
