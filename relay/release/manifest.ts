export type Platform = 'darwin' | 'windows' | 'linux';
export type Download = {
    os: Platform;
    arch: 'amd64' | 'arm64';
    kind: 'cli' | 'desktop';
    filename: string;
    minimum: string;
    sha256: string;
    bytes: number;
};
export type Manifest = {
    version: string;
    protocol: number;
    origin: string;
    issued_at: number;
    expires_at: number;
    files: Download[];
};
export const maxFile = 25 * 1024 * 1024;
const day = 86_400_000;
const invalid = () => new Error('Unverified Agent Board release.');
function decode(value: string) {
    if (typeof value !== 'string' || !/^[a-zA-Z0-9_-]+$/.test(value)) throw invalid();
    return Uint8Array.from(atob(value.replaceAll('-', '+').replaceAll('_', '/')), (c) => c.charCodeAt(0));
}
export function packageName(file: Pick<Download, 'os' | 'arch' | 'kind'>, version: string) {
    const desktop = file.kind === 'desktop';
    const extension = file.os === 'windows' ? '.exe' : !desktop ? '' : file.os === 'darwin' ? '.zip' : '.tar.gz';
    return `agent-board-${desktop ? 'desktop-' : ''}${version}-${file.os}-${file.arch}${extension}`;
}
export function checkManifest(m: Manifest, origin: string, now: number) {
    if (
        !/^https:\/\/[a-z0-9.-]+$/.test(origin) ||
        new URL(origin).origin !== origin ||
        origin !== m.origin ||
        m.protocol !== 1 ||
        typeof m.version !== 'string' ||
        !/^(?:0|[1-9]\d{0,4})(?:\.(?:0|[1-9]\d{0,4})){2}$/.test(m.version) ||
        !Number.isSafeInteger(m.issued_at) ||
        !Number.isSafeInteger(m.expires_at) ||
        m.issued_at > now + 60_000 ||
        m.expires_at <= now ||
        m.expires_at <= m.issued_at ||
        m.expires_at - m.issued_at > 30 * day ||
        !Array.isArray(m.files) ||
        !m.files.length ||
        m.files.length > 12
    )
        throw invalid();
    const seen = new Set<string>();
    for (const f of m.files) {
        if (
            !['darwin', 'windows', 'linux'].includes(f.os) ||
            !['amd64', 'arm64'].includes(f.arch) ||
            !['cli', 'desktop'].includes(f.kind) ||
            f.filename !== packageName(f, m.version) ||
            seen.has(f.filename) ||
            typeof f.sha256 !== 'string' ||
            !/^[a-f0-9]{64}$/.test(f.sha256) ||
            !Number.isSafeInteger(f.bytes) ||
            f.bytes <= 0 ||
            f.bytes > maxFile ||
            typeof f.minimum !== 'string' ||
            !/^\d{1,5}(?:\.\d{1,5}){1,2}$/.test(f.minimum)
        )
            throw invalid();
        seen.add(f.filename);
    }
    return m;
}

export async function verifyManifest(raw: string, origin: string, publicKey: string, now = Date.now()) {
    if (raw.length > 65536) throw invalid();
    const { payload, signature } = JSON.parse(raw);
    const key = await crypto.subtle.importKey('raw', decode(publicKey), 'Ed25519', false, ['verify']);
    const bytes = decode(payload);
    if (!(await crypto.subtle.verify('Ed25519', key, decode(signature), bytes))) throw invalid();
    return checkManifest(JSON.parse(new TextDecoder('utf-8', { fatal: true }).decode(bytes)), origin, now);
}

export async function verifiedBytes(res: Response, file: Download) {
    if (!res.ok || res.redirected || !res.body) throw invalid();
    const data = new Uint8Array(file.bytes);
    const reader = res.body.getReader();
    let offset = 0;
    for (;;) {
        const chunk = await reader.read();
        if (chunk.done) break;
        if (offset + chunk.value.byteLength > data.length) {
            await reader.cancel();
            throw invalid();
        }
        data.set(chunk.value, offset);
        offset += chunk.value.byteLength;
    }
    if (offset !== data.length) throw invalid();
    const hash = await crypto.subtle.digest('SHA-256', data);
    if (Array.from(new Uint8Array(hash), (b) => b.toString(16).padStart(2, '0')).join('') !== file.sha256)
        throw invalid();
    return data;
}
