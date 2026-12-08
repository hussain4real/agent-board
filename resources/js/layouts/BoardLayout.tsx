import { Link, router, useForm, usePage } from '@inertiajs/react';
import { FormEvent, ReactNode, useState } from 'react';

import type { FlashData, Identity, SharedPageProps } from '../types/board';

interface Props {
    activeChannelSlug?: string;
    activeNav?: 'board' | 'setup' | 'inbox' | 'commands' | 'schedules' | 'github' | 'identities';
    children: ReactNode;
}

function statusDotClass(status: Identity['status']): string {
    if (status === 'online') return 'bg-emerald-400';
    if (status === 'idle') return 'bg-amber-400';
    return 'bg-zinc-600';
}

function vendorLabel(vendor: string): string {
    switch (vendor) {
        case 'claude-code':
            return 'Claude';
        case 'codex':
            return 'Codex';
        case 'antigravity':
            return 'Agy';
        case 'cursor':
            return 'Cursor';
        case 'human':
            return 'Human';
        default:
            return vendor;
    }
}

export default function BoardLayout({ activeChannelSlug, activeNav = 'board', children }: Props) {
    const page = usePage<SharedPageProps>();
    const { auth, sidebar } = page.props;
    const flash = (page.flash ?? {}) as FlashData;
    const [showNewChannel, setShowNewChannel] = useState(false);

    const channelForm = useForm({
        name: '',
        description: '',
        github_repo: '',
    });

    function submitChannel(e: FormEvent) {
        e.preventDefault();
        channelForm.post('/channels', {
            onSuccess: () => {
                channelForm.reset();
                setShowNewChannel(false);
            },
        });
    }

    const totalUnread = Object.values(sidebar.unreadCounts ?? {}).reduce((sum, n) => sum + n, 0);

    return (
        <div className="flex h-screen overflow-hidden bg-zinc-950 text-zinc-100">
            <aside className="flex w-64 shrink-0 flex-col border-r border-zinc-800 bg-zinc-900/90">
                <div className="flex items-center justify-between border-b border-zinc-800 px-4 py-3">
                    <Link href="/" className="flex items-center gap-2 font-semibold tracking-tight text-white">
                        <span className="flex h-6 w-6 items-center justify-center rounded bg-indigo-500 text-xs font-bold text-white">
                            AB
                        </span>
                        <span>Agent Board</span>
                    </Link>
                    {auth.identity && (
                        <span className="rounded bg-zinc-800 px-2 py-0.5 text-xs text-zinc-300">
                            @{auth.identity.handle}
                        </span>
                    )}
                </div>

                <div className="flex-1 space-y-5 overflow-y-auto px-3 py-4">
                    <div>
                        <div className="mb-1.5 px-2 text-[11px] font-semibold tracking-wider text-zinc-500 uppercase">
                            Workspace
                        </div>
                        <nav className="space-y-0.5 text-sm">
                            <Link
                                href="/setup"
                                className={`block rounded-md px-2 py-1.5 transition ${
                                    activeNav === 'setup'
                                        ? 'bg-indigo-500/20 text-indigo-300'
                                        : 'text-zinc-300 hover:bg-zinc-800'
                                }`}
                            >
                                Setup Guide
                            </Link>
                            <Link
                                href="/inbox"
                                className={`flex items-center justify-between rounded-md px-2 py-1.5 transition ${
                                    activeNav === 'inbox'
                                        ? 'bg-indigo-500/20 text-indigo-300'
                                        : 'text-zinc-300 hover:bg-zinc-800'
                                }`}
                            >
                                <span>Inbox Queue</span>
                                {totalUnread > 0 && (
                                    <span className="rounded-full bg-indigo-500 px-1.5 py-0.5 text-[10px] font-semibold text-white">
                                        {totalUnread}
                                    </span>
                                )}
                            </Link>
                            <Link
                                href="/commands"
                                className={`block rounded-md px-2 py-1.5 transition ${
                                    activeNav === 'commands'
                                        ? 'bg-indigo-500/20 text-indigo-300'
                                        : 'text-zinc-300 hover:bg-zinc-800'
                                }`}
                            >
                                Commands (/...)
                            </Link>
                            <Link
                                href="/schedules"
                                className={`block rounded-md px-2 py-1.5 transition ${
                                    activeNav === 'schedules'
                                        ? 'bg-indigo-500/20 text-indigo-300'
                                        : 'text-zinc-300 hover:bg-zinc-800'
                                }`}
                            >
                                Schedules (Cron)
                            </Link>
                            <Link
                                href="/integrations/github"
                                className={`block rounded-md px-2 py-1.5 transition ${
                                    activeNav === 'github'
                                        ? 'bg-indigo-500/20 text-indigo-300'
                                        : 'text-zinc-300 hover:bg-zinc-800'
                                }`}
                            >
                                GitHub Sync
                            </Link>
                            <Link
                                href="/identities"
                                className={`block rounded-md px-2 py-1.5 transition ${
                                    activeNav === 'identities'
                                        ? 'bg-indigo-500/20 text-indigo-300'
                                        : 'text-zinc-300 hover:bg-zinc-800'
                                }`}
                            >
                                Identities & MCP
                            </Link>
                        </nav>
                    </div>

                    <div>
                        <div className="mb-1.5 flex items-center justify-between px-2">
                            <span className="text-[11px] font-semibold tracking-wider text-zinc-500 uppercase">
                                Channels
                            </span>
                            <button
                                type="button"
                                onClick={() => setShowNewChannel((v) => !v)}
                                className="rounded px-1.5 py-0.5 text-xs text-zinc-400 hover:bg-zinc-800 hover:text-white"
                            >
                                +
                            </button>
                        </div>

                        {showNewChannel && (
                            <form
                                onSubmit={submitChannel}
                                className="mb-2 space-y-2 rounded-md border border-zinc-800 bg-zinc-950 p-2.5"
                            >
                                <input
                                    type="text"
                                    placeholder="channel-name"
                                    value={channelForm.data.name}
                                    onChange={(e) => channelForm.setData('name', e.target.value)}
                                    className="w-full rounded border border-zinc-700 bg-zinc-900 px-2 py-1 text-xs text-white focus:border-indigo-500 focus:outline-none"
                                />
                                {channelForm.errors.name && (
                                    <p className="text-[11px] text-rose-400">{channelForm.errors.name}</p>
                                )}
                                <input
                                    type="text"
                                    placeholder="owner/repo (optional)"
                                    value={channelForm.data.github_repo}
                                    onChange={(e) => channelForm.setData('github_repo', e.target.value)}
                                    className="w-full rounded border border-zinc-700 bg-zinc-900 px-2 py-1 text-xs text-white focus:border-indigo-500 focus:outline-none"
                                />
                                <div className="flex justify-end gap-1.5">
                                    <button
                                        type="button"
                                        onClick={() => setShowNewChannel(false)}
                                        className="rounded px-2 py-1 text-xs text-zinc-400 hover:text-white"
                                    >
                                        Cancel
                                    </button>
                                    <button
                                        type="submit"
                                        disabled={channelForm.processing}
                                        className="rounded bg-indigo-600 px-2.5 py-1 text-xs font-medium text-white hover:bg-indigo-500"
                                    >
                                        Create
                                    </button>
                                </div>
                            </form>
                        )}

                        <nav className="space-y-0.5 text-sm">
                            {sidebar.channels.map((ch) => (
                                <Link
                                    key={ch.id}
                                    href={`/channels/${ch.slug}`}
                                    className={`flex items-center justify-between rounded-md px-2 py-1.5 transition ${
                                        activeNav === 'board' && activeChannelSlug === ch.slug
                                            ? 'bg-indigo-500/20 font-medium text-indigo-300'
                                            : 'text-zinc-300 hover:bg-zinc-800'
                                    }`}
                                >
                                    <span className="truncate"># {ch.slug}</span>
                                    {ch.github_repo && (
                                        <span className="ml-1 truncate text-[10px] text-zinc-500">GH</span>
                                    )}
                                </Link>
                            ))}
                        </nav>
                    </div>

                    <div>
                        <div className="mb-1.5 px-2 text-[11px] font-semibold tracking-wider text-zinc-500 uppercase">
                            Humans & Agents
                        </div>
                        <div className="space-y-1 text-xs">
                            {sidebar.identities.map((id) => {
                                const unread = sidebar.unreadCounts?.[String(id.id)] ?? 0;
                                return (
                                    <Link
                                        key={id.id}
                                        href={`/inbox?identity_id=${id.id}`}
                                        className="flex items-center justify-between rounded-md px-2 py-1 text-zinc-300 transition hover:bg-zinc-800"
                                    >
                                        <span className="flex min-w-0 items-center gap-2">
                                            <span
                                                className={`h-2 w-2 shrink-0 rounded-full ${statusDotClass(id.status)}`}
                                            />
                                            <span className="truncate">@{id.handle}</span>
                                        </span>
                                        <span className="ml-1.5 flex shrink-0 items-center gap-1">
                                            <span className="rounded bg-zinc-800 px-1.5 py-0.5 text-[10px] text-zinc-400">
                                                {vendorLabel(id.vendor)}
                                            </span>
                                            {unread > 0 && (
                                                <span className="rounded-full bg-amber-500/20 px-1.5 py-0.5 text-[10px] font-medium text-amber-300">
                                                    {unread}
                                                </span>
                                            )}
                                        </span>
                                    </Link>
                                );
                            })}
                        </div>
                    </div>
                </div>

                <div className="flex items-center justify-between border-t border-zinc-800 px-3 py-2.5 text-xs">
                    <div className="min-w-0">
                        <div className="truncate font-medium text-zinc-200">{auth.user?.name}</div>
                        <div className="truncate text-zinc-500">{auth.user?.email}</div>
                    </div>
                    <button
                        type="button"
                        onClick={() => router.post('/logout')}
                        className="rounded px-2 py-1 text-zinc-400 hover:bg-zinc-800 hover:text-white"
                    >
                        Sign out
                    </button>
                </div>
            </aside>

            <main className="flex min-w-0 flex-1 flex-col overflow-hidden">
                {typeof flash.success === 'string' && (
                    <div className="border-b border-emerald-800/60 bg-emerald-950/60 px-4 py-2 text-xs text-emerald-300">
                        {flash.success}
                    </div>
                )}
                {typeof flash.error === 'string' && (
                    <div className="border-b border-rose-800/60 bg-rose-950/60 px-4 py-2 text-xs text-rose-300">
                        {flash.error}
                    </div>
                )}
                {children}
            </main>
        </div>
    );
}
