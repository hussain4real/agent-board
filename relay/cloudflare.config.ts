import { assets, pilotEnvironment } from './hosting.ts';
// The standalone helper and offline tests do not require the hosted build toolchain.
const configModule = 'cf/config';
const { bindings, defineConfig, triggers } = await import(configModule);

// This project deliberately has no public route and no resource auto-provisioning.
// Hosted qualification requires the isolated pilot's existing database ID.
export default defineConfig(() => {
    const { database, origin, generation } = pilotEnvironment(process.env);
    return {
        worker: {
            name: 'agent-board-pilot',
            entrypoint: './worker/index.ts',
            compatibilityDate: '2026-12-23',
            workersDev: false,
            previewUrls: false,
            assets,
            env: {
                DB: bindings.d1({ id: database }),
                WORKSPACE: bindings.text('pilot-locomart'),
                ORIGIN: bindings.text(origin),
                GENERATION: bindings.text(generation),
                METRICS: bindings.text('on'),
            },
            observability: {
                enabled: true,
                redactQueryString: true,
                logs: { enabled: true, invocationLogs: false },
                traces: { enabled: false },
            },
            triggers: [triggers.scheduled({ schedule: '* * * * *' })],
        },
    };
});
