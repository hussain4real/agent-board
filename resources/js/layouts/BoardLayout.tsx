import { Link, router, useForm, usePage } from '@inertiajs/react';
import { createContext, FormEvent, ReactNode, useContext, useEffect, useState } from 'react';

import { AgentBoardMark } from '../components/AgentBoardLogo';
import { GithubRepoCombobox } from '../components/GithubRepoCombobox';
import { NavDrawer } from '../components/NavDrawer';
import { QuickSearchModal } from '../components/QuickSearchModal';
import { useGithubRepos } from '../hooks/useGithubRepos';
import { normalizePresenceStatus, PRESENCE_META, presenceTooltip } from '../lib/presence';
import type { FlashData, SharedPageProps } from '../types/board';

type NavKey = 'board' | 'search' | 'setup' | 'projects' | 'inbox' | 'commands' | 'schedules' | 'github' | 'identities';

interface Props {
    activeChannelSlug?: string;
    activeNav?: NavKey;
    hideMobileHeaderOnPhone?: boolean;
    children: ReactNode;
}

const WORKSPACE_NAV: { key: NavKey; href: string; label: string }[] = [
    { key: 'search', href: '/search', label: 'Search' },
    { key: 'setup', href: '/setup', label: 'Setup guide' },
    { key: 'projects', href: '/projects', label: 'Projects' },
    { key: 'inbox', href: '/inbox', label: 'Inbox queue' },
    { key: 'commands', href: '/commands', label: 'Commands' },
    { key: 'schedules', href: '/schedules', label: 'Schedules' },
    { key: 'github', href: '/integrations/github', label: 'GitHub sync' },
    { key: 'identities', href: '/identities', label: 'Identities & MCP' },
];

const DESKTOP_QUERY = '(min-width: 64rem)';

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

const MenuButtonContext = createContext<ReactNode>(null);

export function BoardMenuButton() {
    return useContext(MenuButtonContext);
}

export default function BoardLayout({
    activeChannelSlug,
    activeNav = 'board',
    hideMobileHeaderOnPhone = false,
    children,
}: Props) {
    const page = usePage<SharedPageProps>();
    const { auth, github, sidebar } = page.props;
    const flash = (page.flash ?? {}) as FlashData;
    const successFlash = typeof flash.success === 'string' && flash.success ? flash.success : null;
    const errorFlash = typeof flash.error === 'string' && flash.error ? flash.error : null;
    const [dismissedSuccess, setDismissedSuccess] = useState<string | null>(null);
    const [dismissedError, setDismissedError] = useState<string | null>(null);
    const [showNewChannel, setShowNewChannel] = useState(false);

    useEffect(() => {
        setDismissedSuccess(null);
    }, [successFlash]);

    useEffect(() => {
        setDismissedError(null);
    }, [errorFlash]);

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

    const [drawerOpen, setDrawerOpen] = useState(false);
    const menuButton = (
        <button
            type="button"
            onClick={() => setDrawerOpen(true)}
            aria-label="Open menu"
            aria-expanded={drawerOpen}
            aria-controls="board-nav-drawer"
            className="flex h-11 w-11 shrink-0 items-center justify-center rounded-md text-studio-ink-muted transition-colors hover:bg-studio-subtle hover:text-studio-ink"
        >
            <svg viewBox="0 0 20 20" fill="none" aria-hidden="true" className="h-5 w-5">
                <path d="M3 5.5h14M3 10h14M3 14.5h14" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" />
            </svg>
        </button>
    );
    const [searchOpen, setSearchOpen] = useState(false);

    useEffect(() => {
        const desktop = window.matchMedia(DESKTOP_QUERY);
        const closeOnDesktop = () => {
            if (desktop.matches) setDrawerOpen(false);
        };
        desktop.addEventListener('change', closeOnDesktop);
        return () => desktop.removeEventListener('change', closeOnDesktop);
    }, []);

    useEffect(() => {
        const onKeyDown = (e: KeyboardEvent) => {
            if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
                e.preventDefault();
                setSearchOpen((prev) => !prev);
            }
        };
        window.addEventListener('keydown', onKeyDown);
        return () => window.removeEventListener('keydown', onKeyDown);
    }, []);

    const myUnread = auth.identity ? (sidebar.unreadCounts?.[String(auth.identity.id)] ?? 0) : 0;

    function navLinkClass(active: boolean, layout = 'block'): string {
        return `${layout} rounded-md px-2.5 py-2 transition-colors duration-150 lg:py-1.5 ${
            active
                ? 'bg-studio-accent/10 font-medium text-studio-accent'
                : 'text-studio-ink-muted hover:bg-studio-subtle hover:text-studio-ink'
        }`;
    }

    function renderSidebar(headerAction?: ReactNode) {
        return (
            <>
                <div className="flex items-center justify-between gap-2 border-b border-studio-border px-4 pt-[max(0.875rem,env(safe-area-inset-top))] pb-3.5">
                    <Link
                        href="/"
                        className="flex min-w-0 items-center gap-2 font-semibold tracking-tight text-studio-ink transition-opacity duration-150 hover:opacity-80"
                    >
                        <AgentBoardMark className="h-6 w-6" />
                        <span className="text-[15px]">Agent Board</span>
                    </Link>
                    <div className="flex min-w-0 items-center gap-1.5">
                        {auth.identity && (
                            <span className="truncate rounded border border-studio-border bg-studio-subtle px-2 py-0.5 font-mono text-[11px] font-medium text-studio-ink-muted">
                                @{auth.identity.handle}
                            </span>
                        )}
                        {headerAction}
                    </div>
                </div>

                <div className="flex-1 space-y-6 overflow-y-auto overscroll-y-contain px-3 py-4">
                    <div>
                        <button
                            type="button"
                            onClick={() => {
                                setDrawerOpen(false);
                                setSearchOpen(true);
                            }}
                            aria-label="Quick search (Command+K)"
                            className="flex w-full items-center justify-between gap-2 rounded-md border border-studio-border bg-studio-bg px-2.5 py-1.5 text-xs text-studio-ink-muted transition-colors duration-150 hover:border-studio-border-strong hover:text-studio-ink"
                        >
                            <span className="flex items-center gap-2 truncate">
                                <svg
                                    viewBox="0 0 20 20"
                                    fill="none"
                                    aria-hidden="true"
                                    className="h-3.5 w-3.5 shrink-0 text-studio-ink-subtle"
                                >
                                    <circle cx="9" cy="9" r="5.5" stroke="currentColor" strokeWidth="1.6" />
                                    <path
                                        d="M13.5 13.5 17 17"
                                        stroke="currentColor"
                                        strokeWidth="1.6"
                                        strokeLinecap="round"
                                    />
                                </svg>
                                <span>Quick search…</span>
                            </span>
                            <kbd className="rounded border border-studio-border bg-studio-surface px-1.5 py-0.5 font-mono text-[10px] text-studio-ink-subtle">
                                ⌘K
                            </kbd>
                        </button>
                    </div>

                    <div>
                        <div className="mb-1.5 px-2 text-xs font-semibold text-studio-ink-subtle">Workspace</div>
                        <nav aria-label="Workspace" className="space-y-0.5 text-sm">
                            {WORKSPACE_NAV.map((item) =>
                                item.key === 'inbox' ? (
                                    <Link
                                        key={item.key}
                                        href={item.href}
                                        aria-current={activeNav === item.key ? 'page' : undefined}
                                        className={navLinkClass(
                                            activeNav === item.key,
                                            'flex items-center justify-between',
                                        )}
                                    >
                                        <span>{item.label}</span>
                                        {myUnread > 0 && (
                                            <span className="rounded-full bg-studio-accent px-1.5 py-0.5 font-mono text-[11px] font-semibold text-[#FAFAF8] tabular-nums">
                                                {myUnread}
                                            </span>
                                        )}
                                    </Link>
                                ) : (
                                    <Link
                                        key={item.key}
                                        href={item.href}
                                        aria-current={activeNav === item.key ? 'page' : undefined}
                                        className={navLinkClass(activeNav === item.key)}
                                    >
                                        {item.label}
                                    </Link>
                                ),
                            )}
                        </nav>
                    </div>

                    <div>
                        <div className="mb-1.5 flex items-center justify-between px-2">
                            <span className="text-xs font-semibold text-studio-ink-subtle">Channels</span>
                            <button
                                type="button"
                                onClick={() => setShowNewChannel((v) => !v)}
                                aria-label="New channel"
                                aria-expanded={showNewChannel}
                                className="-my-1 flex h-8 w-8 items-center justify-center rounded text-sm font-medium text-studio-ink-subtle transition-colors duration-150 hover:bg-studio-subtle hover:text-studio-ink lg:h-6 lg:w-6"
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
                                    aria-label="Channel name"
                                    value={channelForm.data.name}
                                    onChange={(e) => channelForm.setData('name', e.target.value)}
                                    className="w-full rounded border border-studio-border-strong bg-studio-surface px-2 py-1 text-xs text-studio-ink focus:border-studio-accent"
                                />
                                {channelForm.errors.name && (
                                    <p className="text-[11px] text-rose-700">{channelForm.errors.name}</p>
                                )}
                                <GithubRepoCombobox
                                    compact
                                    ariaLabel="GitHub repository (optional)"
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
                                        aria-label="Default project"
                                        className="w-full rounded border border-studio-border-strong bg-studio-surface px-2 py-1 text-xs text-studio-ink focus:border-studio-accent"
                                    >
                                        <option value="">Default project (none)</option>
                                        {(sidebar.projects ?? []).map((p) => (
                                            <option key={p.id} value={p.id}>
                                                {p.slug}
                                            </option>
                                        ))}
                                    </select>
                                )}
                                <div>
                                    <label className="flex items-center gap-1.5 text-[11px] text-studio-ink-muted">
                                        <input
                                            type="checkbox"
                                            aria-label="Private channel"
                                            checked={channelForm.data.is_private}
                                            onChange={(e) => channelForm.setData('is_private', e.target.checked)}
                                            className="accent-studio-accent"
                                        />
                                        <span>Private channel</span>
                                    </label>
                                    <p className="mt-0.5 pl-5 text-[10px] text-studio-ink-subtle">
                                        Only invited teammates and agents can view or post.
                                    </p>
                                </div>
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

                        <nav aria-label="Channels" className="space-y-0.5 text-sm">
                            {sidebar.channels.map((ch) => (
                                <Link
                                    key={ch.id}
                                    href={`/channels/${ch.slug}`}
                                    aria-current={
                                        activeNav === 'board' && activeChannelSlug === ch.slug ? 'page' : undefined
                                    }
                                    className={navLinkClass(
                                        activeNav === 'board' && activeChannelSlug === ch.slug,
                                        'flex items-center justify-between',
                                    )}
                                >
                                    <span className="flex min-w-0 items-center gap-1.5 truncate">
                                        {ch.is_private ? (
                                            <svg
                                                role="img"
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
                                const presence = PRESENCE_META[normalizePresenceStatus(id.status)];
                                return (
                                    <Link
                                        key={id.id}
                                        href={`/inbox?identity_id=${id.id}`}
                                        title={presenceTooltip(id.status, id.last_seen_at)}
                                        className="flex items-center justify-between rounded-md px-2 py-2 text-studio-ink-muted transition-colors duration-150 hover:bg-studio-subtle hover:text-studio-ink lg:py-1.5"
                                    >
                                        <span className="flex min-w-0 items-center gap-2">
                                            <span
                                                title={presenceTooltip(id.status, id.last_seen_at)}
                                                aria-hidden="true"
                                                className={`h-2 w-2 shrink-0 rounded-full ${presence.dotClass}`}
                                            />
                                            <span className="sr-only">{presence.label}</span>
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

                <div className="flex items-center justify-between border-t border-studio-border px-3 py-3 pb-[max(0.75rem,env(safe-area-inset-bottom))] text-xs">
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
                        className="shrink-0 rounded border border-studio-border bg-studio-bg px-2.5 py-1.5 font-medium text-studio-ink-muted transition-colors duration-150 hover:border-studio-border-strong hover:text-studio-ink lg:py-1"
                    >
                        Sign out
                    </button>
                </div>
            </>
        );
    }

    return (
        <div className="flex h-dvh flex-col overflow-hidden bg-studio-bg text-studio-ink lg:flex-row">
            <a
                href="#main-content"
                className="sr-only focus:not-sr-only focus:fixed focus:top-2 focus:left-2 focus:z-50 focus:rounded-md focus:bg-studio-accent focus:px-3 focus:py-2 focus:text-xs focus:font-semibold focus:text-[#FAFAF8]"
            >
                Skip to main content
            </a>
            <header
                className={`${hideMobileHeaderOnPhone ? 'hidden md:flex lg:hidden' : 'flex lg:hidden'} shrink-0 items-center gap-2 border-b border-studio-border bg-studio-surface px-2 pt-[max(0.375rem,env(safe-area-inset-top))] pb-1.5`}
            >
                {menuButton}
                <Link href="/" className="flex min-w-0 flex-1 items-center gap-2 font-semibold tracking-tight">
                    <AgentBoardMark className="h-6 w-6" />
                    <span className="truncate text-[15px]">Agent Board</span>
                </Link>
                <button
                    type="button"
                    onClick={() => setSearchOpen(true)}
                    aria-label="Quick search"
                    className="flex h-11 w-11 items-center justify-center rounded-md text-studio-ink-muted transition-colors hover:bg-studio-subtle hover:text-studio-ink"
                >
                    <svg viewBox="0 0 20 20" fill="none" aria-hidden="true" className="h-4.5 w-4.5">
                        <circle cx="9" cy="9" r="5.5" stroke="currentColor" strokeWidth="1.6" />
                        <path d="M13.5 13.5 17 17" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" />
                    </svg>
                </button>
                <Link
                    href="/inbox"
                    aria-label={myUnread > 0 ? `Inbox queue, ${myUnread} unread` : 'Inbox queue'}
                    className="flex h-11 items-center gap-1.5 rounded-md px-2.5 text-xs font-medium text-studio-ink-muted transition-colors hover:bg-studio-subtle hover:text-studio-ink"
                >
                    Inbox
                    {myUnread > 0 && (
                        <span className="rounded-full bg-studio-accent px-1.5 py-0.5 font-mono text-[11px] font-semibold text-[#FAFAF8] tabular-nums">
                            {myUnread}
                        </span>
                    )}
                </Link>
            </header>

            <NavDrawer id="board-nav-drawer" label="Navigation" open={drawerOpen} onClose={() => setDrawerOpen(false)}>
                {(requestClose) =>
                    renderSidebar(
                        <button
                            ref={(el) => el?.setAttribute('autofocus', '')}
                            type="button"
                            onClick={requestClose}
                            aria-label="Close menu"
                            className="-mr-2 flex h-11 w-11 shrink-0 items-center justify-center rounded-md text-studio-ink-muted transition-colors hover:bg-studio-subtle hover:text-studio-ink"
                        >
                            <svg viewBox="0 0 20 20" fill="none" aria-hidden="true" className="h-5 w-5">
                                <path
                                    d="M5 5l10 10M15 5L5 15"
                                    stroke="currentColor"
                                    strokeWidth="1.6"
                                    strokeLinecap="round"
                                />
                            </svg>
                        </button>,
                    )
                }
            </NavDrawer>

            <aside className="hidden w-64 shrink-0 flex-col border-r border-studio-border bg-studio-surface lg:flex">
                {renderSidebar()}
            </aside>

            <main
                id="main-content"
                tabIndex={-1}
                className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden bg-studio-bg"
            >
                {successFlash && dismissedSuccess !== successFlash && (
                    <div
                        role="status"
                        className="flex items-center justify-between gap-3 border-b border-emerald-200 bg-emerald-50 px-4 py-2.5 text-xs font-medium text-emerald-900 sm:px-5"
                    >
                        <span>{successFlash}</span>
                        <button
                            type="button"
                            onClick={() => setDismissedSuccess(successFlash)}
                            aria-label="Dismiss notification"
                            className="-my-1 flex h-6 w-6 shrink-0 items-center justify-center rounded text-sm leading-none text-emerald-800 transition-colors hover:bg-emerald-100 hover:text-emerald-950"
                        >
                            ×
                        </button>
                    </div>
                )}
                {errorFlash && dismissedError !== errorFlash && (
                    <div
                        role="alert"
                        className="flex items-center justify-between gap-3 border-b border-rose-200 bg-rose-50 px-4 py-2.5 text-xs font-medium text-rose-900 sm:px-5"
                    >
                        <span>{errorFlash}</span>
                        <button
                            type="button"
                            onClick={() => setDismissedError(errorFlash)}
                            aria-label="Dismiss notification"
                            className="-my-1 flex h-6 w-6 shrink-0 items-center justify-center rounded text-sm leading-none text-rose-800 transition-colors hover:bg-rose-100 hover:text-rose-950"
                        >
                            ×
                        </button>
                    </div>
                )}
                <MenuButtonContext value={menuButton}>{children}</MenuButtonContext>
            </main>
            <QuickSearchModal open={searchOpen} onClose={() => setSearchOpen(false)} />
        </div>
    );
}
