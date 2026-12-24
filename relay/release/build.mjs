import { execFileSync } from 'node:child_process';
import {
    cpSync,
    existsSync,
    mkdirSync,
    mkdtempSync,
    rmSync,
    statSync,
    lstatSync,
    readFileSync,
    writeFileSync,
} from 'node:fs';
import { join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { maxFile, packageName } from './manifest.ts';

// This command produces local artifacts only. Native signatures, notarization
// and approval of the final hashes belong to the controlled release environment.
const root = fileURLToPath(new URL('../../', import.meta.url));
process.chdir(root);
const [mode = '--check', ...targets] = process.argv.slice(2);
const host = process.platform === 'win32' ? 'windows' : process.platform;
const arch = process.arch === 'x64' ? 'amd64' : process.arch;
const check = mode === '--check';
const valid = ['darwin', 'linux', 'windows'].flatMap((os) => ['amd64', 'arm64'].map((cpu) => os + '/' + cpu));
if (!check && mode !== '--build' && mode !== '--package') throw new Error('Expected --check, --build or --package.');
if (!check && targets.length) throw new Error('Build releases on the target platform.');
const list = targets.length
    ? targets
    : check
      ? valid.filter((t) => host === 'darwin' || !t.startsWith('darwin/'))
      : [host + '/' + arch];
if (!list.length || !list.every((t) => valid.includes(t))) throw new Error('Choose a supported os/arch.');
const {
    BOARD_RELEASE_VERSION: version,
    BOARD_RELEASE_ORIGIN: origin,
    VITE_BOARD_RELEASE_KEY: key,
    BOARD_RELEASE_MINIMUM: minimum,
} = process.env;
if (
    !check &&
    (!/^https:\/\/[a-z0-9.-]+$/.test(origin ?? '') ||
        new URL(origin).origin !== origin ||
        !/^[a-zA-Z0-9_-]{43}$/.test(key ?? '') ||
        !/^\d{1,5}(\.\d{1,5}){2}$/.test(version ?? '') ||
        !/^\d{1,5}(\.\d{1,5}){1,2}$/.test(minimum ?? ''))
) {
    throw new Error('Expected release origin, version, public key and tested minimum OS version.');
}
const run = (exe, args, options = {}) => execFileSync(exe, args, { stdio: 'inherit', ...options });
const embedded = resolve('cmd/board/ui');
const assets = resolve('bin/relay');
const macBundle = 'Agent Board.app';
const releaseDir = resolve('bin/releases');
mkdirSync(releaseDir, { recursive: true });
const output = check ? mkdtempSync(join(releaseDir, 'check-')) : join(releaseDir, version);
function build(os, cpu, dir) {
    const platform = { os, arch: cpu };
    const cli = join(dir, packageName({ ...platform, kind: 'cli' }, version ?? '0.0.0'));
    const graphical = join(dir, 'agent-board-desktop' + (os === 'windows' ? '.exe' : ''));
    if (existsSync(cli) || existsSync(graphical)) throw new Error('Use a fresh build directory.');
    const env = { ...process.env, GOOS: os, GOARCH: cpu, CGO_ENABLED: os === 'darwin' ? '1' : '0', GOFLAGS: '' };
    const flags = check
        ? []
        : [
              '-X main.workspaceOrigin=' + origin,
              '-X main.releaseVersion=' + version,
              '-X main.releasePublicKey=' + key,
              '-X main.minimumSystem=' + minimum,
          ];
    function compile(path, extra = []) {
        run(
            'go',
            [
                'build',
                '-mod=readonly',
                '-trimpath',
                '-buildvcs=false',
                '-tags=board_desktop',
                '-ldflags',
                ['-s', '-w', ...flags, ...extra].join(' '),
                '-o',
                path,
                './cmd/board',
            ],
            { env },
        );
        const size = statSync(path).size;
        console.log(os, cpu, extra.length ? 'window' : 'helper', size, 'bytes');
        if (size > maxFile) throw new Error('Helper exceeds the maximum static file size.');
    }
    compile(cli);
    if (os === 'windows') compile(graphical, ['-H=windowsgui']);
    else if (!check) cpSync(cli, graphical);
    if (check) return;
    if (os === 'darwin') {
        const contents = join(dir, macBundle, 'Contents');
        mkdirSync(join(contents, 'MacOS'), { recursive: true });
        cpSync(graphical, join(contents, 'MacOS', 'agent-board-desktop'));
        writeFileSync(
            join(contents, 'Info.plist'),
            `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>CFBundleExecutable</key><string>agent-board-desktop</string>
<key>CFBundleIdentifier</key><string>com.agentboard.desktop</string>
<key>CFBundleName</key><string>Agent Board</string>
<key>CFBundleVersion</key><string>${version}</string>
<key>CFBundleShortVersionString</key><string>${version}</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>LSMinimumSystemVersion</key><string>${minimum}</string>
</dict></plist>\n`,
        );
    }
    writeFileSync(join(dir, 'build.json'), JSON.stringify({ origin, version, minimum, key, ...platform }));
}
function pack(os, cpu, dir) {
    const name = (kind) => packageName({ os, arch: cpu, kind }, version);
    const desktop = name('desktop');
    const metadata = JSON.parse(readFileSync(join(dir, 'build.json'), 'utf8'));
    if (
        metadata.os !== os ||
        metadata.arch !== cpu ||
        metadata.minimum !== minimum ||
        metadata.version !== version ||
        metadata.origin !== origin ||
        metadata.key !== key
    )
        throw new Error('Release metadata differs from the built helper.');
    for (const path of [
        name('cli'),
        os === 'darwin'
            ? join(macBundle, 'Contents', 'MacOS', 'agent-board-desktop')
            : 'agent-board-desktop' + (os === 'windows' ? '.exe' : ''),
    ]) {
        const stat = lstatSync(join(dir, path));
        if (!stat.isFile() || !stat.size || stat.size > maxFile) throw new Error('Invalid native build.');
    }
    const options = { cwd: dir };
    if (existsSync(join(dir, desktop))) throw new Error('Package already exists.');
    if (os === 'darwin') {
        for (const path of [name('cli'), macBundle]) {
            run('codesign', ['--verify', '--strict', path], options);
            run('spctl', ['--assess', '--type', 'execute', path], options);
        }
        run('xcrun', ['stapler', 'validate', macBundle], options);
        run('ditto', ['-c', '-k', '--keepParent', macBundle, desktop], options);
    } else if (os === 'windows') {
        for (const path of [name('cli'), 'agent-board-desktop.exe']) run('signtool', ['verify', '/pa', path], options);
        run(
            'iscc',
            [
                '/O' + dir,
                '/DSource=' + dir,
                '/DVersion=' + version,
                '/DOutput=' + desktop.slice(0, -4),
                '/DCpu=' + (cpu === 'amd64' ? 'x64compatible' : 'arm64'),
                resolve('relay/release/desktop.iss'),
            ],
            options,
        );
        console.log('Sign the installer and verify its Authenticode signature before indexing.');
    } else {
        run(
            'tar',
            [
                '--sort=name',
                '--owner=0',
                '--group=0',
                '--numeric-owner',
                '--mtime=@0',
                '-czf',
                desktop,
                'agent-board-desktop',
            ],
            options,
        );
    }
    if (statSync(join(dir, desktop)).size > maxFile)
        throw new Error('Desktop package exceeds the maximum static file size.');
}

let ownAssets = false;
try {
    if (mode !== '--package') {
        if (!existsSync(join(assets, 'index.html')) || existsSync(join(assets, 'downloads')))
            throw new Error('Build clean web assets first.');
        mkdirSync(embedded);
        ownAssets = true;
        for (const file of ['index.html', 'assets', 'logo.svg'])
            cpSync(join(assets, file), join(embedded, file), { recursive: true });
    }
    for (const target of list) {
        const [os, cpu] = target.split('/');
        const dir = join(output, os + '-' + cpu);
        if (mode === '--package') pack(os, cpu, dir);
        else {
            mkdirSync(dir, { recursive: true });
            build(os, cpu, dir);
        }
    }
} finally {
    if (ownAssets) rmSync(embedded, { recursive: true, force: true });
    if (check) rmSync(output, { recursive: true, force: true });
}
