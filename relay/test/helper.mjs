import { execFileSync } from 'node:child_process';

const d1 = process.argv.includes('--d1');
const extra = d1 ? (process.env.BOARD_SHADOW_TEST_DSN ? ['./internal/shadow'] : []) : ['./cmd/board'];
execFileSync('go', ['test', '-count=1', './internal/setup', ...extra], {
    env: { ...process.env, BOARD_TEST_RELAY: '1', BOARD_TEST_WORKERD: d1 ? '1' : '0' },
    stdio: 'inherit',
});
