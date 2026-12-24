import { createHash } from 'node:crypto';
import { lstatSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { verifyManifest } from './manifest.ts';

// Only include files named in this workspace's signed manifest. The staged
// directory is an input to a later hosted build and could have changed.
export async function releaseAssets(
    dir: string,
    origin: string,
    key: string,
    emit: (name: string, bytes: Buffer) => void,
) {
    if (!lstatSync(dir).isDirectory()) throw new Error('Missing downloads.');
    const read = (name: string, limit: number) => {
        const path = join(dir, name);
        const info = lstatSync(path);
        if (!info.isFile() || info.size > limit) throw new Error('Invalid download.');
        return readFileSync(path);
    };
    const envelope = read('manifest.json', 65536);
    const manifest = await verifyManifest(envelope.toString('utf8'), origin, key);
    for (const f of manifest.files) {
        const bytes = read(f.filename, f.bytes);
        if (bytes.length !== f.bytes || createHash('sha256').update(bytes).digest('hex') !== f.sha256)
            throw new Error('Changed download.');
        emit(f.filename, bytes);
    }
    emit('manifest.json', envelope);
}
