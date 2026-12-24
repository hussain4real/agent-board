import assert from 'node:assert/strict';
import { test } from 'node:test';
import { assessBudget as evaluate } from '../rehearsal/budget.ts';

const end = Date.parse('2026-12-17T00:00:00Z');
const assessBudget = (input: Parameters<typeof evaluate>[0]) => evaluate(input, end);
const costs = { requests: 7_000, reads: 600_000, writes: 18_000 };
const idle = {
    ...costs,
    date: '2026-12-15',
    account_bytes: 800_000,
    pilot: { ...costs, bytes: 710_000, load: 'idle' as const, peak_cpu_ms: 4.25, quota_errors: 0 },
};
const busy = {
    ...costs,
    date: '2026-12-16',
    account_bytes: 900_000,
    pilot: { ...costs, bytes: 750_000, load: 'busy' as const, peak_cpu_ms: 9, quota_errors: 0 },
};
const hosted = {
    plan: 'free' as const,
    source: 'hosted-pilot' as const,
    isolated: true,
    reset_observed: true,
    billing: 'zero' as const,
    days: [idle, busy],
};

void test('account usage and local projections cannot qualify an unmeasured pilot', () => {
    const data = {
        plan: 'unknown' as const,
        source: 'account-only' as const,
        account_bytes: 6_000_000,
        idle: costs,
        busy: { ...costs, reads: 1_600_000 },
        days: [{ date: idle.date, ...costs, reads: 4_000_000 }],
    };
    const report = assessBudget(data);
    assert.ok('projected_busy' in report);
    assert.equal(report.actual.reads.exhausted_days, 0);
    assert.equal(report.projected_busy.reads.exhausted_days, 1);
    assert.equal(report.projected_idle.reads.exhausted_days, 0);
    assert.equal(report.within_free, false);
    assert.equal(assessBudget({ ...data, plan: 'free', days: [{ date: idle.date, ...costs }] }).within_free, false);
    const identifiable = { ...data.days[0], email: 'private' };
    assert.throws(() => assessBudget({ ...data, days: [identifiable] }));
    assert.throws(() => assessBudget({ ...data, days: [...data.days, ...data.days] }));
});
void test('hosted evidence counts pilot usage once, requires idle and busy days, storage, CPU and quota headroom', () => {
    const report = assessBudget({ ...hosted, days: [idle, { ...busy, reads: 4_800_000 }] });
    assert.equal(report.within_free, true);
    assert.equal(report.actual.reads.remaining, 200_000);
    assert.ok('storage_growth' in report);
    assert.deepEqual(report.storage_growth, { account: 100_000, pilot: 40_000 });
    assert.throws(() => evaluate(hosted, end - 1));
    assert.throws(() => evaluate(hosted, end - 3 * 86400000));
    for (const changed of [
        { plan: 'paid' as const },
        { days: [busy] },
        { isolated: false },
        { reset_observed: false },
        { billing: 'unknown' as const },
        { billing: 'charged' as const },
        { days: [{ ...idle, account_bytes: 500_000_000, pilot: { ...idle.pilot, bytes: 500_000_000 } }, busy] },
        { days: [idle, { ...busy, account_bytes: 5_000_000_000 }] },
        { days: [idle, { ...busy, pilot: { ...busy.pilot, peak_cpu_ms: 10 } }] },
        { days: [idle, { ...busy, pilot: { ...busy.pilot, peak_cpu_ms: 10.01 } }] },
        { days: [idle, { ...busy, pilot: { ...busy.pilot, quota_errors: 1 } }] },
        { days: [idle, { ...busy, writes: 100_000 }] },
    ])
        assert.equal(assessBudget({ ...hosted, ...changed }).within_free, false);
    assert.throws(() => assessBudget({ ...hosted, days: [idle, { ...busy, account_bytes: 10 }] }));
    assert.throws(() => assessBudget({ ...hosted, days: [idle, { ...busy, requests: 1 }] }));
    assert.throws(() => assessBudget({ ...hosted, days: [idle, { ...busy, date: '2026-12-18' }] }));
});
