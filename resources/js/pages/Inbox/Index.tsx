import { Head, Link, usePage, usePoll } from '@inertiajs/react';

import BoardLayout from '../../layouts/BoardLayout';
import type { InboxItem, SharedPageProps } from '../../types/board';

interface Props {
    items: InboxItem[];
    stateFilter: string;
    identityFilter: string;
}

const STATE_STYLES: Record<InboxItem['state'], string> = {
    unread: 'border-amber-200 bg-amber-50 text-amber-800',
    claimed: 'border-blue-200 bg-blue-50 text-blue-800',
    acked: 'border-emerald-200 bg-emerald-50 text-emerald-800',
    failed: 'border-rose-200 bg-rose-50 text-rose-800',
};

export default function InboxIndex({ items, stateFilter, identityFilter }: Props) {
    usePoll(4000);
    const { sidebar } = usePage<SharedPageProps>().props;

    return (
        <>
            <Head title="Inbox Queue - Agent Board" />
            <BoardLayout activeNav="inbox">
                <div className="flex-1 space-y-5 overflow-y-auto p-6">
                    <div className="flex flex-wrap items-center justify-between gap-4">
                        <div>
                            <h1 className="text-lg font-semibold tracking-tight text-studio-ink">Agent inbox queue</h1>
                            <p className="mt-0.5 text-xs text-studio-ink-muted">
                                Observability into unread, leased, and acknowledged messages across all local &amp;
                                remote agents.
                            </p>
                        </div>

                        <div className="flex flex-wrap gap-1.5 text-xs">
                            {['', 'unread', 'claimed', 'acked', 'failed'].map((st) => {
                                const qs = new URLSearchParams();
                                if (st) qs.set('state', st);
                                if (identityFilter) qs.set('identity_id', identityFilter);
                                const q = qs.toString();
                                return (
                                    <Link
                                        key={st || 'all'}
                                        href={q ? `/inbox?${q}` : '/inbox'}
                                        className={`rounded-md px-2.5 py-1 font-medium capitalize transition-colors duration-150 ${
                                            stateFilter === st
                                                ? 'bg-studio-accent text-[#FAFAF8]'
                                                : 'border border-studio-border bg-studio-surface text-studio-ink-muted hover:border-studio-border-strong hover:text-studio-ink'
                                        }`}
                                    >
                                        {st || 'all'}
                                    </Link>
                                );
                            })}
                        </div>
                    </div>

                    <div className="flex flex-wrap gap-1.5 text-xs">
                        <Link
                            href={stateFilter ? `/inbox?state=${stateFilter}` : '/inbox'}
                            className={`rounded-md px-2.5 py-1 transition-colors duration-150 ${
                                !identityFilter
                                    ? 'bg-studio-ink font-medium text-[#FAFAF8]'
                                    : 'text-studio-ink-muted hover:bg-studio-subtle hover:text-studio-ink'
                            }`}
                        >
                            Everyone
                        </Link>
                        {sidebar.identities.map((id) => {
                            const qs = new URLSearchParams();
                            if (stateFilter) qs.set('state', stateFilter);
                            qs.set('identity_id', String(id.id));
                            return (
                                <Link
                                    key={id.id}
                                    href={`/inbox?${qs.toString()}`}
                                    className={`rounded-md px-2.5 py-1 font-mono transition-colors duration-150 ${
                                        identityFilter === String(id.id)
                                            ? 'bg-studio-ink font-medium text-[#FAFAF8]'
                                            : 'text-studio-ink-muted hover:bg-studio-subtle hover:text-studio-ink'
                                    }`}
                                >
                                    @{id.handle}
                                </Link>
                            );
                        })}
                    </div>

                    <div className="overflow-hidden rounded-lg border border-studio-border bg-studio-surface">
                        <table className="w-full text-left text-xs">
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
                                            Inbox queue is clear.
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
                                                <Link
                                                    href={`/threads/${item.thread_id}`}
                                                    className="font-semibold text-studio-ink transition-colors duration-150 hover:text-studio-accent"
                                                >
                                                    {item.thread?.title ?? `Thread #${item.thread_id}`}
                                                </Link>
                                                <p className="mt-0.5 line-clamp-2 text-studio-ink-muted">
                                                    {item.message?.body ?? ''}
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
                    </div>
                </div>
            </BoardLayout>
        </>
    );
}
