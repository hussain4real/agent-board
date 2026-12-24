import { readFileSync } from 'node:fs';
import { assessBudget } from './budget.ts';
try {
    const result = assessBudget(JSON.parse(readFileSync(0, 'utf8')));
    console.log(JSON.stringify(result, null, 2));
    if (process.argv.includes('--check') && !result.within_free) process.exitCode = 1;
} catch {
    console.error('Pass anonymous UTC usage totals on standard input. See the local-first pilot guide.');
    process.exitCode = 2;
}
