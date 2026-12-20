import { Link, router, usePage } from '@inertiajs/react';
import { KeyboardEvent, useEffect, useId, useRef, useState } from 'react';

import { destinations } from '../lib/navigation';
import type { SearchResult, SharedPageProps } from '../types/board';
import { Icon, IconName } from './Icon';
import { Dialog } from './Workspace';

interface Match {
    href: string;
    title: string;
    icon: IconName;
    detail?: string;
    snippet?: string;
}

export function QuickSearchModal({ open, onClose }: { open: boolean; onClose: () => void }) {
    const { sidebar } = usePage<SharedPageProps>().props;
    const [input, setInput] = useState('');
    const [response, setResponse] = useState<{ query: string; results?: SearchResult }>();
    const [active, setActive] = useState(0);
    const listId = useId();
    const list = useRef<HTMLUListElement>(null);
    const query = input.trim();
    const loading = Boolean(query && query !== response?.query);
    const results = query && !loading ? response?.results : undefined;
    const fullUrl = query ? `/search?q=${encodeURIComponent(query)}` : '/search';

    useEffect(() => {
        if (!open) {
            setInput('');
            setResponse(undefined);
            setActive(0);
            return;
        }
        if (!query) return;
        const controller = new AbortController();
        const timer = window.setTimeout(async () => {
            try {
                const params = new URLSearchParams({ q: query, limit: '8', format: 'json' });
                const res = await fetch(`/search?${params}`, {
                    headers: { Accept: 'application/json' },
                    signal: controller.signal,
                });
                if (!res.ok) throw new Error('Search failed');
                const data = (await res.json()) as SearchResult;
                if (!controller.signal.aborted) setResponse({ query, results: data });
            } catch {
                if (!controller.signal.aborted) setResponse({ query });
            }
        }, 180);
        return () => {
            window.clearTimeout(timer);
            controller.abort();
        };
    }, [open, query]);

    const matches: Match[] = [];
    for (const t of results?.threads ?? [])
        matches.push({
            href: `/threads/${t.thread_id}`,
            title: t.thread_title,
            icon: 'thread',
            detail: `${t.channel_is_private ? 'Private ' : ''}#${t.channel_slug} · @${t.sender_handle} ${t.project_slug}`,
        });
    for (const m of results?.messages ?? [])
        matches.push({
            href: `/threads/${m.thread_id}?around=${m.message_id}`,
            title: m.thread_title,
            icon: 'reply',
            snippet: m.snippet,
            detail: `${m.channel_is_private ? 'Private ' : ''}#${m.channel_slug} · @${m.sender_handle} ${m.project_slug}`,
        });
    const term = query.toLowerCase();
    const jumps: Match[] = [];
    for (const ch of sidebar.channels) {
        if ((!term && jumps.length >= 4) || !`#${ch.slug}`.includes(term)) continue;
        jumps.push({
            href: `/channels/${ch.slug}`,
            title: `#${ch.slug}`,
            icon: ch.is_private ? 'lock' : 'hash',
            detail: ch.is_private ? 'Private channel' : 'Channel',
        });
    }
    for (const item of destinations) {
        if (item.label.toLowerCase().includes(term))
            jumps.push({ href: item.href, title: item.label, icon: item.icon });
    }
    for (const jump of jumps) {
        const name = jump.title.toLowerCase();
        if (name === term || name === '#' + term) matches.unshift(jump);
        else if (!loading) matches.push(jump);
    }

    function navigate(href: string) {
        onClose();
        router.visit(href);
    }
    function handleKeys(e: KeyboardEvent<HTMLInputElement>) {
        if (e.nativeEvent.isComposing) return;
        if (e.key === 'Enter') {
            e.preventDefault();
            navigate(matches[active]?.href ?? fullUrl);
        } else if (matches.length && (e.key === 'ArrowDown' || e.key === 'ArrowUp')) {
            e.preventDefault();
            const next = (active + (e.key === 'ArrowDown' ? 1 : -1) + matches.length) % matches.length;
            setActive(next);
            list.current?.children[next]?.scrollIntoView({ block: 'nearest' });
        }
    }

    return (
        <Dialog open={open} onClose={onClose} title="Quick search" wide>
            <div className="quick-search flex h-full min-h-0 flex-col">
                <div className="flex items-center gap-3 rounded-lg border border-studio-border-strong px-3 py-0.5 focus-within:border-studio-accent focus-within:ring-2 focus-within:ring-studio-accent/30">
                    <Icon name="search" size={19} />
                    <input
                        data-initial-focus
                        role="combobox"
                        type="text"
                        aria-controls={listId}
                        aria-expanded="true"
                        aria-autocomplete="list"
                        aria-activedescendant={matches[active] ? `${listId}-${active}` : undefined}
                        aria-label="Search threads and messages"
                        value={input}
                        onChange={(e) => {
                            setInput(e.target.value);
                            setActive(0);
                            list.current?.scrollTo(0, 0);
                        }}
                        onKeyDown={handleKeys}
                        placeholder="Search messages, threads, channels or tools…"
                        className="min-h-11 min-w-0 flex-1 text-base focus:outline-none"
                    />
                </div>
                <div role="status" className="muted my-3">
                    {!query
                        ? 'Jump to a channel or workspace tool'
                        : loading
                          ? 'Searching…'
                          : !results
                            ? 'Search unavailable. Try full search or choose a destination.'
                            : !matches.length
                              ? 'No matches. Try a handle, keyword or commit SHA.'
                              : `${results.total_threads} threads and ${results.total_messages} messages in your channels`}
                </div>
                <ul
                    role="listbox"
                    aria-label="Quick search results"
                    id={listId}
                    ref={list}
                    className="min-h-0 flex-1 overflow-auto overscroll-contain"
                >
                    {matches.map((match, i) => (
                        <li
                            key={match.href}
                            role="option"
                            id={`${listId}-${i}`}
                            aria-selected={active === i}
                            onPointerMove={() => setActive(i)}
                            onClick={() => navigate(match.href)}
                            className="flex min-h-11 cursor-pointer items-center gap-3 rounded-lg px-3 py-2 aria-selected:bg-indigo-50 aria-selected:text-studio-accent"
                        >
                            <Icon name={match.icon} />
                            <div className="min-w-0 flex-1">
                                <p className="truncate font-semibold">{match.title}</p>
                                {match.snippet && (
                                    <p className="line-clamp-2 text-sm text-studio-ink-muted">{match.snippet}</p>
                                )}
                                {match.detail && <p className="muted truncate">{match.detail}</p>}
                            </div>
                            {active === i && <Icon name="forward" />}
                        </li>
                    ))}
                </ul>
                <div className="section-bar mt-3 border-t border-studio-border pt-3">
                    <span className="muted hidden sm:block">↑ ↓ Navigate　 Enter Open　 Esc Close</span>
                    <Link href={fullUrl} onClick={onClose} className="btn btn-sm">
                        Open full search <Icon name="forward" />
                    </Link>
                </div>
            </div>
        </Dialog>
    );
}
