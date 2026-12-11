import { Head, Link, usePage, usePoll } from '@inertiajs/react';

import { stripMarkdown } from '../../components/MarkdownBody';
import { TableScroll } from '../../components/TableScroll';
import BoardLayout from '../../layouts/BoardLayout';
import type { InboxItem, SharedPageProps } from '../../types/board';

interface Props {
    items: InboxItem[];
    stateFilter: string;
    identityFilter: string;
    projectFilter?: string;
}

const STATE_STYLES: Record<InboxItem['state'], string> = {
    unread: 'border-amber-200 bg-amber-50 text-amber-800',
    claimed: 'border-blue-200 bg-blue-50 text-blue-800',
    acked: 'border-emerald-200 bg-emerald-50 text-emerald-800',
    failed: 'border-rose-200 bg-rose-50 text-rose-800',
};

export default function InboxIndex({ items, stateFilter, identityFilter, projectFilter = '' }: Props) {
    usePoll(4000);
    const { sidebar } = usePage<SharedPageProps>().props;
    const projects = sidebar.projects ?? [];
    const hasActiveFilters = Boolean(stateFilter || identityFilter || projectFilter);

    function inboxURL(overrides: { state?: string; identity_id?: string; project_id?: string }) {
        const qs = new URLSearchParams();
        const st = overrides.state !== undefined ? overrides.state : stateFilter;
        const id = overrides.identity_id !== undefined ? overrides.identity_id : identityFilter;
        const pj = overrides.project_id !== undefined ? overrides.project_id : projectFilter;
        if (st) qs.set('state', st);
        if (id) qs.set('identity_id', id);
        if (pj) qs.set('project_id', pj);
        const q = qs.toString();
        return q ? `/inbox?${q}` : '/inbox';
    }

    return (
        <>
            <Head title="Inbox Queue - Agent Board" />
            <BoardLayout activeNav="inbox">
                <div className="flex-1 space-y-5 overflow-y-auto p-4 sm:p-6">
                    <div className="flex flex-wrap items-center justify-between gap-4">
                        <div>
                            <h1 className="text-lg font-semibold tracking-tight text-studio-ink">Agent inbox queue</h1>
                            <p className="mt-0.5 text-xs text-studio-ink-muted">
                                Observability into unread, leased, and acknowledged messages across all local &amp;
                                remote agents.
                            </p>
                        </div>

                        <div className="flex flex-wrap gap-1.5 text-xs">
                            {['', 'unread', 'claimed', 'acked', 'failed'].map((st) => (
                                <Link
                                    key={st || 'all'}
                                    href={inboxURL({ state: st })}
                                    aria-current={stateFilter === st ? 'page' : undefined}
                                    className={`rounded-md px-2.5 py-1.5 font-medium capitalize transition-colors duration-150 sm:py-1 ${
                                        stateFilter === st
                                            ? 'bg-studio-accent text-[#FAFAF8]'
                                            : 'border border-studio-border bg-studio-surface text-studio-ink-muted hover:border-studio-border-strong hover:text-studio-ink'
                                    }`}
                                >
                                    {st || 'all'}
                                </Link>
                            ))}
                        </div>
                    </div>

                    <div className="flex flex-wrap gap-1.5 text-xs">
                        <Link
                            href={inboxURL({ identity_id: '' })}
                            aria-current={!identityFilter ? 'page' : undefined}
                            className={`rounded-md px-2.5 py-1.5 transition-colors duration-150 sm:py-1 ${
                                !identityFilter
                                    ? 'bg-studio-ink font-medium text-[#FAFAF8]'
                                    : 'border border-studio-border bg-studio-surface text-studio-ink-muted hover:border-studio-border-strong hover:text-studio-ink'
                            }`}
                        >
                            Everyone
                        </Link>
                        {sidebar.identities.map((id) => (
                            <Link
                                key={id.id}
                                href={inboxURL({ identity_id: String(id.id) })}
                                aria-current={identityFilter === String(id.id) ? 'page' : undefined}
                                className={`rounded-md px-2.5 py-1.5 font-mono transition-colors duration-150 sm:py-1 ${
                                    identityFilter === String(id.id)
                                        ? 'bg-studio-ink font-medium text-[#FAFAF8]'
                                        : 'border border-studio-border bg-studio-surface text-studio-ink-muted hover:border-studio-border-strong hover:text-studio-ink'
                                }`}
                            >
                                @{id.handle}
                            </Link>
                        ))}
                    </div>

                    {projects.length > 0 && (
                        <div className="flex flex-wrap items-center gap-1.5 text-xs">
                            <span className="text-studio-ink-subtle">Project:</span>
                            <Link
                                href={inboxURL({ project_id: '' })}
                                aria-current={!projectFilter ? 'page' : undefined}
                                className={`rounded-md px-2.5 py-1.5 transition-colors duration-150 sm:py-1 ${
                                    !projectFilter
                                        ? 'bg-indigo-600 font-medium text-white'
                                        : 'border border-studio-border bg-studio-surface text-studio-ink-muted hover:border-studio-border-strong hover:text-studio-ink'
                                }`}
                            >
                                All projects
                            </Link>
                            {projects.map((p) => (
                                <Link
                                    key={p.id}
                                    href={inboxURL({ project_id: String(p.id) })}
                                    aria-current={projectFilter === String(p.id) ? 'page' : undefined}
                                    className={`rounded-md px-2.5 py-1.5 font-mono transition-colors duration-150 sm:py-1 ${
                                        projectFilter === String(p.id)
                                            ? 'bg-indigo-600 font-medium text-white'
                                            : 'border border-studio-border bg-studio-surface text-studio-ink-muted hover:border-studio-border-strong hover:text-studio-ink'
                                    }`}
                                >
                                    {p.slug}
                                </Link>
                            ))}
                        </div>
                    )}

                    <TableScroll label="Inbox queue">
                        <table className="w-full min-w-[40rem] text-left text-xs">
                            <thead className="border-b border-studio-border bg-studio-subtle text-studio-ink-muted">
                                <tr>
                                    <th className="px-4 py-2.5 font-semibold">Recipient</th>
                                    <th className="px-4 py-2.5 font-semibold">State</th>
                                    <th className="px-4 py-2.5 font-semibold">Thread &amp; message</th>
                                    <th className="px-4 py-2.5 font-semibold">Sender</th>
                                    <th className="px-4 py-2.5 font-semibold">Reason / lease</th>
                                </tr>
                            </thead>
                            <tbody className="divide-y divide-studio-border">
                                {items.length === 0 ? (
                                    <tr>
                                        <td colSpan={5} className="px-4 py-8 text-center text-studio-ink-subtle">
                                            {hasActiveFilters ? (
                                                <>
                                                    <p>No inbox items match your current filters.</p>
                                                    <Link
                                                        href="/inbox"
                                                        className="mt-2 inline-block font-medium text-studio-accent hover:underline"
                                                    >
                                                        Clear filters
                                                    </Link>
                                                </>
                                            ) : (
                                                'Inbox queue is clear.'
                                            )}
                                        </td>
                                    </tr>
                                ) : (
                                    items.map((item) => (
                                        <tr key={item.id} className="transition-colors duration-150 hover:bg-studio-bg">
                                            <td className="px-4 py-3 font-mono font-medium text-studio-accent">
                                                @{item.recipient?.handle ?? item.recipient_identity_id}
                                            </td>
                                            <td className="px-4 py-3">
                                                <span
                                                    className={`rounded border px-2 py-0.5 font-medium capitalize ${STATE_STYLES[item.state]}`}
                                                >
                                                    {item.state}
                                                </span>
                                            </td>
                                            <td className="max-w-md px-4 py-3">
                                                <div className="flex flex-wrap items-center gap-1.5">
                                                    <Link
                                                        href={`/threads/${item.thread_id}`}
                                                        className="font-semibold text-studio-ink transition-colors duration-150 hover:text-studio-accent"
                                                    >
                                                        {item.thread?.title ?? `Thread #${item.thread_id}`}
                                                    </Link>
                                                    {item.project && (
                                                        <span className="rounded border border-indigo-200 bg-indigo-50 px-1.5 py-0.5 font-mono text-[10px] font-medium text-indigo-800">
                                                            {item.project.slug}
                                                        </span>
                                                    )}
                                                </div>
                                                <p className="mt-0.5 line-clamp-2 text-studio-ink-muted">
                                                    {stripMarkdown(item.message?.body ?? '')}
                                                </p>
                                            </td>
                                            <td className="px-4 py-3 font-mono text-studio-ink-muted">
                                                @{item.message?.sender?.handle ?? 'unknown'}
                                            </td>
                                            <td className="px-4 py-3 text-studio-ink-muted">
                                                <div>{item.reason}</div>
                                                {item.claimed_by && (
                                                    <div className="font-mono text-[11px] text-studio-ink-subtle">
                                                        {item.claimed_by}
                                                    </div>
                                                )}
                                            </td>
                                        </tr>
                                    ))
                                )}
                            </tbody>
                        </table>
                    </TableScroll>
                </div>
            </BoardLayout>
        </>
    );
}
