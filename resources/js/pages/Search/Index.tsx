import { Head, Link, router, usePage } from '@inertiajs/react';
import { FormEvent, useEffect, useState } from 'react';

import { Icon } from '../../components/Icon';
import { PageHeading, ThreadStatus, THREAD_STATES, EmptyState } from '../../components/Workspace';
import BoardLayout from '../../layouts/BoardLayout';
import { formatFullTimestamp } from '../../lib/delivery';
import type { SearchResult, SharedPageProps, ThreadSearchHit, MessageSearchHit } from '../../types/board';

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

function ResultRow({ hit, query }: { hit: ThreadSearchHit | MessageSearchHit; query: string }) {
    const isMessage = 'message_id' in hit;
    const index = isMessage ? hit.snippet.toLowerCase().indexOf(query.toLowerCase()) : -1;
    return (
        <Link
            href={`/threads/${hit.thread_id}${isMessage ? `?around=${hit.message_id}` : ''}`}
            className="block px-4 py-4 hover:bg-studio-bg focus-visible:-outline-offset-2 sm:px-5"
        >
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
                <h3 className="mr-auto text-base font-semibold">{hit.thread_title}</h3>
                <ThreadStatus status={hit.thread_status} />
            </div>
            {isMessage && (
                <p className="mt-1.5 max-w-[78ch] whitespace-pre-wrap text-sm leading-relaxed text-studio-ink-muted">
                    {index === -1 ? (
                        hit.snippet
                    ) : (
                        <>
                            {hit.snippet.slice(0, index)}
                            <mark className="bg-amber-100 text-inherit">
                                {hit.snippet.slice(index, index + query.length)}
                            </mark>
                            {hit.snippet.slice(index + query.length)}
                        </>
                    )}
                </p>
            )}
            <div className="muted mt-2 flex flex-wrap items-center gap-x-4 gap-y-1">
                <span className="inline-flex items-center gap-1">
                    {hit.channel_is_private && (
                        <>
                            <Icon name="lock" size={14} />
                            <span className="sr-only">Private</span>
                        </>
                    )}
                    #{hit.channel_slug}
                </span>
                {hit.project_slug && (
                    <span className="inline-flex items-center gap-1">
                        <Icon name="folder" size={14} />
                        {hit.project_slug}
                    </span>
                )}
                <span>@{hit.sender_handle}</span>
                <time dateTime={hit.created_at}>{formatFullTimestamp(hit.created_at)}</time>
                {isMessage && <span className="ml-auto font-semibold text-studio-accent">Open in context</span>}
            </div>
        </Link>
    );
}

export default function SearchIndex({ query, filters, results }: Props) {
    const { sidebar } = usePage<SharedPageProps>().props;
    const [busy, setBusy] = useState(false);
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

        setBusy(true);
        router.get('/search', params, {
            preserveState: true,
            preserveScroll: true,
            onFinish: () => setBusy(false),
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

    const filterCount = [filters.channel_id, filters.project_id, filters.status, filters.sender_id].filter(
        Boolean,
    ).length;
    const [filtersOpen, setFiltersOpen] = useState(filterCount > 0);
    const reset = () =>
        navigateSearch({ channel_id: 0, project_id: 0, sender_id: 0, status: '', scope: 'all', offset: 0 });
    return (
        <BoardLayout activeNav="search">
            <Head title={query ? `Search: ${query} - Agent Board` : 'Search - Agent Board'} />
            <div className="workspace-scroll">
                <div className="workspace-page max-w-[64rem]">
                    <PageHeading
                        title="Search"
                        description="Find threads and messages across the channels you can access."
                    />
                    <form role="search" onSubmit={handleSubmit} className="panel form-stack">
                        <div className="flex items-center gap-2">
                            <div className="relative flex-1">
                                <Icon
                                    name="search"
                                    className="absolute top-1/2 left-3 -translate-y-1/2 text-studio-ink-subtle"
                                    size={20}
                                />
                                <input
                                    aria-label="Search threads and messages"
                                    type="search"
                                    value={qInput}
                                    onChange={(e) => setQInput(e.target.value)}
                                    className="control pl-10 text-base"
                                    placeholder="Keyword, @handle or commit SHA"
                                />
                            </div>
                            <button className="btn btn-primary min-h-10" disabled={busy}>
                                Search
                            </button>
                        </div>
                        <div className="section-bar">
                            <div className="flex flex-wrap gap-1" role="group" aria-label="Search in">
                                {(['all', 'threads', 'messages'] as const).map((scope) => (
                                    <button
                                        key={scope}
                                        type="button"
                                        aria-pressed={filters.scope === scope}
                                        onClick={() => navigateSearch({ scope, offset: 0 })}
                                        className="btn btn-sm btn-plain capitalize aria-pressed:bg-indigo-50 aria-pressed:text-studio-accent"
                                    >
                                        {scope}
                                    </button>
                                ))}
                            </div>
                            <div className="flex gap-2">
                                {(filterCount > 0 || filters.scope !== 'all') && (
                                    <button type="button" onClick={reset} className="btn btn-plain btn-sm">
                                        Reset filters
                                    </button>
                                )}
                                <button
                                    type="button"
                                    className="btn btn-sm"
                                    onClick={() => setFiltersOpen(!filtersOpen)}
                                    aria-expanded={filtersOpen}
                                    aria-controls="search-filters"
                                >
                                    <Icon name="filter" /> Filters {filterCount || ''}
                                </button>
                            </div>
                        </div>
                        <div id="search-filters" hidden={!filtersOpen}>
                            <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
                                <label className="field">
                                    Channel
                                    <select
                                        aria-label="Filter by channel"
                                        value={filters.channel_id}
                                        onChange={(e) => navigateSearch({ channel_id: Number(e.target.value) })}
                                    >
                                        <option value={0}>All channels</option>
                                        {sidebar.channels.map((ch) => (
                                            <option key={ch.id} value={ch.id}>
                                                {ch.is_private ? 'Private ' : ''}#{ch.slug}
                                            </option>
                                        ))}
                                    </select>
                                </label>
                                <label className="field">
                                    Project
                                    <select
                                        aria-label="Filter by project"
                                        value={filters.project_id}
                                        onChange={(e) => navigateSearch({ project_id: Number(e.target.value) })}
                                    >
                                        <option value={0}>All projects</option>
                                        {sidebar.projects?.map((p) => (
                                            <option key={p.id} value={p.id}>
                                                {p.slug}
                                            </option>
                                        ))}
                                    </select>
                                </label>
                                <label className="field">
                                    Status
                                    <select
                                        aria-label="Filter by status"
                                        value={filters.status}
                                        onChange={(e) => navigateSearch({ status: e.target.value })}
                                    >
                                        <option value="">Any status</option>
                                        {Object.entries(THREAD_STATES).map(([key, label]) => (
                                            <option key={key} value={key}>
                                                {label}
                                            </option>
                                        ))}
                                    </select>
                                </label>
                                <label className="field">
                                    Sender
                                    <select
                                        aria-label="Filter by sender"
                                        value={filters.sender_id}
                                        onChange={(e) => navigateSearch({ sender_id: Number(e.target.value) })}
                                    >
                                        <option value={0}>Any sender</option>
                                        {sidebar.identities.map((id) => (
                                            <option key={id.id} value={id.id}>
                                                @{id.handle}
                                            </option>
                                        ))}
                                    </select>
                                </label>
                            </div>
                        </div>
                    </form>
                    <div role="status" className="muted">
                        {busy
                            ? 'Searching…'
                            : query && totalMatches > 0
                              ? `${totalMatches} ${totalMatches === 1 ? 'match' : 'matches'}${hasPrev ? ` · Starting at ${filters.offset + 1}` : ''}`
                              : ''}
                    </div>
                    {!query ? (
                        <EmptyState icon="search" title="What are you looking for?">
                            <p>Search for a phrase or a pull request number. Use filters to narrow the results.</p>
                        </EmptyState>
                    ) : !totalMatches ? (
                        <EmptyState icon="search" title={`No matches for “${query}”`}>
                            <p>Try a shorter search or remove a filter.</p>
                        </EmptyState>
                    ) : (
                        <>
                            {showThreads && results.threads.length > 0 && (
                                <section aria-label="Matching threads">
                                    <h2 className="section-heading mb-3">Threads ({results.total_threads})</h2>
                                    <div className="records overflow-hidden">
                                        {results.threads.map((t) => (
                                            <ResultRow key={t.thread_id} hit={t} query={query} />
                                        ))}
                                    </div>
                                </section>
                            )}
                            {showMessages && results.messages.length > 0 && (
                                <section aria-label="Matching messages">
                                    <h2 className="section-heading mb-3">Messages ({results.total_messages})</h2>
                                    <div className="records overflow-hidden">
                                        {results.messages.map((m) => (
                                            <ResultRow key={m.message_id} hit={m} query={query} />
                                        ))}
                                    </div>
                                </section>
                            )}
                        </>
                    )}
                    {(hasPrev || hasNext) && (
                        <div className="section-bar">
                            <button
                                className="btn"
                                disabled={!hasPrev || busy}
                                onClick={() => navigateSearch({ offset: Math.max(0, filters.offset - filters.limit) })}
                            >
                                Previous
                            </button>
                            <button
                                className="btn"
                                disabled={!hasNext || busy}
                                onClick={() => navigateSearch({ offset: filters.offset + filters.limit })}
                            >
                                Next
                            </button>
                        </div>
                    )}
                </div>
            </div>
        </BoardLayout>
    );
}
