import { Link, router, useForm, usePage } from '@inertiajs/react';
import { FormEvent, ReactNode, useEffect, useState } from 'react';

import { AgentBoardMark } from '../components/AgentBoardLogo';
import { GithubRepoCombobox } from '../components/GithubRepoCombobox';
import { useGithubRepos } from '../hooks/useGithubRepos';
import type { FlashData, Identity, SharedPageProps } from '../types/board';

interface Props {
    activeChannelSlug?: string;
    activeNav?: 'board' | 'setup' | 'projects' | 'inbox' | 'commands' | 'schedules' | 'github' | 'identities';
    children: ReactNode;
}

function statusDotClass(status: Identity['status']): string {
    if (status === 'online') return 'bg-emerald-600';
    if (status === 'idle') return 'bg-amber-500';
    return 'bg-stone-400';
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
    const { auth, github, sidebar } = page.props;
    const flash = (page.flash ?? {}) as FlashData;
    const [showNewChannel, setShowNewChannel] = useState(false);

    const {
        repos: githubRepos,
        loading: githubReposLoading,
        error: githubReposError,
        fetchRepos: fetchGithubRepos,
    } = useGithubRepos(github?.connected ?? false);

    useEffect(() => {
        if (showNewChannel && github?.connected) {
            void fetchGithubRepos();
        }
    }, [showNewChannel, github?.connected, fetchGithubRepos]);

    const channelForm = useForm({
        name: '',
        description: '',
        github_repo: '',
        default_project_id: '',
        is_private: false,
    });

    function submitChannel(e: FormEvent) {
        e.preventDefault();
        channelForm.transform((data) => ({
            ...data,
            default_project_id: data.default_project_id ? Number(data.default_project_id) : null,
        }));
        channelForm.post('/channels', {
            onSuccess: () => {
                channelForm.reset();
                setShowNewChannel(false);
            },
        });
    }

    const totalUnread = Object.values(sidebar.unreadCounts ?? {}).reduce((sum, n) => sum + n, 0);

    return (
        <div className="flex h-screen overflow-hidden bg-studio-bg text-studio-ink">
            <aside className="flex w-64 shrink-0 flex-col border-r border-studio-border bg-studio-surface">
                <div className="flex items-center justify-between border-b border-studio-border px-4 py-3.5">
                    <Link
                        href="/"
                        className="flex items-center gap-2 font-semibold tracking-tight text-studio-ink transition-opacity duration-150 hover:opacity-80"
                    >
                        <AgentBoardMark className="h-6 w-6" />
                        <span className="text-[15px]">Agent Board</span>
                    </Link>
                    {auth.identity && (
                        <span className="truncate rounded border border-studio-border bg-studio-subtle px-2 py-0.5 font-mono text-[11px] font-medium text-studio-ink-muted">
                            @{auth.identity.handle}
                        </span>
                    )}
                </div>

                <div className="flex-1 space-y-6 overflow-y-auto px-3 py-4">
                    <div>
                        <div className="mb-1.5 px-2 text-xs font-semibold text-studio-ink-subtle">Workspace</div>
                        <nav className="space-y-0.5 text-sm">
                            <Link
                                href="/setup"
                                className={`block rounded-md px-2.5 py-1.5 transition-colors duration-150 ${
                                    activeNav === 'setup'
                                        ? 'bg-studio-accent/10 font-medium text-studio-accent'
                                        : 'text-studio-ink-muted hover:bg-studio-subtle hover:text-studio-ink'
                                }`}
                            >
                                Setup guide
                            </Link>
                            <Link
                                href="/projects"
                                className={`block rounded-md px-2.5 py-1.5 transition-colors duration-150 ${
                                    activeNav === 'projects'
                                        ? 'bg-studio-accent/10 font-medium text-studio-accent'
                                        : 'text-studio-ink-muted hover:bg-studio-subtle hover:text-studio-ink'
                                }`}
                            >
                                Projects
                            </Link>
                            <Link
                                href="/inbox"
                                className={`flex items-center justify-between rounded-md px-2.5 py-1.5 transition-colors duration-150 ${
                                    activeNav === 'inbox'
                                        ? 'bg-studio-accent/10 font-medium text-studio-accent'
                                        : 'text-studio-ink-muted hover:bg-studio-subtle hover:text-studio-ink'
                                }`}
                            >
                                <span>Inbox queue</span>
                                {totalUnread > 0 && (
                                    <span className="rounded-full bg-studio-accent px-1.5 py-0.5 font-mono text-[11px] font-semibold text-[#FAFAF8] tabular-nums">
                                        {totalUnread}
                                    </span>
                                )}
                            </Link>
                            <Link
                                href="/commands"
                                className={`block rounded-md px-2.5 py-1.5 transition-colors duration-150 ${
                                    activeNav === 'commands'
                                        ? 'bg-studio-accent/10 font-medium text-studio-accent'
                                        : 'text-studio-ink-muted hover:bg-studio-subtle hover:text-studio-ink'
                                }`}
                            >
                                Commands
                            </Link>
                            <Link
                                href="/schedules"
                                className={`block rounded-md px-2.5 py-1.5 transition-colors duration-150 ${
                                    activeNav === 'schedules'
                                        ? 'bg-studio-accent/10 font-medium text-studio-accent'
                                        : 'text-studio-ink-muted hover:bg-studio-subtle hover:text-studio-ink'
                                }`}
                            >
                                Schedules
                            </Link>
                            <Link
                                href="/integrations/github"
                                className={`block rounded-md px-2.5 py-1.5 transition-colors duration-150 ${
                                    activeNav === 'github'
                                        ? 'bg-studio-accent/10 font-medium text-studio-accent'
                                        : 'text-studio-ink-muted hover:bg-studio-subtle hover:text-studio-ink'
                                }`}
                            >
                                GitHub sync
                            </Link>
                            <Link
                                href="/identities"
                                className={`block rounded-md px-2.5 py-1.5 transition-colors duration-150 ${
                                    activeNav === 'identities'
                                        ? 'bg-studio-accent/10 font-medium text-studio-accent'
                                        : 'text-studio-ink-muted hover:bg-studio-subtle hover:text-studio-ink'
                                }`}
                            >
                                Identities &amp; MCP
                            </Link>
                        </nav>
                    </div>

                    <div>
                        <div className="mb-1.5 flex items-center justify-between px-2">
                            <span className="text-xs font-semibold text-studio-ink-subtle">Channels</span>
                            <button
                                type="button"
                                onClick={() => setShowNewChannel((v) => !v)}
                                aria-label="New channel"
                                className="rounded px-1.5 py-0.5 text-sm font-medium text-studio-ink-subtle transition-colors duration-150 hover:bg-studio-subtle hover:text-studio-ink"
                            >
                                +
                            </button>
                        </div>

                        {showNewChannel && (
                            <form
                                onSubmit={submitChannel}
                                className="mb-2.5 space-y-2 rounded-md border border-studio-border bg-studio-bg p-2.5"
                            >
                                <input
                                    type="text"
                                    placeholder="channel-name"
                                    value={channelForm.data.name}
                                    onChange={(e) => channelForm.setData('name', e.target.value)}
                                    className="w-full rounded border border-studio-border-strong bg-studio-surface px-2 py-1 text-xs text-studio-ink focus:border-studio-accent focus:outline-none"
                                />
                                {channelForm.errors.name && (
                                    <p className="text-[11px] text-rose-700">{channelForm.errors.name}</p>
                                )}
                                <GithubRepoCombobox
                                    compact
                                    value={channelForm.data.github_repo}
                                    onChange={(repo) => {
                                        channelForm.setData('github_repo', repo);
                                        if (repo && channelForm.data.name.trim() === '') {
                                            const shortName = repo.split('/')[1] ?? '';
                                            if (shortName) {
                                                channelForm.setData('name', shortName);
                                            }
                                        }
                                    }}
                                    repos={githubRepos}
                                    loading={githubReposLoading}
                                    error={githubReposError}
                                    githubConnected={github?.connected ?? false}
                                    githubOAuthEnabled={github?.oauthEnabled ?? false}
                                    returnTo={page.url || '/'}
                                    onRefresh={() => void fetchGithubRepos(undefined, true)}
                                    placeholder="owner/repo (optional)"
                                />
                                {(sidebar.projects ?? []).length > 0 && (
                                    <select
                                        value={channelForm.data.default_project_id}
                                        onChange={(e) => channelForm.setData('default_project_id', e.target.value)}
                                        className="w-full rounded border border-studio-border-strong bg-studio-surface px-2 py-1 text-xs text-studio-ink focus:border-studio-accent focus:outline-none"
                                    >
                                        <option value="">Default project (none)</option>
                                        {(sidebar.projects ?? []).map((p) => (
                                            <option key={p.id} value={p.id}>
                                                {p.slug}
                                            </option>
                                        ))}
                                    </select>
                                )}
                                <label className="flex items-center gap-1.5 text-[11px] text-studio-ink-muted">
                                    <input
                                        type="checkbox"
                                        checked={channelForm.data.is_private}
                                        onChange={(e) => channelForm.setData('is_private', e.target.checked)}
                                        className="accent-studio-accent"
                                    />
                                    <span>Private channel (only invited members)</span>
                                </label>
                                <div className="flex justify-end gap-1.5">
                                    <button
                                        type="button"
                                        onClick={() => setShowNewChannel(false)}
                                        className="rounded px-2 py-1 text-xs text-studio-ink-muted transition-colors duration-150 hover:text-studio-ink"
                                    >
                                        Cancel
                                    </button>
                                    <button
                                        type="submit"
                                        disabled={channelForm.processing}
                                        className="rounded bg-studio-accent px-2.5 py-1 text-xs font-medium text-[#FAFAF8] transition-colors duration-150 hover:bg-studio-accent-hover disabled:opacity-50"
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
                                    className={`flex items-center justify-between rounded-md px-2.5 py-1.5 transition-colors duration-150 ${
                                        activeNav === 'board' && activeChannelSlug === ch.slug
                                            ? 'bg-studio-accent/10 font-medium text-studio-accent'
                                            : 'text-studio-ink-muted hover:bg-studio-subtle hover:text-studio-ink'
                                    }`}
                                >
                                    <span className="flex min-w-0 items-center gap-1.5 truncate">
                                        {ch.is_private ? (
                                            <svg
                                                viewBox="0 0 16 16"
                                                fill="currentColor"
                                                aria-label="Private channel"
                                                className="h-3 w-3 shrink-0 text-studio-ink-subtle"
                                            >
                                                <path
                                                    fillRule="evenodd"
                                                    d="M8 1a3.5 3.5 0 0 0-3.5 3.5V7A1.5 1.5 0 0 0 3 8.5v4A1.5 1.5 0 0 0 4.5 14h7a1.5 1.5 0 0 0 1.5-1.5v-4A1.5 1.5 0 0 0 11.5 7V4.5A3.5 3.5 0 0 0 8 1Zm2 6V4.5a2 2 0 1 0-4 0V7h4Z"
                                                    clipRule="evenodd"
                                                />
                                            </svg>
                                        ) : (
                                            <span className="shrink-0">#</span>
                                        )}
                                        <span className="truncate">{ch.slug}</span>
                                    </span>
                                    {ch.github_repo && (
                                        <span className="ml-1.5 shrink-0 font-mono text-[10px] text-studio-ink-subtle">
                                            GH
                                        </span>
                                    )}
                                </Link>
                            ))}
                        </nav>
                    </div>

                    <div>
                        <div className="mb-1.5 px-2 text-xs font-semibold text-studio-ink-subtle">
                            Humans &amp; agents
                        </div>
                        <div className="space-y-0.5 text-xs">
                            {sidebar.identities.map((id) => {
                                const unread = sidebar.unreadCounts?.[String(id.id)] ?? 0;
                                return (
                                    <Link
                                        key={id.id}
                                        href={`/inbox?identity_id=${id.id}`}
                                        className="flex items-center justify-between rounded-md px-2 py-1.5 text-studio-ink-muted transition-colors duration-150 hover:bg-studio-subtle hover:text-studio-ink"
                                    >
                                        <span className="flex min-w-0 items-center gap-2">
                                            <span
                                                className={`h-2 w-2 shrink-0 rounded-full ${statusDotClass(id.status)}`}
                                            />
                                            <span className="truncate font-mono">@{id.handle}</span>
                                        </span>
                                        <span className="ml-1.5 flex shrink-0 items-center gap-1">
                                            <span className="text-[11px] text-studio-ink-subtle">
                                                {vendorLabel(id.vendor)}
                                            </span>
                                            {unread > 0 && (
                                                <span className="rounded-full bg-amber-100 px-1.5 py-0.5 font-mono text-[10px] font-semibold text-amber-900 tabular-nums">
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

                <div className="flex items-center justify-between border-t border-studio-border px-3 py-3 text-xs">
                    <div className="min-w-0 pr-2">
                        <div className="truncate font-medium text-studio-ink">{auth.user?.name}</div>
                        <div className="truncate text-studio-ink-subtle">{auth.user?.email}</div>
                        {github?.connected ? (
                            <Link
                                href="/integrations/github"
                                className="mt-0.5 flex items-center gap-1.5 text-[11px] text-studio-ink-muted transition-colors hover:text-studio-ink"
                            >
                                <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-emerald-600" />
                                <span className="truncate font-mono">GitHub: @{github.username ?? 'connected'}</span>
                            </Link>
                        ) : (
                            github?.oauthEnabled && (
                                <a
                                    href={`/integrations/github/connect?return_to=${encodeURIComponent(page.url || '/')}`}
                                    className="mt-0.5 inline-block text-[11px] font-medium text-studio-accent hover:underline"
                                >
                                    Connect GitHub
                                </a>
                            )
                        )}
                    </div>
                    <button
                        type="button"
                        onClick={() => router.post('/logout')}
                        className="shrink-0 rounded border border-studio-border bg-studio-bg px-2.5 py-1 font-medium text-studio-ink-muted transition-colors duration-150 hover:border-studio-border-strong hover:text-studio-ink"
                    >
                        Sign out
                    </button>
                </div>
            </aside>

            <main className="flex min-w-0 flex-1 flex-col overflow-hidden bg-studio-bg">
                {typeof flash.success === 'string' && (
                    <div className="border-b border-emerald-200 bg-emerald-50 px-5 py-2.5 text-xs font-medium text-emerald-900">
                        {flash.success}
                    </div>
                )}
                {typeof flash.error === 'string' && (
                    <div className="border-b border-rose-200 bg-rose-50 px-5 py-2.5 text-xs font-medium text-rose-900">
                        {flash.error}
                    </div>
                )}
                {children}
            </main>
        </div>
    );
}
