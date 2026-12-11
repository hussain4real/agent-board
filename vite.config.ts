import inertia from '@inertiajs/vite';
import tailwindcss from '@tailwindcss/vite';
import { wgslVitePlugin } from '@vgpu/wgsl/loader-vite';
import react from '@vitejs/plugin-react';
import laravel from 'laravel-vite-plugin';
import { defineConfig, lazyPlugins, loadEnv } from 'vite-plus';

export default defineConfig(({ mode }) => {
    const env = loadEnv(mode, process.cwd(), 'VITE_');
    const devHost = env.VITE_DEV_HOST?.trim() || 'localhost';
    const detectTls = devHost !== 'localhost' ? devHost : false;

    return {
        lint: {
            ignorePatterns: ['public/**', 'bootstrap/ssr/**', 'storage/**', 'docs/**'],
            options: { denyWarnings: true, typeAware: true, typeCheck: true },
        },
        fmt: {
            printWidth: 120,
            tabWidth: 4,
            singleQuote: true,
            ignorePatterns: ['**/*.md', 'resources/views/**', 'docs/**'],
        },
        plugins: lazyPlugins(() => [
            laravel({
                input: ['resources/css/app.css', 'resources/js/app.tsx'],
                refresh: false,
                detectTls,
            }),
            inertia(),
            react(),
            tailwindcss(),
            wgslVitePlugin(),
        ]),
        server: {
            host: devHost,
            watch: { ignored: ['**/storage/**'] },
        },
    };
});
