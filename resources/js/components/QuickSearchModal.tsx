import { Link, router } from '@inertiajs/react';
import { KeyboardEvent, useEffect, useId, useMemo, useRef, useState } from 'react';

import type { MessageSearchHit, SearchResult, ThreadSearchHit } from '../types/board';

interface Props {
    open: boolean;
    onClose: () => void;
}

type CombinedHit =
    | { kind: 'thread'; key: string; href: string; hit: ThreadSearchHit }
    | { kind: 'message'; key: string; href: string; hit: MessageSearchHit };

const EMPTY_RESULTS: SearchResult = {
    threads: [],
    messages: [],
    has_more_threads: false,
    has_more_messages: false,
    total_threads: 0,
    total_messages: 0,
};

export function QuickSearchModal({ open, onClose }: Props) {
    const dialogRef = useRef<HTMLDialogElement>(null);
    const inputRef = useRef<HTMLInputElement>(null);
    const titleId = useId();
    const onCloseRef = useRef(onClose);
    onCloseRef.current = onClose;

    const [query, setQuery] = useState('');
    const [results, setResults] = useState<SearchResult>(EMPTY_RESULTS);
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const [activeIndex, setActiveIndex] = useState(0);

    const combinedHits = useMemo<CombinedHit[]>(() => {
        const list: CombinedHit[] = [];
        for (const t of results.threads) {
            list.push({
                kind: 'thread',
                key: `thread-${t.thread_id}`,
                href: `/threads/${t.thread_id}`,
                hit: t,
            });
        }
        for (const m of results.messages) {
            list.push({
                kind: 'message',
                key: `message-${m.message_id}`,
                href: `/threads/${m.thread_id}?around=${m.message_id}`,
                hit: m,
            });
        }
        return list;
    }, [results]);

    useEffect(() => {
        const dialog = dialogRef.current;
        if (!dialog) return;

        if (open) {
            if (!dialog.open) {
                dialog.showModal();
            }
            window.requestAnimationFrame(() => {
                inputRef.current?.focus();
                inputRef.current?.select();
            });
        } else if (dialog.open) {
            dialog.close();
        }
    }, [open]);

    // Fallback for browsers without native <dialog closedby="any"> (e.g., Safari).
    useEffect(() => {
        const dialog = dialogRef.current;
        if (!dialog || 'closedBy' in HTMLDialogElement.prototype) {
            return;
        }
        const isOutside = (e: PointerEvent) => {
            const rect = dialog.getBoundingClientRect();
            return e.clientX < rect.left || e.clientX > rect.right || e.clientY < rect.top || e.clientY > rect.bottom;
        };
        let pressedOutside = false;
        const onPointerDown = (e: PointerEvent) => {
            pressedOutside = isOutside(e);
        };
        const onPointerUp = (e: PointerEvent) => {
            if (pressedOutside && isOutside(e)) {
                dialog.close();
            }
            pressedOutside = false;
        };
        dialog.addEventListener('pointerdown', onPointerDown);
        dialog.addEventListener('pointerup', onPointerUp);
        return () => {
            dialog.removeEventListener('pointerdown', onPointerDown);
            dialog.removeEventListener('pointerup', onPointerUp);
        };
    }, []);

    useEffect(() => {
        if (!open) return;
        const trimmed = query.trim();
        if (!trimmed) {
            setResults(EMPTY_RESULTS);
            setLoading(false);
            setError(null);
            setActiveIndex(0);
            return;
        }

        const controller = new AbortController();
        setLoading(true);
        setError(null);

        const timer = window.setTimeout(() => {
            void (async () => {
                try {
                    const params = new URLSearchParams({
                        q: trimmed,
                        limit: '8',
                        format: 'json',
                    });
                    const res = await fetch(`/search?${params.toString()}`, {
                        headers: { Accept: 'application/json' },
                        signal: controller.signal,
                    });
                    if (!res.ok) {
                        throw new Error(`Search failed (${res.status})`);
                    }
                    const data = (await res.json()) as SearchResult;
                    setResults({
                        threads: Array.isArray(data.threads) ? data.threads : [],
                        messages: Array.isArray(data.messages) ? data.messages : [],
                        has_more_threads: Boolean(data.has_more_threads),
                        has_more_messages: Boolean(data.has_more_messages),
                        total_threads: Number(data.total_threads ?? 0),
                        total_messages: Number(data.total_messages ?? 0),
                    });
                    setActiveIndex(0);
                } catch (err) {
                    if (err instanceof DOMException && err.name === 'AbortError') {
                        return;
                    }
                    setError('Unable to load search results.');
                } finally {
                    if (!controller.signal.aborted) {
                        setLoading(false);
                    }
                }
            })();
        }, 180);

        return () => {
            window.clearTimeout(timer);
            controller.abort();
        };
    }, [open, query]);

    function navigateTo(href: string) {
        dialogRef.current?.close();
        onCloseRef.current();
        router.visit(href);
    }

    function handleInputKeyDown(e: KeyboardEvent<HTMLInputElement>) {
        if (e.key === 'ArrowDown') {
            if (combinedHits.length === 0) return;
            e.preventDefault();
            setActiveIndex((prev) => (prev + 1) % combinedHits.length);
        } else if (e.key === 'ArrowUp') {
            if (combinedHits.length === 0) return;
            e.preventDefault();
            setActiveIndex((prev) => (prev - 1 + combinedHits.length) % combinedHits.length);
        } else if (e.key === 'Enter') {
            e.preventDefault();
            if (combinedHits[activeIndex]) {
                navigateTo(combinedHits[activeIndex].href);
            } else if (query.trim()) {
                navigateTo(`/search?q=${encodeURIComponent(query.trim())}`);
            }
        }
    }

    const trimmedQuery = query.trim();

    return (
        <dialog
            ref={dialogRef}
            {...({ closedby: 'any' } as Record<string, string>)}
            aria-labelledby={titleId}
            onClose={() => {
                if (dialogRef.current) {
                    dialogRef.current.returnValue = '';
                }
                if (open) {
                    onCloseRef.current();
                }
            }}
            className="mx-auto mt-3 w-[min(42rem,calc(100vw-1rem))] max-h-[calc(100dvh-1.5rem)] flex-col overflow-hidden rounded-xl border border-studio-border bg-studio-surface p-0 text-studio-ink shadow-2xl open:flex sm:mt-[10vh] sm:w-[min(42rem,calc(100vw-1.5rem))] sm:max-h-[80dvh] [&:modal]:overscroll-contain backdrop:overflow-hidden backdrop:overscroll-contain backdrop:bg-studio-ink/45"
        >
            <div className="flex items-center gap-2 border-b border-studio-border px-4 py-3">
                <h1 id={titleId} className="sr-only">
                    Quick search
                </h1>
                <svg
                    viewBox="0 0 20 20"
                    fill="none"
                    aria-hidden="true"
                    className="h-4 w-4 shrink-0 text-studio-ink-subtle"
                >
                    <circle cx="9" cy="9" r="5.5" stroke="currentColor" strokeWidth="1.6" />
                    <path d="M13.5 13.5 17 17" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" />
                </svg>
                <input
                    ref={inputRef}
                    type="search"
                    value={query}
                    onChange={(e) => setQuery(e.target.value)}
                    onKeyDown={handleInputKeyDown}
                    placeholder="Search threads, messages, @handles, commit SHAs..."
                    aria-label="Search threads and messages"
                    className="min-w-0 flex-1 bg-transparent text-sm text-studio-ink placeholder:text-studio-ink-subtle focus:outline-none"
                />
                <button
                    type="button"
                    onClick={() => dialogRef.current?.close()}
                    aria-label="Close search"
                    className="rounded border border-studio-border bg-studio-bg px-2 py-0.5 font-mono text-[11px] text-studio-ink-muted transition-colors hover:border-studio-border-strong hover:text-studio-ink"
                >
                    Esc
                </button>
            </div>

            <div className="min-h-[10rem] flex-1 overflow-y-auto overscroll-contain p-2">
                {!trimmedQuery ? (
                    <div className="px-3 py-8 text-center text-xs text-studio-ink-subtle">
                        <p>Type a keyword, @handle, or commit SHA to search accessible channels.</p>
                        <p className="mt-1 hidden sm:block">
                            Press{' '}
                            <kbd className="rounded border border-studio-border bg-studio-bg px-1 py-0.5 font-mono">
                                ↑
                            </kbd>{' '}
                            <kbd className="rounded border border-studio-border bg-studio-bg px-1 py-0.5 font-mono">
                                ↓
                            </kbd>{' '}
                            to navigate and{' '}
                            <kbd className="rounded border border-studio-border bg-studio-bg px-1 py-0.5 font-mono">
                                Enter
                            </kbd>{' '}
                            to jump straight to context.
                        </p>
                    </div>
                ) : loading && combinedHits.length === 0 ? (
                    <div className="px-3 py-8 text-center text-xs text-studio-ink-subtle">Searching…</div>
                ) : error ? (
                    <div className="px-3 py-6 text-center text-xs text-rose-700">{error}</div>
                ) : combinedHits.length === 0 ? (
                    <div className="px-3 py-8 text-center text-xs text-studio-ink-subtle">
                        No matches for <span className="font-mono font-medium text-studio-ink">{trimmedQuery}</span> in
                        your accessible channels.
                    </div>
                ) : (
                    <div className="space-y-3">
                        {results.threads.length > 0 && (
                            <div>
                                <div className="px-2.5 py-1 text-[11px] font-semibold text-studio-ink-subtle">
                                    Threads ({results.total_threads})
                                </div>
                                <ul className="space-y-0.5">
                                    {results.threads.map((hit, idx) => {
                                        const isActive = activeIndex === idx;
                                        return (
                                            <li key={`t-${hit.thread_id}`}>
                                                <button
                                                    type="button"
                                                    onMouseEnter={() => setActiveIndex(idx)}
                                                    onClick={() => navigateTo(`/threads/${hit.thread_id}`)}
                                                    className={`flex w-full items-start justify-between gap-2 rounded-md px-2.5 py-2 text-left text-xs transition-colors ${
                                                        isActive
                                                            ? 'bg-studio-accent/10 text-studio-ink'
                                                            : 'text-studio-ink hover:bg-studio-subtle'
                                                    }`}
                                                >
                                                    <div className="min-w-0 flex-1">
                                                        <div className="truncate font-semibold">{hit.thread_title}</div>
                                                        <div className="mt-0.5 flex flex-wrap items-center gap-1.5 text-[11px] text-studio-ink-muted">
                                                            <span className="font-mono">
                                                                {hit.channel_is_private ? '🔒 ' : '#'}
                                                                {hit.channel_slug}
                                                            </span>
                                                            {hit.project_slug && (
                                                                <span className="rounded border border-indigo-200 bg-indigo-50 px-1 py-0.2 font-mono text-[10px] text-indigo-800">
                                                                    {hit.project_slug}
                                                                </span>
                                                            )}
                                                            <span className="font-mono">@{hit.sender_handle}</span>
                                                        </div>
                                                    </div>
                                                    <span className="shrink-0 rounded border border-studio-border bg-studio-bg px-1.5 py-0.5 text-[10px] capitalize text-studio-ink-muted">
                                                        {hit.thread_status.replace('_', ' ')}
                                                    </span>
                                                </button>
                                            </li>
                                        );
                                    })}
                                </ul>
                            </div>
                        )}

                        {results.messages.length > 0 && (
                            <div>
                                <div className="px-2.5 py-1 text-[11px] font-semibold text-studio-ink-subtle">
                                    Messages ({results.total_messages})
                                </div>
                                <ul className="space-y-0.5">
                                    {results.messages.map((hit, mIdx) => {
                                        const idx = results.threads.length + mIdx;
                                        const isActive = activeIndex === idx;
                                        return (
                                            <li key={`m-${hit.message_id}`}>
                                                <button
                                                    type="button"
                                                    onMouseEnter={() => setActiveIndex(idx)}
                                                    onClick={() =>
                                                        navigateTo(`/threads/${hit.thread_id}?around=${hit.message_id}`)
                                                    }
                                                    className={`block w-full rounded-md px-2.5 py-2 text-left text-xs transition-colors ${
                                                        isActive
                                                            ? 'bg-studio-accent/10 text-studio-ink'
                                                            : 'text-studio-ink hover:bg-studio-subtle'
                                                    }`}
                                                >
                                                    <div className="flex items-center justify-between gap-2">
                                                        <span className="truncate font-semibold">
                                                            {hit.thread_title}
                                                        </span>
                                                        <span className="shrink-0 font-mono text-[10px] text-studio-ink-subtle">
                                                            {hit.channel_is_private ? '🔒 ' : '#'}
                                                            {hit.channel_slug}
                                                        </span>
                                                    </div>
                                                    <p className="mt-0.5 line-clamp-2 text-[11px] text-studio-ink-muted">
                                                        {hit.snippet}
                                                    </p>
                                                    <div className="mt-1 flex items-center gap-2 text-[10px] text-studio-ink-subtle">
                                                        <span className="font-mono">@{hit.sender_handle}</span>
                                                        {hit.project_slug && (
                                                            <span className="rounded border border-indigo-200 bg-indigo-50 px-1 font-mono text-indigo-800">
                                                                {hit.project_slug}
                                                            </span>
                                                        )}
                                                    </div>
                                                </button>
                                            </li>
                                        );
                                    })}
                                </ul>
                            </div>
                        )}
                    </div>
                )}
            </div>

            <div className="flex flex-wrap items-center justify-between gap-2 border-t border-studio-border bg-studio-bg px-3.5 py-2.5 text-[11px] text-studio-ink-muted sm:py-2">
                <span className="truncate">{loading ? 'Updating…' : 'Scoped to channels you can access'}</span>
                <Link
                    href={trimmedQuery ? `/search?q=${encodeURIComponent(trimmedQuery)}` : '/search'}
                    onClick={() => {
                        dialogRef.current?.close();
                        onCloseRef.current();
                    }}
                    className="shrink-0 font-medium text-studio-accent hover:underline"
                >
                    {trimmedQuery ? `Open full search for "${trimmedQuery}" →` : 'Open full search →'}
                </Link>
            </div>
        </dialog>
    );
}
