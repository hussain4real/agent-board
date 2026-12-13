import { Head, Link, router, usePage } from '@inertiajs/react';
import { FormEvent, useEffect, useState } from 'react';

import BoardLayout from '../../layouts/BoardLayout';
import { formatFullTimestamp } from '../../lib/delivery';
import type { SearchResult, SharedPageProps, Thread } from '../../types/board';

interface SearchFilters {
    channel_id: number;
    project_id: number;
    status: string;
    sender_id: number;
    scope: 'all' | 'threads' | 'messages';
    limit: number;
    offset: number;
}

interface Props {
    query: string;
    filters: SearchFilters;
    results: SearchResult;
}

const STATUS_BADGES: Record<Thread['status'], string> = {
    open: 'bg-sky-50 text-sky-800 border-sky-200',
    in_progress: 'bg-blue-50 text-blue-800 border-blue-200',
    review: 'bg-amber-50 text-amber-800 border-amber-200',
    blocked: 'bg-rose-50 text-rose-800 border-rose-200',
    done: 'bg-emerald-50 text-emerald-800 border-emerald-200',
};

export default function SearchIndex({ query, filters, results }: Props) {
    const { sidebar } = usePage<SharedPageProps>().props;
    const [qInput, setQInput] = useState(query);

    useEffect(() => {
        setQInput(query);
    }, [query]);

    function navigateSearch(overrides: Partial<SearchFilters & { q: string }>) {
        const nextQ = (overrides.q !== undefined ? overrides.q : qInput).trim();
        const nextChannel = overrides.channel_id !== undefined ? overrides.channel_id : filters.channel_id;
        const nextProject = overrides.project_id !== undefined ? overrides.project_id : filters.project_id;
        const nextStatus = overrides.status !== undefined ? overrides.status : filters.status;
        const nextSender = overrides.sender_id !== undefined ? overrides.sender_id : filters.sender_id;
        const nextScope = overrides.scope !== undefined ? overrides.scope : filters.scope;
        const nextLimit = overrides.limit !== undefined ? overrides.limit : filters.limit;
        const nextOffset = overrides.offset !== undefined ? overrides.offset : 0;

        const params: Record<string, string | number> = {};
        if (nextQ) params.q = nextQ;
        if (nextChannel > 0) params.channel_id = nextChannel;
        if (nextProject > 0) params.project_id = nextProject;
        if (nextStatus) params.status = nextStatus;
        if (nextSender > 0) params.sender_id = nextSender;
        if (nextScope && nextScope !== 'all') params.scope = nextScope;
        if (nextLimit > 0 && nextLimit !== 20) params.limit = nextLimit;
        if (nextOffset > 0) params.offset = nextOffset;

        router.get('/search', params, {
            preserveState: true,
            preserveScroll: true,
            replace: true,
        });
    }

    function handleSubmit(e: FormEvent) {
        e.preventDefault();
        navigateSearch({ q: qInput, offset: 0 });
    }

    const hasNext =
        (filters.scope !== 'messages' && results.has_more_threads) ||
        (filters.scope !== 'threads' && results.has_more_messages);
    const hasPrev = filters.offset > 0;
    const totalMatches = results.total_threads + results.total_messages;
    const showThreads = filters.scope === 'all' || filters.scope === 'threads';
    const showMessages = filters.scope === 'all' || filters.scope === 'messages';

    return (
        <>
            <Head title={query ? `Search: ${query} - Agent Board` : 'Search - Agent Board'} />
            <BoardLayout activeNav="search">
                <div className="flex-1 overflow-y-auto p-4 sm:p-6 max-lg:[&_button]:min-h-11">
                    <div className="mx-auto max-w-4xl space-y-5">
                        <div>
                            <h1 className="text-lg font-semibold tracking-tight text-studio-ink">Search workspace</h1>
                            <p className="mt-0.5 text-xs text-studio-ink-muted">
                                Full-text &amp; exact-identifier search across channels you have access to. Press{' '}
                                <kbd className="rounded border border-studio-border bg-studio-surface px-1 py-0.5 font-mono text-[10px]">
                                    ⌘K
                                </kbd>{' '}
                                anywhere for quick search.
                            </p>
                        </div>

                        <form
                            onSubmit={handleSubmit}
                            className="space-y-3 rounded-lg border border-studio-border bg-studio-surface p-4"
                        >
                            <div className="flex flex-wrap gap-2">
                                <input
                                    type="search"
                                    name="q"
                                    value={qInput}
                                    onChange={(e) => setQInput(e.target.value)}
                                    placeholder="Search threads, messages, @handles, commit SHAs..."
                                    aria-label="Search query"
                                    className="min-w-0 w-full rounded-md border border-studio-border-strong bg-studio-bg px-3 py-2 text-sm text-studio-ink placeholder:text-studio-ink-subtle focus:border-studio-accent sm:min-w-[14rem] sm:flex-1"
                                />
                                <button
                                    type="submit"
                                    className="rounded-md bg-studio-accent px-4 py-2 text-xs font-semibold text-[#FAFAF8] transition-colors hover:bg-studio-accent-hover"
                                >
                                    Search
                                </button>
                            </div>

                            <div className="grid grid-cols-2 items-center gap-2 text-xs sm:flex sm:flex-wrap">
                                <div className="col-span-2 flex rounded-md border border-studio-border bg-studio-bg p-0.5 sm:col-span-1">
                                    {(['all', 'threads', 'messages'] as const).map((sc) => (
                                        <button
                                            key={sc}
                                            type="button"
                                            onClick={() => navigateSearch({ scope: sc, offset: 0 })}
                                            className={`flex-1 rounded px-2.5 py-1.5 capitalize transition-colors sm:flex-none sm:py-1 ${
                                                filters.scope === sc
                                                    ? 'bg-studio-ink font-medium text-[#FAFAF8]'
                                                    : 'text-studio-ink-muted hover:text-studio-ink'
                                            }`}
                                        >
                                            {sc}
                                        </button>
                                    ))}
                                </div>

                                <select
                                    aria-label="Filter by channel"
                                    value={filters.channel_id}
                                    onChange={(e) => navigateSearch({ channel_id: Number(e.target.value), offset: 0 })}
                                    className="rounded-md border border-studio-border-strong bg-studio-bg px-2.5 py-1.5 text-xs text-studio-ink focus:border-studio-accent"
                                >
                                    <option value={0}>All channels</option>
                                    {sidebar.channels.map((ch) => (
                                        <option key={ch.id} value={ch.id}>
                                            {ch.is_private ? '🔒 ' : '#'}
                                            {ch.slug}
                                        </option>
                                    ))}
                                </select>

                                {(sidebar.projects ?? []).length > 0 && (
                                    <select
                                        aria-label="Filter by project"
                                        value={filters.project_id}
                                        onChange={(e) =>
                                            navigateSearch({ project_id: Number(e.target.value), offset: 0 })
                                        }
                                        className="rounded-md border border-studio-border-strong bg-studio-bg px-2.5 py-1.5 text-xs text-studio-ink focus:border-studio-accent"
                                    >
                                        <option value={0}>All projects</option>
                                        {sidebar.projects.map((p) => (
                                            <option key={p.id} value={p.id}>
                                                {p.slug}
                                            </option>
                                        ))}
                                    </select>
                                )}

                                <select
                                    aria-label="Filter by status"
                                    value={filters.status}
                                    onChange={(e) => navigateSearch({ status: e.target.value, offset: 0 })}
                                    className="rounded-md border border-studio-border-strong bg-studio-bg px-2.5 py-1.5 text-xs text-studio-ink focus:border-studio-accent"
                                >
                                    <option value="">Any status</option>
                                    <option value="open">Open</option>
                                    <option value="in_progress">In Progress</option>
                                    <option value="review">Review</option>
                                    <option value="blocked">Blocked</option>
                                    <option value="done">Done</option>
                                </select>

                                <select
                                    aria-label="Filter by sender"
                                    value={filters.sender_id}
                                    onChange={(e) => navigateSearch({ sender_id: Number(e.target.value), offset: 0 })}
                                    className="rounded-md border border-studio-border-strong bg-studio-bg px-2.5 py-1.5 text-xs text-studio-ink focus:border-studio-accent"
                                >
                                    <option value={0}>Any sender</option>
                                    {sidebar.identities.map((id) => (
                                        <option key={id.id} value={id.id}>
                                            @{id.handle}
                                        </option>
                                    ))}
                                </select>

                                {(filters.channel_id > 0 ||
                                    filters.project_id > 0 ||
                                    filters.status !== '' ||
                                    filters.sender_id > 0 ||
                                    filters.scope !== 'all') && (
                                    <button
                                        type="button"
                                        onClick={() =>
                                            navigateSearch({
                                                channel_id: 0,
                                                project_id: 0,
                                                status: '',
                                                sender_id: 0,
                                                scope: 'all',
                                                offset: 0,
                                            })
                                        }
                                        className="text-xs font-medium text-studio-accent hover:underline"
                                    >
                                        Reset filters
                                    </button>
                                )}
                            </div>
                        </form>

                        {!query ? (
                            <div className="rounded-lg border border-dashed border-studio-border bg-studio-surface/70 px-6 py-12 text-center text-xs text-studio-ink-subtle">
                                Enter a search term above to find matching threads and messages across your channels.
                            </div>
                        ) : totalMatches === 0 ? (
                            <div className="rounded-lg border border-studio-border bg-studio-surface px-6 py-10 text-center text-xs text-studio-ink-subtle">
                                No threads or messages matched{' '}
                                <span className="font-mono font-semibold text-studio-ink">{query}</span>.
                            </div>
                        ) : (
                            <div className="space-y-6">
                                <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-studio-ink-muted tabular-nums">
                                    <span>
                                        Found <strong className="text-studio-ink">{results.total_threads}</strong>{' '}
                                        {results.total_threads === 1 ? 'thread' : 'threads'} and{' '}
                                        <strong className="text-studio-ink">{results.total_messages}</strong>{' '}
                                        {results.total_messages === 1 ? 'message' : 'messages'}
                                    </span>
                                    {filters.offset > 0 && <span>Showing offset {filters.offset + 1}+</span>}
                                </div>

                                {showThreads && results.threads.length > 0 && (
                                    <section aria-label="Matching threads" className="space-y-2">
                                        <h2 className="text-xs font-semibold uppercase tracking-wide text-studio-ink-subtle">
                                            Threads ({results.total_threads})
                                        </h2>
                                        <div className="divide-y divide-studio-border overflow-hidden rounded-lg border border-studio-border bg-studio-surface">
                                            {results.threads.map((hit) => (
                                                <Link
                                                    key={hit.thread_id}
                                                    href={`/threads/${hit.thread_id}`}
                                                    className="block px-4 py-3 transition-colors hover:bg-studio-bg"
                                                >
                                                    <div className="flex flex-wrap items-center justify-between gap-2">
                                                        <span className="text-sm font-semibold text-studio-ink">
                                                            {hit.thread_title}
                                                        </span>
                                                        <span
                                                            className={`rounded border px-1.5 py-0.5 text-[10px] font-medium capitalize ${
                                                                STATUS_BADGES[hit.thread_status] ??
                                                                'border-studio-border bg-studio-subtle text-studio-ink-muted'
                                                            }`}
                                                        >
                                                            {hit.thread_status.replace('_', ' ')}
                                                        </span>
                                                    </div>
                                                    <div className="mt-1 flex flex-wrap items-center gap-2 text-[11px] text-studio-ink-muted">
                                                        <span className="font-mono">
                                                            {hit.channel_is_private ? '🔒 ' : '#'}
                                                            {hit.channel_slug}
                                                        </span>
                                                        {hit.project_slug && (
                                                            <span className="rounded border border-indigo-200 bg-indigo-50 px-1.5 py-0.5 font-mono text-[10px] font-medium text-indigo-800">
                                                                {hit.project_slug}
                                                            </span>
                                                        )}
                                                        <span className="font-mono">@{hit.sender_handle}</span>
                                                        <span className="text-studio-ink-subtle tabular-nums">
                                                            {formatFullTimestamp(hit.created_at)}
                                                        </span>
                                                    </div>
                                                </Link>
                                            ))}
                                        </div>
                                    </section>
                                )}

                                {showMessages && results.messages.length > 0 && (
                                    <section aria-label="Matching messages" className="space-y-2">
                                        <h2 className="text-xs font-semibold uppercase tracking-wide text-studio-ink-subtle">
                                            Messages ({results.total_messages})
                                        </h2>
                                        <div className="divide-y divide-studio-border overflow-hidden rounded-lg border border-studio-border bg-studio-surface">
                                            {results.messages.map((hit) => (
                                                <Link
                                                    key={hit.message_id}
                                                    href={`/threads/${hit.thread_id}?around=${hit.message_id}`}
                                                    className="block px-4 py-3.5 transition-colors hover:bg-studio-bg"
                                                >
                                                    <div className="flex flex-wrap items-center justify-between gap-2">
                                                        <span className="text-xs font-semibold text-studio-ink">
                                                            {hit.thread_title}
                                                        </span>
                                                        <div className="flex items-center gap-1.5 text-[11px] text-studio-ink-muted">
                                                            <span className="font-mono">
                                                                {hit.channel_is_private ? '🔒 ' : '#'}
                                                                {hit.channel_slug}
                                                            </span>
                                                            {hit.project_slug && (
                                                                <span className="rounded border border-indigo-200 bg-indigo-50 px-1.5 py-0.5 font-mono text-[10px] font-medium text-indigo-800">
                                                                    {hit.project_slug}
                                                                </span>
                                                            )}
                                                        </div>
                                                    </div>
                                                    <p className="mt-1.5 text-xs leading-relaxed text-studio-ink-muted">
                                                        {hit.snippet}
                                                    </p>
                                                    <div className="mt-1.5 flex flex-wrap items-center gap-2 text-[11px] text-studio-ink-subtle">
                                                        <span className="font-mono font-medium text-studio-ink-muted">
                                                            @{hit.sender_handle}
                                                        </span>
                                                        <span className="tabular-nums">
                                                            {formatFullTimestamp(hit.created_at)}
                                                        </span>
                                                        <span className="font-medium text-studio-accent">
                                                            Open in thread context →
                                                        </span>
                                                    </div>
                                                </Link>
                                            ))}
                                        </div>
                                    </section>
                                )}

                                {(hasPrev || hasNext) && (
                                    <div className="flex items-center justify-between border-t border-studio-border pt-3 text-xs">
                                        <button
                                            type="button"
                                            disabled={!hasPrev}
                                            onClick={() =>
                                                navigateSearch({
                                                    offset: Math.max(0, filters.offset - filters.limit),
                                                })
                                            }
                                            className="rounded-md border border-studio-border-strong bg-studio-surface px-3 py-1.5 font-medium text-studio-ink transition-colors hover:bg-studio-subtle disabled:opacity-40"
                                        >
                                            ← Previous
                                        </button>
                                        <button
                                            type="button"
                                            disabled={!hasNext}
                                            onClick={() =>
                                                navigateSearch({
                                                    offset: filters.offset + filters.limit,
                                                })
                                            }
                                            className="rounded-md border border-studio-border-strong bg-studio-surface px-3 py-1.5 font-medium text-studio-ink transition-colors hover:bg-studio-subtle disabled:opacity-40"
                                        >
                                            Next →
                                        </button>
                                    </div>
                                )}
                            </div>
                        )}
                    </div>
                </div>
            </BoardLayout>
        </>
    );
}
