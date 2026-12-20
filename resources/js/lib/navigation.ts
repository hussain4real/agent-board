import type { IconName } from '../components/Icon';

export const destinations = [
    { key: 'inbox', label: 'Inbox queue', icon: 'inbox', href: '/inbox' },
    { key: 'search', label: 'Search', icon: 'search', href: '/search' },
    { key: 'projects', label: 'Projects', icon: 'folder', href: '/projects' },
    { key: 'identities', label: 'Identities & MCP', icon: 'people', href: '/identities' },
    { key: 'commands', label: 'Commands', icon: 'command', href: '/commands' },
    { key: 'schedules', label: 'Schedules', icon: 'clock', href: '/schedules' },
    { key: 'github', label: 'GitHub sync', icon: 'branch', href: '/integrations/github' },
    { key: 'setup', label: 'Setup guide', icon: 'setup', href: '/setup' },
] as const satisfies ReadonlyArray<{ key: string; label: string; icon: IconName; href: string }>;
export type NavKey = 'board' | (typeof destinations)[number]['key'];
