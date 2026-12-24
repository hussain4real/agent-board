import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import react from '@vitejs/plugin-react';
import { defineConfig } from 'vite-plus';
import { pilotEnvironment } from './hosting.ts';
import { releaseAssets } from './release/assets.ts';

// The ordinary build is also bundled in the desktop binary. The hosted build
// uses Cloudflare's own output directories and reads only verified downloads.
const cfPlugin = '@cloudflare/vite-plugin';
export default defineConfig(async () => {
    const pilot = process.env.BOARD_CF_BUILD === 'pilot' ? pilotEnvironment(process.env) : undefined;
    return {
        root: fileURLToPath(new URL('.', import.meta.url)),
        envDir: false,
        publicDir: false,
        plugins: [
            react(),
            ...(pilot ? [(await import(cfPlugin)).cloudflare()] : []),
            {
                name: 'agent-board-assets',
                applyToEnvironment(env) {
                    return env.name === 'client';
                },
                async generateBundle() {
                    const emit = (fileName: string, source: Buffer) => {
                        this.emitFile({ type: 'asset', fileName, source });
                    };
                    emit('_headers', readFileSync(new URL('./web/_headers', import.meta.url)));
                    emit('logo.svg', readFileSync(new URL('../public/logo.svg', import.meta.url)));
                    const key = process.env.VITE_BOARD_RELEASE_KEY;
                    if (pilot && key) {
                        const dir = fileURLToPath(new URL('../bin/relay/downloads', import.meta.url));
                        await releaseAssets(dir, pilot.origin, key, (name, bytes) => emit('downloads/' + name, bytes));
                    }
                },
            },
        ],
        build: pilot ? {} : { outDir: fileURLToPath(new URL('../bin/relay', import.meta.url)), emptyOutDir: true },
    };
});
