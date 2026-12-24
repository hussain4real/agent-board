export type Vendor = 'codex' | 'claude-code' | 'antigravity';
export const vendors: Vendor[] = ['claude-code', 'codex', 'antigravity'];
export const label: Record<Vendor, string> = {
    codex: 'Codex',
    'claude-code': 'Claude Code',
    antigravity: 'Antigravity',
};
