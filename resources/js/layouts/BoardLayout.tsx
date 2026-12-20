import { Link, router, useForm, usePage } from '@inertiajs/react';
import { createContext, FormEvent, ReactNode, useContext, useEffect, useLayoutEffect, useRef, useState } from 'react';

import { AgentBoardMark } from '../components/AgentBoardLogo';
import { GithubRepoCombobox, nameForRepository } from '../components/GithubRepoCombobox';
import { Icon } from '../components/Icon';
import { NavDrawer } from '../components/NavDrawer';
import { QuickSearchModal } from '../components/QuickSearchModal';
import { Avatar, Dialog, FormErrors, NetworkNotice, Presence } from '../components/Workspace';
import { useGithubRepos } from '../hooks/useGithubRepos';
import { destinations, NavKey } from '../lib/navigation';
import type { FlashData, SharedPageProps } from '../types/board';

interface Props {
    activeChannelSlug?: string;
    activeNav?: NavKey;
    hideMobileHeaderOnPhone?: boolean;
    children: ReactNode;
}

const MenuButtonContext = createContext<ReactNode>(null);

export function BoardMenuButton() {
    return useContext(MenuButtonContext);
}

function NewChannel({ open, onClose }: { open: boolean; onClose: () => void }) {
    const {
        props: { github, sidebar },
        url,
    } = usePage<SharedPageProps>();
    const { repos, loading, error, fetchRepos } = useGithubRepos(github?.connected ?? false);
    useEffect(() => {
        if (open && github?.connected) void fetchRepos();
    }, [open, github?.connected, fetchRepos]);

    const form = useForm({ name: '', description: '', github_repo: '', default_project_id: '', is_private: false });
    function submit(e: FormEvent) {
        e.preventDefault();
        if (form.processing) return;
        form.transform((data) => ({
            ...data,
            default_project_id: data.default_project_id ? Number(data.default_project_id) : null,
        }));
        form.post('/channels', {
            onSuccess: () => {
                form.reset();
                onClose();
            },
        });
    }

    return (
        <Dialog title="New channel" open={open} onClose={onClose}>
            <form onSubmit={submit} className="form-stack">
                <label className="field">
                    Channel name
                    <input
                        data-initial-focus
                        maxLength={80}
                        required
                        value={form.data.name}
                        onChange={(e) => form.setData('name', e.target.value)}
                        placeholder="e.g. engineering"
                    />
                </label>
                <label className="field">
                    Description (optional)
                    <input
                        value={form.data.description}
                        onChange={(e) => form.setData('description', e.target.value)}
                        placeholder="What will you discuss here?"
                    />
                </label>
                <div className="field">
                    <label htmlFor="channel-repo">GitHub repository (optional)</label>
                    <GithubRepoCombobox
                        id="channel-repo"
                        value={form.data.github_repo}
                        onChange={(repo) => {
                            form.setData((data) => ({
                                ...data,
                                github_repo: repo,
                                name: nameForRepository(data.name, data.github_repo, repo),
                            }));
                        }}
                        repos={repos}
                        loading={loading}
                        error={error}
                        githubConnected={github?.connected ?? false}
                        githubOAuthEnabled={github?.oauthEnabled ?? false}
                        returnTo={url || '/'}
                        onRefresh={() => void fetchRepos(undefined, true)}
                    />
                </div>
                {!!sidebar.projects?.length && (
                    <label className="field">
                        Default project
                        <select
                            value={form.data.default_project_id}
                            onChange={(e) => form.setData('default_project_id', e.target.value)}
                        >
                            <option value="">No default project</option>
                            {sidebar.projects.map((p) => (
                                <option key={p.id} value={p.id}>
                                    {p.slug}
                                </option>
                            ))}
                        </select>
                    </label>
                )}
                <div>
                    <label className="check">
                        <input
                            type="checkbox"
                            checked={form.data.is_private}
                            onChange={(e) => form.setData('is_private', e.target.checked)}
                        />
                        Private channel
                    </label>
                    <p className="muted mt-1 pl-6">Limit access to members and their agents.</p>
                </div>
                <FormErrors errors={form.errors} />
                <div className="form-actions">
                    <button type="button" className="btn" onClick={onClose}>
                        Cancel
                    </button>
                    <button className="btn btn-primary" disabled={form.processing}>
                        {form.processing ? 'Creating…' : 'Create channel'}
                    </button>
                </div>
            </form>
        </Dialog>
    );
}

function Notice({ message, error = false }: { message: string; error?: boolean }) {
    const [dismissed, setDismissed] = useState(false);
    if (dismissed) return null;
    return (
        <div
            role={error ? 'alert' : 'status'}
            className={`notice flex max-h-[27dvh] items-center gap-3 overflow-auto rounded-none py-1 ${error ? 'notice-error' : 'notice-success'}`}
        >
            <Icon name={error ? 'warning' : 'check'} />
            <span className="flex-1">{message}</span>
            <button aria-label="Dismiss notification" className="icon-button" onClick={() => setDismissed(true)}>
                <Icon name="close" />
            </button>
        </div>
    );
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
    const [showNewChannel, setShowNewChannel] = useState(false);
    const [drawerOpen, setDrawerOpen] = useState(false);
    const [searchOpen, setSearchOpen] = useState(false);
    const [compact, setCompact] = useState(false);
    const workspace = useRef<HTMLDivElement>(null);
    useLayoutEffect(() => {
        try {
            setCompact(window.sessionStorage.getItem('board:compact-navigation') === 'true');
        } catch {
            // Navigation still works when tab storage is disabled.
        }
    }, []);
    function toggleNavigation() {
        setCompact(!compact);
        try {
            window.sessionStorage.setItem('board:compact-navigation', String(!compact));
        } catch {
            // The current page keeps its layout.
        }
    }

    useEffect(() => {
        const viewport = window.visualViewport;
        const element = workspace.current;
        if (!viewport || !element) return;
        // Some mobile browsers resize only the visual viewport for the software keyboard.
        function fitKeyboard() {
            if (!viewport || !element) return;
            const resized = Math.abs(viewport.scale - 1) < 0.01 && viewport.height + 2 < window.innerHeight;
            element.style.setProperty('--workspace-height', resized ? viewport.height + 'px' : '100dvh');
            element.style.setProperty('--visual-top', resized ? viewport.offsetTop + 'px' : '0px');
            element.style.setProperty(
                '--keyboard-inset',
                resized ? Math.max(0, window.innerHeight - viewport.height - viewport.offsetTop) + 'px' : '0px',
            );
        }
        fitKeyboard();
        viewport.addEventListener('resize', fitKeyboard);
        viewport.addEventListener('scroll', fitKeyboard);
        return () => {
            viewport.removeEventListener('resize', fitKeyboard);
            viewport.removeEventListener('scroll', fitKeyboard);
        };
    }, []);
    const myUnread = auth.identity ? (sidebar.unreadCounts?.[String(auth.identity.id)] ?? 0) : 0;

    function showSearch() {
        setDrawerOpen(false);
        setSearchOpen(true);
    }

    useEffect(() => {
        const desktop = window.matchMedia('(min-width: 64rem)');
        const closeOnDesktop = () => {
            if (desktop.matches) setDrawerOpen(false);
        };
        desktop.addEventListener('change', closeOnDesktop);
        const onKeyDown = (e: KeyboardEvent) => {
            if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k' && !e.isComposing) {
                if (document.querySelector('dialog[open]:not(.nav-drawer, :has(.quick-search))')) return;
                e.preventDefault();
                setDrawerOpen(false);
                setSearchOpen((prev) => !prev);
            }
        };
        window.addEventListener('keydown', onKeyDown);
        return () => {
            desktop.removeEventListener('change', closeOnDesktop);
            window.removeEventListener('keydown', onKeyDown);
        };
    }, []);

    const menuButton = (
        <button
            type="button"
            onClick={() => setDrawerOpen(true)}
            aria-label="Open menu"
            aria-expanded={drawerOpen}
            aria-controls="board-nav-drawer"
            className="icon-button"
        >
            <Icon name="menu" size={21} />
        </button>
    );

    function destination(item: (typeof destinations)[number]) {
        return (
            <Link
                key={item.key}
                href={item.href}
                title={item.label}
                className="rail-link"
                aria-current={activeNav === item.key ? 'page' : undefined}
            >
                <Icon name={item.icon} size={18} />
                <span className="rail-label">{item.label}</span>
                {item.key === 'inbox' && myUnread > 0 && (
                    <span className="unread">
                        {myUnread}
                        <span className="sr-only"> unread</span>
                    </span>
                )}
            </Link>
        );
    }

    function navigation(close?: () => void) {
        return (
            <div className="rail">
                <div className="rail-head">
                    <Link href="/" className="flex min-w-0 items-center gap-2.5" aria-label="Agent Board home">
                        <AgentBoardMark className="size-8" />
                        <span className="rail-label">Agent Board</span>
                    </Link>
                    {close ? (
                        <button className="icon-button" onClick={close} aria-label="Close menu">
                            <Icon name="close" size={20} />
                        </button>
                    ) : (
                        <button
                            className="icon-button"
                            onClick={toggleNavigation}
                            aria-label={compact ? 'Expand navigation' : 'Collapse navigation'}
                            title={compact ? 'Expand navigation' : 'Collapse navigation'}
                        >
                            <Icon name="panel" size={18} />
                        </button>
                    )}
                </div>
                <div className="rail-content">
                    <button
                        className="rail-link quick-trigger"
                        onClick={showSearch}
                        aria-keyshortcuts="Meta+k Control+k"
                        aria-label="Quick search"
                        title="Quick search"
                    >
                        <Icon name="search" size={18} />
                        <span className="rail-label">Search or jump</span>
                        <kbd className="rail-label">⌘ K</kbd>
                    </button>
                    <nav aria-label="Workspace">{destinations.slice(0, 2).map(destination)}</nav>
                    <nav aria-label="Channels" className="rail-group">
                        <div className="rail-group-title">
                            <h2>Channels</h2>
                            <button
                                className="icon-button"
                                aria-label="New channel"
                                onClick={() => {
                                    setDrawerOpen(false);
                                    setShowNewChannel(true);
                                }}
                            >
                                <Icon name="plus" />
                            </button>
                        </div>
                        {sidebar.channels.map((ch) => (
                            <Link
                                key={ch.id}
                                href={`/channels/${ch.slug}`}
                                className="rail-link"
                                title={ch.slug}
                                aria-current={
                                    activeNav === 'board' && activeChannelSlug === ch.slug ? 'page' : undefined
                                }
                            >
                                <Icon name={ch.is_private ? 'lock' : 'hash'} />
                                {ch.is_private && <span className="sr-only">Private channel</span>}
                                <span className="truncate">{ch.slug}</span>
                                {ch.github_repo && (
                                    <span className="ml-auto" title={ch.github_repo}>
                                        <Icon name="branch" size={14} />
                                        <span className="sr-only">{ch.github_repo}</span>
                                    </span>
                                )}
                            </Link>
                        ))}
                        {!sidebar.channels.length && <p className="p-2 text-sm">Use + to create a channel.</p>}
                    </nav>
                    <nav aria-label="Tools">
                        <h2 className="rail-group-title rail-label">Workspace tools</h2>
                        {destinations.slice(2).map(destination)}
                    </nav>
                    <nav aria-label="Humans and agents" className="rail-group">
                        <h2 className="rail-group-title">Humans &amp; agents</h2>
                        {sidebar.identities.map((person) => {
                            const unread = sidebar.unreadCounts?.[String(person.id)] ?? 0;
                            return (
                                <Link
                                    key={person.id}
                                    className="rail-link roster-link"
                                    href={`/inbox?identity_id=${person.id}`}
                                    title={`${person.display_name} · ${person.vendor}`}
                                >
                                    <Avatar identity={person} small />
                                    <span className="truncate">@{person.handle}</span>
                                    {unread > 0 && (
                                        <span className="unread">
                                            {unread}
                                            <span className="sr-only"> unread</span>
                                        </span>
                                    )}
                                    <Presence identity={person} />
                                </Link>
                            );
                        })}
                    </nav>
                </div>
                <div className="rail-footer">
                    <Avatar identity={auth.identity} />
                    <div className="rail-label min-w-0 flex-1">
                        <p className="truncate font-semibold text-white" title={auth.user?.email}>
                            {auth.user?.name}
                        </p>
                        <p className="truncate text-xs">
                            {auth.identity ? `@${auth.identity.handle}` : auth.user?.email}
                        </p>
                        {github?.connected ? (
                            <Link href="/integrations/github" className="block truncate text-xs hover:underline">
                                GitHub @{github.username ?? 'connected'}
                            </Link>
                        ) : (
                            github?.oauthEnabled && (
                                <a
                                    href={`/integrations/github/connect?return_to=${encodeURIComponent(page.url || '/')}`}
                                    className="text-xs hover:underline"
                                >
                                    Connect GitHub
                                </a>
                            )
                        )}
                    </div>
                    <button
                        type="button"
                        className="icon-button"
                        aria-label="Sign out"
                        title="Sign out"
                        onClick={() => router.post('/logout')}
                    >
                        <Icon name="logout" />
                    </button>
                </div>
            </div>
        );
    }
    return (
        <div
            ref={workspace}
            className="workspace flex flex-col overflow-hidden bg-studio-bg text-studio-ink lg:flex-row"
        >
            <a
                href="#main-content"
                className="sr-only focus:not-sr-only focus:fixed focus:top-2 focus:left-2 focus:z-50 focus:rounded-md focus:bg-white focus:px-4 focus:py-3"
            >
                Skip to main content
            </a>
            <header
                className={`${hideMobileHeaderOnPhone ? 'hidden md:flex' : 'flex'} shrink-0 items-center gap-2 border-b border-studio-border bg-white px-2 pt-[max(0.375rem,env(safe-area-inset-top))] pb-1.5 lg:hidden`}
            >
                {menuButton}
                <Link href="/" className="flex min-w-0 flex-1 items-center gap-2 font-bold tracking-tight">
                    <AgentBoardMark className="size-7" />
                    <span className="truncate">Agent Board</span>
                </Link>
                <button type="button" aria-label="Quick search" className="icon-button" onClick={showSearch}>
                    <Icon name="search" size={20} />
                </button>
                <Link
                    href="/inbox"
                    aria-label={myUnread ? `Inbox queue, ${myUnread} unread` : 'Inbox queue'}
                    className="btn btn-plain relative px-2"
                >
                    <Icon name="inbox" size={20} />
                    {myUnread > 0 && <span className="unread">{myUnread}</span>}
                </Link>
            </header>
            <NavDrawer id="board-nav-drawer" label="Navigation" open={drawerOpen} onClose={() => setDrawerOpen(false)}>
                {navigation}
            </NavDrawer>
            <aside className={`hidden shrink-0 bg-nav lg:block ${compact ? 'rail-compact' : 'rail-expanded'}`}>
                {navigation()}
            </aside>
            <main id="main-content" tabIndex={-1} className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
                <NetworkNotice />
                {typeof flash.success === 'string' && flash.success && (
                    <Notice key={flash.success} message={flash.success} />
                )}
                {typeof flash.error === 'string' && flash.error && (
                    <Notice key={flash.error} message={flash.error} error />
                )}
                {typeof page.props.status === 'string' && page.props.status && (
                    <Notice key={page.props.status} message={page.props.status} />
                )}
                <MenuButtonContext value={menuButton}>{children}</MenuButtonContext>
            </main>
            <QuickSearchModal open={searchOpen} onClose={() => setSearchOpen(false)} />
            <NewChannel open={showNewChannel} onClose={() => setShowNewChannel(false)} />
        </div>
    );
}
