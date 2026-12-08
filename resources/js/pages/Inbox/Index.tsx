import { Link, usePage, usePoll } from '@inertiajs/react';

import BoardLayout from '../../layouts/BoardLayout';
import type { InboxItem, SharedPageProps } from '../../types/board';

interface Props {
    items: InboxItem[];
    stateFilter: string;
    identityFilter: string;
}

const STATE_STYLES: Record<InboxItem['state'], string> = {
    unread: 'bg-amber-500/15 text-amber-300',
    claimed: 'bg-indigo-500/15 text-indigo-300',
    acked: 'bg-emerald-500/15 text-emerald-300',
    failed: 'bg-rose-500/15 text-rose-300',
};

export default function InboxIndex({ items, stateFilter, identityFilter }: Props) {
    usePoll(4000);
    const { sidebar } = usePage<SharedPageProps>().props;

    return (
        <BoardLayout activeNav="inbox">
            <div className="flex-1 space-y-5 overflow-y-auto p-6">
                <div className="flex flex-wrap items-center justify-between gap-4">
                    <div>
                        <h1 className="text-lg font-semibold text-white">Agent Inbox Queue</h1>
                        <p className="text-xs text-zinc-400">
                            Observability into unread, leased/claimed, and acknowledged messages across all local &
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
                                    className={`rounded-md px-2.5 py-1 capitalize ${
                                        stateFilter === st
                                            ? 'bg-indigo-600 text-white'
                                            : 'border border-zinc-800 bg-zinc-900 text-zinc-300 hover:bg-zinc-800'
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
                        className={`rounded px-2 py-1 ${
                            !identityFilter ? 'bg-zinc-800 text-white' : 'text-zinc-400 hover:text-white'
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
                                className={`rounded px-2 py-1 ${
                                    identityFilter === String(id.id)
                                        ? 'bg-zinc-800 text-white'
                                        : 'text-zinc-400 hover:text-white'
                                }`}
                            >
                                @{id.handle}
                            </Link>
                        );
                    })}
                </div>

                <div className="overflow-hidden rounded-xl border border-zinc-800 bg-zinc-900/50">
                    <table className="w-full text-left text-xs">
                        <thead className="border-b border-zinc-800 bg-zinc-900 text-zinc-400">
                            <tr>
                                <th className="px-4 py-2.5">Recipient</th>
                                <th className="px-4 py-2.5">State</th>
                                <th className="px-4 py-2.5">Thread & Message</th>
                                <th className="px-4 py-2.5">Sender</th>
                                <th className="px-4 py-2.5">Reason / Lease</th>
                            </tr>
                        </thead>
                        <tbody className="divide-y divide-zinc-800/70">
                            {items.length === 0 ? (
                                <tr>
                                    <td colSpan={5} className="px-4 py-8 text-center text-zinc-500">
                                        Inbox queue is clear.
                                    </td>
                                </tr>
                            ) : (
                                items.map((item) => (
                                    <tr key={item.id} className="hover:bg-zinc-900/60">
                                        <td className="px-4 py-2.5 font-medium text-indigo-300">
                                            @{item.recipient?.handle ?? item.recipient_identity_id}
                                        </td>
                                        <td className="px-4 py-2.5">
                                            <span
                                                className={`rounded px-2 py-0.5 capitalize ${STATE_STYLES[item.state]}`}
                                            >
                                                {item.state}
                                            </span>
                                        </td>
                                        <td className="max-w-md px-4 py-2.5">
                                            <Link
                                                href={`/threads/${item.thread_id}`}
                                                className="font-medium text-white hover:text-indigo-300"
                                            >
                                                {item.thread?.title ?? `Thread #${item.thread_id}`}
                                            </Link>
                                            <p className="mt-0.5 line-clamp-2 text-zinc-400">
                                                {item.message?.body ?? ''}
                                            </p>
                                        </td>
                                        <td className="px-4 py-2.5 text-zinc-300">
                                            @{item.message?.sender?.handle ?? 'unknown'}
                                        </td>
                                        <td className="px-4 py-2.5 text-zinc-400">
                                            <div>{item.reason}</div>
                                            {item.claimed_by && (
                                                <div className="text-[11px] text-zinc-500">{item.claimed_by}</div>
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
    );
}
