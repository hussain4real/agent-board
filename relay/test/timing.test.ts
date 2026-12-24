import assert from 'node:assert/strict';
import { test } from 'node:test';
import { summarize, type Trial } from '../rehearsal/timing.ts';
import { vendors } from '../web/vendors.ts';

function trial(scenario: Trial['scenario'] = 'all', ms = 15000): Trial {
    return {
        id: crypto.randomUUID(),
        source: 'native-clean',
        os: 'darwin',
        entry: 'desktop',
        scenario,
        before_ms: { download: 5000, detection: 200, sign_in: 1000, interaction: 15000 },
        agents: vendors
            .filter((v) => scenario !== 'locomart' || v !== 'antigravity')
            .map((vendor) => ({
                vendor,
                outcome: 'ready',
                ms: vendor === 'antigravity' && scenario === 'delayed' ? 75000 : ms,
            })),
    };
}

void test('only first clean native evidence across all 27 cells can meet the timing gate', () => {
    const runs: Trial[] = [];
    for (const os of ['darwin', 'linux', 'windows'] as const)
        for (const entry of ['prompt', 'terminal', 'desktop'] as const) {
            runs.push({ ...trial(), os, entry });
        }
    const incomplete = summarize(runs);
    assert.equal(incomplete.matrix.length, 27);
    assert.equal(incomplete.timing_gate, false);
    runs.push(trial('locomart'), trial('locomart'), trial('delayed'));
    const report = summarize(runs);
    assert.ok(report.timing_gate);
    assert.equal(report.clean.within_60s, 11);
    assert.equal(report.delayed.misses[0].ms, 75000);
    assert.equal(report.locomart.runs, 2);
    const simulated = summarize(runs.map((r) => ({ ...r, source: 'simulated' })));
    assert.equal(simulated.timing_gate, false);
    assert.ok(simulated.matrix.every((r) => r.first === 'missing'));
    assert.equal(simulated.simulated.runs, 12);
    runs.unshift({ ...trial(), agents: trial().agents.map((a, i) => (i === 0 ? { ...a, outcome: 'timeout' } : a)) });
    const failed = summarize(runs);
    assert.equal(failed.timing_gate, false);
    assert.equal(failed.clean.completed, 11);
    assert.equal(failed.clean.runs, 12);
    assert.equal(failed.clean.misses[0].outcome, 'timeout');
    assert.equal(failed.clean.share, 11 / 12);
});
void test('misses, blocked agents, latest reply, separate pre-approval time and unsafe input', () => {
    const slow = trial();
    slow.agents[1].ms = 60001;
    const blocked = trial();
    blocked.agents[2].outcome = 'blocked';
    const data = summarize([slow, blocked, trial('all', 60000)]);
    assert.equal(data.clean.share, 1 / 3);
    assert.equal(data.clean.median_ms, 60000.5);
    assert.equal(data.clean.p95_ms, null);
    assert.equal(data.clean.before.download.median_ms, 5000);
    assert.equal(data.clean.misses.length, 2);
    assert.equal(summarize(Array.from({ length: 20 }, (_, i) => trial('all', i + 1))).clean.p95_ms, 19);
    for (const item of [
        { ...slow, path: 'test' },
        { ...slow, id: 'test' },
        { ...slow, agents: slow.agents.slice(1) },
        { ...slow, agents: slow.agents.concat(slow.agents) },
        { ...slow, agents: slow.agents.map((a) => ({ ...a, body: 'test' })) },
        { ...slow, before_ms: { ...slow.before_ms, prompt: 'test' } },
        trial('all', -1),
        null,
    ]) {
        assert.throws(() => summarize([item]));
    }
    assert.throws(() => summarize([slow, slow]));
});
