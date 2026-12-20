import { useState } from 'react';

import type { Project } from '../types/board';
import { Icon } from './Icon';

const routes = [
    {
        icon: 'bolt',
        title: 'Live session',
        status: 'hot_session',
        detail: 'A session scoped to this project receives the request immediately over MCP or SSE. It has four seconds by default to claim it before fallback.',
    },
    {
        icon: 'command',
        title: 'Local router',
        status: 'local_spawner',
        detail: 'The bridge claims the inbox item and starts your runner in the matching repository or worktree. An atomic claim prevents two runners from taking the same item.',
    },
    {
        icon: 'cloud',
        title: 'Cloud wake',
        status: 'cloud_wake',
        detail: 'A project webhook takes priority over the identity’s default webhook. Without an available runner, the request stays unread in the queue until claimed.',
    },
] as const;

export function ProjectRoutingDiagram({ activeHandle, projects }: { activeHandle: string; projects: Project[] }) {
    const [selected, setSelected] = useState(0);
    const current = routes[selected];
    const project = projects[0]?.slug ?? 'billing-api';
    return (
        <section className="space-y-3">
            <h3 className="section-heading">How a request reaches @{activeHandle}</h3>
            <p className="muted">
                Agent Board checks the explicit target, thread project, channel default and matching GitHub repository
                in order. A match such as <code>{project}</code> scopes delivery to that project.
            </p>
            <div role="group" aria-label="Delivery order" className="grid gap-2 sm:grid-cols-3">
                {routes.map((route, index) => (
                    <button
                        key={route.status}
                        type="button"
                        aria-pressed={selected === index}
                        onClick={() => setSelected(index)}
                        className="flex items-center gap-2 rounded-lg border border-studio-border bg-white p-3 text-left text-sm font-semibold hover:border-studio-accent aria-pressed:border-studio-accent aria-pressed:bg-indigo-50 aria-pressed:text-indigo-800"
                    >
                        <Icon name={route.icon} />
                        {index + 1}. {route.title}
                    </button>
                ))}
            </div>
            <p aria-live="polite" className="notice">
                <code className="mb-1 block font-semibold">{current.status}</code>
                {current.detail}
            </p>
        </section>
    );
}
