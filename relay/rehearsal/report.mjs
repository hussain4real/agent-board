import { readFileSync } from 'node:fs';
import { summarize } from './timing.ts';

try {
    const report = summarize(JSON.parse(readFileSync(0, 'utf8')));
    console.log(JSON.stringify(report, null, 2));
    if (process.argv.includes('--check') && !report.timing_gate) process.exitCode = 1;
} catch {
    console.error('Pass an array of anonymous timing samples on standard input. See the local-first pilot guide.');
    process.exitCode = 2;
}
