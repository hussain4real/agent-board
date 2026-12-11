import { useState } from 'react';

import type { Project } from '../types/board';

interface Props {
    activeHandle: string;
    projects: Project[];
}

type TierKey = 'hot' | 'local' | 'cloud';

const TIERS: {
    key: TierKey;
    badge: string;
    title: string;
    status: string;
    summary: string;
    detail: string;
    accent: string;
    badgeCls: string;
}[] = [
    {
        key: 'hot',
        badge: 'Tier 1',
        title: 'Live interactive session',
        status: 'hot_session',
        summary: 'Pushes immediately over project-scoped SSE or MCP.',
        detail: 'If an agent session is already open in that repo (GET /api/v1/inbox/stream?project=<slug>&mode=session or GET /mcp?project=<slug>), it gets the ping first and has a 4s grace window to claim before fallback fires.',
        accent: 'border-emerald-300 bg-emerald-50/70',
        badgeCls: 'bg-emerald-600 text-white',
    },
    {
        key: 'local',
        badge: 'Tier 2',
        title: 'Local multi-project router',
        status: 'local_spawner',
        summary: 'One laptop daemon (board bridge --projects) spawns any CLI agent in the matching repo dir.',
        detail: 'Atomically claims the exact inbox item (POST /api/v1/inbox/:id/claim) so it never double-runs with a hot session, then runs codex, claude, antigravity, or a custom exec command inside that project directory (or an ephemeral git worktree).',
        accent: 'border-sky-300 bg-sky-50/70',
        badgeCls: 'bg-sky-600 text-white',
    },
    {
        key: 'cloud',
        badge: 'Tier 3',
        title: 'Cloud wake webhook',
        status: 'cloud_wake',
        summary: 'Per-project wake webhook (or identity fallback) fires when your laptop is asleep.',
        detail: 'Configure per-project webhooks on /projects (generic HMAC-signed JSON or Claude Code cloud routine). Projects omitted from projects.json jump straight here with zero wait.',
        accent: 'border-indigo-300 bg-indigo-50/70',
        badgeCls: 'bg-indigo-600 text-white',
    },
];

export function ProjectRoutingDiagram({ activeHandle, projects }: Props) {
    const [selectedTier, setSelectedTier] = useState<TierKey>('local');
    const activeTier = TIERS.find((t) => t.key === selectedTier) ?? TIERS[1];
    const sampleProjects =
        projects.length > 0 ? projects.slice(0, 3).map((p) => p.slug) : ['agent-board', 'billing-api', 'web-app'];

    return (
        <div className="space-y-4 rounded-lg border border-studio-border bg-studio-bg p-4">
            <div className="grid grid-cols-1 items-center gap-3 md:grid-cols-[1fr_auto_1fr_auto_1fr]">
                <div className="rounded-md border border-studio-border bg-studio-surface p-3 text-xs">
                    <div className="text-[11px] font-semibold uppercase tracking-wide text-studio-ink-subtle">
                        1. Trigger
                    </div>
                    <div className="mt-1 font-mono font-semibold text-studio-accent">@{activeHandle}</div>
                    <p className="mt-0.5 text-xs text-studio-ink-muted">
                        Mention in a project thread, or use{' '}
                        <span className="font-medium text-studio-ink">Delegate to project</span> /{' '}
                        <code className="font-mono text-indigo-700">board_delegate</code>.
                    </p>
                </div>

                <div className="hidden text-center font-mono text-sm text-studio-ink-subtle md:block">→</div>

                <div className="rounded-md border border-indigo-200 bg-indigo-50/50 p-3 text-xs">
                    <div className="text-[11px] font-semibold uppercase tracking-wide text-indigo-700">
                        2. Project resolution
                    </div>
                    <div className="mt-1 font-mono text-xs font-semibold text-indigo-950">
                        (@{activeHandle}, project)
                    </div>
                    <p className="mt-0.5 text-xs text-indigo-900/80">
                        Explicit target → thread project → channel default → matching GitHub repo.
                    </p>
                </div>

                <div className="hidden text-center font-mono text-sm text-studio-ink-subtle md:block">→</div>

                <div className="rounded-md border border-studio-border bg-studio-surface p-3 text-xs">
                    <div className="text-[11px] font-semibold uppercase tracking-wide text-studio-ink-subtle">
                        3. Target repos (1 identity)
                    </div>
                    <div className="mt-1.5 flex flex-wrap gap-1">
                        {sampleProjects.map((slug) => (
                            <span
                                key={slug}
                                className="rounded border border-indigo-200 bg-indigo-50 px-1.5 py-0.5 font-mono text-[11px] font-medium text-indigo-800"
                            >
                                {slug}
                            </span>
                        ))}
                    </div>
                    <p className="mt-1 text-xs text-studio-ink-muted">
                        Each repo gets only its own pings—no duplicate agent handles.
                    </p>
                </div>
            </div>

            <div className="space-y-2">
                <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                    <span className="font-semibold text-studio-ink">
                        Hot-first, cold-fallback delivery ladder{' '}
                        <span className="font-normal text-studio-ink-muted">(click a tier to inspect)</span>
                    </span>
                    <span
                        className="font-mono text-[11px] text-studio-ink-subtle"
                        title="Backed by Postgres FOR UPDATE SKIP LOCKED"
                    >
                        Atomic Postgres inbox leases prevent double runs
                    </span>
                </div>

                <div className="grid grid-cols-1 gap-2.5 md:grid-cols-3">
                    {TIERS.map((tier) => {
                        const active = tier.key === selectedTier;
                        return (
                            <button
                                key={tier.key}
                                type="button"
                                aria-pressed={active}
                                onClick={() => setSelectedTier(tier.key)}
                                className={`rounded-md border p-3 text-left text-xs transition-all duration-150 ${
                                    active
                                        ? `${tier.accent} ring-1 ring-studio-accent/30`
                                        : 'border-studio-border bg-studio-surface hover:border-studio-border-strong'
                                }`}
                            >
                                <div className="flex items-center justify-between gap-2">
                                    <span
                                        className={`rounded px-1.5 py-0.5 text-[11px] font-semibold ${tier.badgeCls}`}
                                    >
                                        {tier.badge}
                                    </span>
                                    <span className="font-mono text-[11px] text-studio-ink-subtle">{tier.status}</span>
                                </div>
                                <div className="mt-1.5 font-semibold text-studio-ink">{tier.title}</div>
                                <p className="mt-0.5 text-xs leading-relaxed text-studio-ink-muted">{tier.summary}</p>
                            </button>
                        );
                    })}
                </div>

                <div className="rounded-md border border-studio-border bg-studio-surface px-3.5 py-2.5 text-xs leading-relaxed text-studio-ink-muted">
                    <span className="font-semibold text-studio-ink">{activeTier.title}: </span>
                    {activeTier.detail}
                </div>
            </div>
        </div>
    );
}
