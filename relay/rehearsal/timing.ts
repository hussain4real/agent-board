import type { Platform } from '../release/manifest.ts';
import { vendors, type Vendor } from '../web/vendors.ts';

const platforms: Platform[] = ['darwin', 'linux', 'windows'];
const entries = ['prompt', 'terminal', 'desktop'] as const;
const phases = ['detection', 'download', 'sign_in', 'interaction'] as const;
const scenarios = ['all', 'locomart', 'delayed'] as const;
const outcomes = ['ready', 'blocked', 'timeout', 'uncertain', 'failed'] as const;
type Outcome = (typeof outcomes)[number];
type AgentSample = { vendor: Vendor; outcome: Outcome; ms: number };
export type Trial = {
    id: string;
    source: 'simulated' | 'native-clean' | 'native-existing';
    os: Platform;
    entry: (typeof entries)[number];
    scenario: (typeof scenarios)[number];
    before_ms: Record<(typeof phases)[number], number>;
    agents: AgentSample[];
};

function requireValue(value: unknown): asserts value {
    if (!value) throw new Error('Expected complete, anonymous timing records.');
}
function fields(value: unknown, keys: readonly string[]): asserts value is Record<string, unknown> {
    requireValue(!!value && typeof value === 'object' && !Array.isArray(value));
    requireValue(Object.keys(value).length === keys.length && keys.every((key) => Object.hasOwn(value, key)));
}
const validDuration = (n: unknown) => typeof n === 'number' && Number.isSafeInteger(n) && n >= 0 && n <= 86400000;

function readTrial(value: unknown): Trial {
    fields(value, ['id', 'source', 'os', 'entry', 'scenario', 'before_ms', 'agents']);
    requireValue(typeof value.id === 'string' && /^[a-f\d]{8}-(?:[a-f\d]{4}-){3}[a-f\d]{12}$/.test(value.id));
    requireValue(value.source === 'simulated' || value.source === 'native-clean' || value.source === 'native-existing');
    requireValue(
        platforms.some((os) => os === value.os) &&
            entries.some((entry) => entry === value.entry) &&
            scenarios.some((s) => s === value.scenario),
    );
    fields(value.before_ms, phases);
    requireValue(Object.values(value.before_ms).every(validDuration));
    const expected = new Set(vendors.filter((v) => value.scenario !== 'locomart' || v !== 'antigravity'));
    requireValue(Array.isArray(value.agents));
    for (const agent of value.agents) {
        fields(agent, ['vendor', 'outcome', 'ms']);
        const vendor = vendors.find((v) => v === agent.vendor);
        requireValue(
            vendor && expected.delete(vendor) && outcomes.some((o) => o === agent.outcome) && validDuration(agent.ms),
        );
        if (agent.outcome === 'ready') requireValue(agent.ms !== 0);
    }
    requireValue(!expected.size);
    return value as Trial;
}
const passed = (agent: AgentSample) => agent.outcome === 'ready' && agent.ms <= 60000;
function distribution(times: number[]) {
    const sorted = times.toSorted((a, b) => a - b);
    const n = sorted.length;
    return {
        median_ms: n ? (sorted[Math.floor((n - 1) / 2)] + sorted[Math.floor(n / 2)]) / 2 : null,
        p95_ms: n >= 20 ? sorted[Math.ceil(n * 0.95) - 1] : null,
    };
}
function statistics(trials: Trial[]) {
    const ready = trials.filter((r) => r.agents.every((a) => a.outcome === 'ready'));
    const within = trials.filter((r) => r.agents.every(passed)).length;
    return {
        runs: trials.length,
        completed: ready.length,
        within_60s: within,
        share: trials.length ? within / trials.length : null,
        ...distribution(ready.map((r) => Math.max(...r.agents.map((a) => a.ms)))),
        before: Object.fromEntries(phases.map((k) => [k, distribution(trials.map((t) => t.before_ms[k]))])),
        by_agent: Object.fromEntries(
            vendors.map((vendor) => {
                const samples = trials.flatMap((t) => t.agents.filter((a) => a.vendor === vendor));
                return [
                    vendor,
                    {
                        attempts: samples.length,
                        within_60s: samples.filter(passed).length,
                        ...distribution(samples.filter((a) => a.outcome === 'ready').map((a) => a.ms)),
                    },
                ];
            }),
        ),
        misses: trials.flatMap((t) =>
            t.agents.filter((a) => !passed(a)).map((a) => ({ id: t.id, entry: t.entry, os: t.os, ...a })),
        ),
    };
}

// Input order is the original run order, including failures. A warm rerun
// or a simulated reply can never replace the first clean, native observation.
export function summarize(input: unknown) {
    requireValue(Array.isArray(input));
    const trials = input.map(readTrial);
    requireValue(new Set(trials.map((t) => t.id)).size === trials.length);
    const clean = trials.filter((t) => t.source === 'native-clean');
    const ordinary = clean.filter((t) => t.scenario !== 'delayed');
    const matrix = platforms.flatMap((os) =>
        entries.flatMap((entry) => {
            const first = clean.find((t) => t.os === os && t.entry === entry && t.scenario === 'all');
            return vendors.map((vendor) => {
                const agent = first?.agents.find((a) => a.vendor === vendor);
                return {
                    os,
                    entry,
                    vendor,
                    first: agent?.outcome ?? 'missing',
                    ms: agent?.ms ?? null,
                    pass: !!agent && passed(agent),
                };
            });
        }),
    );
    const two = clean.filter((t) => t.scenario === 'locomart');
    const slow = clean.filter((t) => t.scenario === 'delayed');
    const delayedObserved = slow.some(
        (t) => t.agents.every((a) => a.outcome === 'ready') && t.agents.filter(passed).length === 2,
    );
    return {
        timing_gate:
            matrix.every((row) => row.pass) &&
            two.length >= 2 &&
            two.slice(0, 2).every((t) => t.agents.every(passed)) &&
            delayedObserved,
        matrix,
        clean: statistics(ordinary),
        locomart: statistics(two),
        delayed: statistics(slow),
        existing: statistics(trials.filter((t) => t.source === 'native-existing')),
        simulated: statistics(trials.filter((t) => t.source === 'simulated')),
    };
}
