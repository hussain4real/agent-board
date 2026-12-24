const limits = { requests: 100_000, reads: 5_000_000, writes: 100_000 };
const counters = ['requests', 'reads', 'writes'] as const;
type Counts = Record<(typeof counters)[number], number>;
type Sample = Counts & { date: string };
type Observed = Sample & {
    pilot: Counts & { load: 'idle' | 'busy'; peak_cpu_ms: number; quota_errors: number };
};
type Usage = { plan: 'free' | 'paid' | 'unknown'; account_bytes: number } & (
    | { source: 'account-only'; days: Sample[]; idle: Counts; busy: Counts }
    | { source: 'hosted-pilot'; days: Observed[]; pilot_bytes: number }
);

function check(value: unknown): asserts value {
    if (!value) throw new Error('Expected anonymous aggregate usage records.');
}
function keys(value: object, fields: readonly string[]) {
    check(
        value &&
            typeof value === 'object' &&
            Object.keys(value).length === fields.length &&
            fields.every((k) => Object.hasOwn(value, k)),
    );
}
const count = (n: number) => Number.isSafeInteger(n) && n >= 0;
function verify(row: Counts) {
    check(counters.every((k) => count(row[k])));
}
function summarize(days: Sample[], plus?: Counts) {
    return Object.fromEntries(
        counters.map((k) => {
            const values = days.map((row) => row[k] + (plus?.[k] ?? 0));
            const peak = Math.max(...values);
            return [
                k,
                {
                    maximum: peak,
                    limit: limits[k],
                    remaining: limits[k] - peak,
                    exhausted_days: values.filter((n) => n >= limits[k]).length,
                },
            ];
        }),
    );
}

// Hosted daily totals already include Agent Board. Only add the modeled
// workload when evaluating account history from before a pilot.
export function assessBudget(input: Usage) {
    const base = ['source', 'plan', 'account_bytes', 'days'];
    const hosted = input.source === 'hosted-pilot';
    keys(input, [...base, ...(hosted ? ['pilot_bytes'] : ['idle', 'busy'])]);
    check((hosted || input.source === 'account-only') && ['free', 'paid', 'unknown'].includes(input.plan));
    check(count(input.account_bytes) && Array.isArray(input.days) && input.days.length > 0 && input.days.length <= 366);
    const missing = new Set<string>();
    if (input.plan !== 'free') missing.add('confirmed-free-plan');
    if (input.account_bytes >= 5_000_000_000) missing.add('account-storage');
    let previous = 0;
    for (const d of input.days) {
        keys(d, [...counters, 'date', ...(hosted ? ['pilot'] : [])]);
        verify(d);
        check(typeof d.date === 'string' && /^\d{4}-\d\d-\d\d$/.test(d.date));
        const date = Date.parse(d.date);
        check(
            date > 0 &&
                new Date(date).toISOString().slice(0, 10) === d.date &&
                (!previous || date - previous === 86400000),
        );
        previous = date;
        if (counters.some((k) => d[k] >= limits[k])) missing.add('account-daily-headroom');
    }
    const result = {
        days: input.days.length,
        first: input.days[0].date,
        last: input.days.at(-1)!.date,
        source: input.source,
        account_bytes: input.account_bytes,
        actual: summarize(input.days),
    };
    if (!hosted) {
        for (const projection of [input.idle, input.busy]) {
            keys(projection, counters);
            verify(projection);
            if (input.days.some((d) => counters.some((k) => d[k] + projection[k] >= limits[k])))
                missing.add('projected-headroom');
        }
        missing.add('observed-pilot-required');
        return {
            ...result,
            projected_idle: summarize(input.days, input.idle),
            projected_busy: summarize(input.days, input.busy),
            within_free: false,
            missing: [...missing],
        };
    }
    check(count(input.pilot_bytes) && input.pilot_bytes > 0 && input.pilot_bytes <= input.account_bytes);
    if (input.pilot_bytes >= 500_000_000) missing.add('database-storage');
    const loads = new Set<string>();
    let peak = 0;
    for (const row of input.days) {
        const sample = row.pilot;
        keys(sample, [...counters, 'load', 'peak_cpu_ms', 'quota_errors']);
        verify(sample);
        check(counters.every((k) => sample[k] <= row[k]) && sample.requests > 0 && sample.reads > 0);
        check(
            ['idle', 'busy'].includes(sample.load) &&
                Number.isFinite(sample.peak_cpu_ms) &&
                sample.peak_cpu_ms > 0 &&
                count(sample.quota_errors),
        );
        loads.add(sample.load);
        if (sample.quota_errors) missing.add('quota-errors');
        peak = Math.max(peak, sample.peak_cpu_ms);
    }
    if (peak > 10) missing.add('worker-cpu');
    if (loads.size !== 2) missing.add('busy-and-idle-days');
    return {
        ...result,
        pilot_bytes: input.pilot_bytes,
        peak_cpu_ms: peak,
        within_free: !missing.size,
        missing: [...missing],
    };
}
