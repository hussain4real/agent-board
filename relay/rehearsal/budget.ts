const limits = { requests: 100_000, reads: 5_000_000, writes: 100_000 };
const counters = ['requests', 'reads', 'writes'] as const;
type Counts = Record<(typeof counters)[number], number>;
type Sample = Counts & { date: string };
type Observed = Sample & {
    account_bytes: number;
    pilot: Counts & { bytes: number; load: 'idle' | 'busy'; peak_cpu_ms: number; quota_errors: number };
};
type Usage = { plan: 'free' | 'paid' | 'unknown' } & (
    | { source: 'account-only'; days: Sample[]; idle: Counts; busy: Counts; account_bytes: number }
    | {
          source: 'hosted-pilot';
          days: Observed[];
          isolated: boolean;
          reset_observed: boolean;
          billing: 'zero' | 'charged' | 'unknown';
      }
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
export function assessBudget(input: Usage, now = Date.now()) {
    const base = ['source', 'plan', 'days'];
    const hosted = input.source === 'hosted-pilot';
    keys(input, [...base, ...(hosted ? ['isolated', 'billing', 'reset_observed'] : ['account_bytes', 'idle', 'busy'])]);
    check((hosted || input.source === 'account-only') && ['free', 'paid', 'unknown'].includes(input.plan));
    check(count(now) && Array.isArray(input.days) && input.days.length > 0 && input.days.length <= 366);
    const missing = new Set<string>();
    if (input.plan !== 'free') missing.add('confirmed-free-plan');
    let accountBytes = 0;
    let previous = 0;
    for (const d of input.days) {
        keys(d, [...counters, 'date', ...(hosted ? ['account_bytes', 'pilot'] : [])]);
        verify(d);
        check(typeof d.date === 'string' && /^\d{4}-\d\d-\d\d$/.test(d.date));
        const date = Date.parse(d.date);
        check(
            date > 0 &&
                date + 86400000 <= now &&
                new Date(date).toISOString().slice(0, 10) === d.date &&
                (!previous || date - previous === 86400000),
        );
        previous = date;
        if (counters.some((k) => d[k] >= limits[k])) missing.add('account-daily-headroom');
    }
    if (hosted) {
        for (const d of input.days) {
            check(count(d.account_bytes));
            accountBytes = Math.max(accountBytes, d.account_bytes);
        }
    } else {
        check(count(input.account_bytes));
        accountBytes = input.account_bytes;
    }
    if (accountBytes >= 5_000_000_000) missing.add('account-storage');
    const result = {
        days: input.days.length,
        first: input.days[0].date,
        last: input.days.at(-1)!.date,
        source: input.source,
        account_bytes: accountBytes,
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
    check(
        typeof input.isolated === 'boolean' &&
            typeof input.reset_observed === 'boolean' &&
            ['zero', 'charged', 'unknown'].includes(input.billing),
    );
    if (!input.isolated) missing.add('isolated-account');
    if (!input.reset_observed || input.days.length < 2) missing.add('utc-reset');
    if (input.billing !== 'zero') missing.add('zero-billing-evidence');
    let pilotBytes = 0;
    const loads = new Set<string>();
    let peak = 0;
    for (const row of input.days) {
        const sample = row.pilot;
        keys(sample, [...counters, 'bytes', 'load', 'peak_cpu_ms', 'quota_errors']);
        check(count(sample.bytes) && sample.bytes > 0 && sample.bytes <= row.account_bytes);
        pilotBytes = Math.max(pilotBytes, sample.bytes);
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
    if (pilotBytes >= 500_000_000) missing.add('database-storage');
    if (peak >= 10) missing.add('worker-cpu');
    if (loads.size !== 2) missing.add('busy-and-idle-days');
    return {
        ...result,
        pilot_bytes: pilotBytes,
        storage_growth: {
            account: input.days.at(-1)!.account_bytes - input.days[0].account_bytes,
            pilot: input.days.at(-1)!.pilot.bytes - input.days[0].pilot.bytes,
        },
        isolated: input.isolated,
        reset_observed: input.reset_observed,
        billing: input.billing,
        peak_cpu_ms: peak,
        within_free: !missing.size,
        missing: [...missing],
    };
}
