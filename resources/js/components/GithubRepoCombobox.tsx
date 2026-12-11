import { useEffect, useId, useMemo, useRef, useState } from 'react';

import type { GithubRepoOption } from '../types/board';

const OWNER_REPO_PATTERN = /^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/;

interface GithubRepoComboboxProps {
    id?: string;
    ariaLabel?: string;
    value: string;
    onChange: (value: string) => void;
    repos: GithubRepoOption[];
    loading?: boolean;
    error?: string | null;
    disabledRepos?: Set<string>;
    githubConnected?: boolean;
    githubOAuthEnabled?: boolean;
    returnTo?: string;
    onRefresh?: () => void;
    placeholder?: string;
    compact?: boolean;
    required?: boolean;
}

type FlatOption = { kind: 'repo'; repo: GithubRepoOption; disabled: boolean } | { kind: 'custom'; fullName: string };

export function GithubRepoCombobox({
    id,
    ariaLabel,
    value,
    onChange,
    repos,
    loading = false,
    error = null,
    disabledRepos,
    githubConnected = false,
    githubOAuthEnabled = false,
    returnTo,
    onRefresh,
    placeholder = 'Search or type owner/repo...',
    compact = false,
    required = false,
}: GithubRepoComboboxProps) {
    const listboxId = useId();
    const containerRef = useRef<HTMLDivElement>(null);
    const [open, setOpen] = useState(false);
    const [query, setQuery] = useState(value);
    const [hasTyped, setHasTyped] = useState(false);
    const [highlightedIndex, setHighlightedIndex] = useState(0);

    useEffect(() => {
        if (!open) {
            setQuery(value);
            setHasTyped(false);
        }
    }, [value, open]);

    const searchText = hasTyped ? query.trim().toLowerCase() : '';

    const filteredRepos = useMemo(() => {
        if (!searchText) {
            return repos;
        }
        return repos.filter(
            (repo) =>
                repo.full_name.toLowerCase().includes(searchText) ||
                repo.owner.toLowerCase().includes(searchText) ||
                repo.name.toLowerCase().includes(searchText),
        );
    }, [repos, searchText]);

    const groupedRepos = useMemo(() => {
        const groups = new Map<string, GithubRepoOption[]>();
        for (const repo of filteredRepos) {
            const owner = repo.owner || repo.full_name.split('/')[0] || 'Other';
            const existing = groups.get(owner);
            if (existing) {
                existing.push(repo);
            } else {
                groups.set(owner, [repo]);
            }
        }
        return Array.from(groups.entries());
    }, [filteredRepos]);

    const trimmedQuery = query.trim();
    const showCustomOption = useMemo(() => {
        if (!hasTyped || !OWNER_REPO_PATTERN.test(trimmedQuery)) {
            return false;
        }
        const lower = trimmedQuery.toLowerCase();
        return !repos.some((r) => r.full_name.toLowerCase() === lower);
    }, [hasTyped, trimmedQuery, repos]);

    const flatOptions = useMemo<FlatOption[]>(() => {
        const items: FlatOption[] = [];
        for (const [, ownerRepos] of groupedRepos) {
            for (const repo of ownerRepos) {
                items.push({
                    kind: 'repo',
                    repo,
                    disabled: Boolean(disabledRepos?.has(repo.full_name.toLowerCase())),
                });
            }
        }
        if (showCustomOption) {
            items.push({ kind: 'custom', fullName: trimmedQuery });
        }
        return items;
    }, [groupedRepos, disabledRepos, showCustomOption, trimmedQuery]);

    useEffect(() => {
        setHighlightedIndex(0);
    }, [searchText, open]);

    useEffect(() => {
        if (!open) {
            return;
        }
        function handleClickOutside(event: MouseEvent) {
            if (containerRef.current && !containerRef.current.contains(event.target as Node)) {
                setOpen(false);
                if (hasTyped) {
                    if (trimmedQuery === '') {
                        onChange('');
                    } else if (OWNER_REPO_PATTERN.test(trimmedQuery)) {
                        onChange(trimmedQuery);
                    } else {
                        setQuery(value);
                    }
                }
                setHasTyped(false);
            }
        }
        document.addEventListener('mousedown', handleClickOutside);
        return () => document.removeEventListener('mousedown', handleClickOutside);
    }, [open, hasTyped, trimmedQuery, value, onChange]);

    function selectRepo(fullName: string) {
        onChange(fullName);
        setQuery(fullName);
        setHasTyped(false);
        setOpen(false);
    }

    function clearSelection() {
        onChange('');
        setQuery('');
        setHasTyped(false);
    }

    const connectHref = returnTo
        ? `/integrations/github/connect?return_to=${encodeURIComponent(returnTo)}`
        : '/integrations/github/connect';

    const inputClasses = compact
        ? 'w-full rounded border border-studio-border-strong bg-studio-surface py-1 pl-2 pr-7 font-mono text-xs text-studio-ink focus:border-studio-accent focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-studio-accent'
        : 'w-full rounded border border-studio-border-strong bg-studio-bg py-1.5 pl-2.5 pr-8 font-mono text-xs text-studio-ink focus:border-studio-accent focus:bg-studio-surface focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-studio-accent';

    return (
        <div ref={containerRef} className="relative">
            <div className="relative">
                <input
                    id={id}
                    aria-label={ariaLabel}
                    type="text"
                    role="combobox"
                    aria-expanded={open}
                    aria-autocomplete="list"
                    aria-controls={listboxId}
                    required={required}
                    placeholder={loading ? 'Loading GitHub repositories...' : placeholder}
                    value={open ? query : value}
                    onFocus={() => {
                        setQuery(value);
                        setHasTyped(false);
                        if (repos.length > 0 || loading || githubConnected) {
                            setOpen(true);
                        }
                    }}
                    onChange={(e) => {
                        const next = e.target.value;
                        setOpen(true);
                        setHasTyped(true);
                        setQuery(next);
                        const trimmedNext = next.trim();
                        if (trimmedNext === '' || OWNER_REPO_PATTERN.test(trimmedNext)) {
                            onChange(trimmedNext);
                        }
                    }}
                    onKeyDown={(e) => {
                        if (e.key === 'ArrowDown') {
                            e.preventDefault();
                            setOpen(true);
                            if (flatOptions.length > 0) {
                                setHighlightedIndex((prev) => (prev + 1) % flatOptions.length);
                            }
                        } else if (e.key === 'ArrowUp') {
                            e.preventDefault();
                            setOpen(true);
                            if (flatOptions.length > 0) {
                                setHighlightedIndex((prev) => (prev - 1 + flatOptions.length) % flatOptions.length);
                            }
                        } else if (e.key === 'Enter' && open) {
                            const active = flatOptions[highlightedIndex];
                            if (active) {
                                e.preventDefault();
                                if (active.kind === 'custom') {
                                    selectRepo(active.fullName);
                                } else if (!active.disabled) {
                                    selectRepo(active.repo.full_name);
                                }
                            } else if (OWNER_REPO_PATTERN.test(trimmedQuery)) {
                                e.preventDefault();
                                selectRepo(trimmedQuery);
                            }
                        } else if (e.key === 'Escape') {
                            setOpen(false);
                            setQuery(value);
                            setHasTyped(false);
                        }
                    }}
                    className={inputClasses}
                />

                {(value || (open && query)) && (
                    <button
                        type="button"
                        aria-label="Clear repository"
                        onMouseDown={(e) => e.preventDefault()}
                        onClick={clearSelection}
                        className="absolute inset-y-0 right-1.5 flex items-center px-1 text-xs text-studio-ink-subtle transition-colors hover:text-studio-ink"
                    >
                        ×
                    </button>
                )}
            </div>

            {open && (
                <div
                    id={listboxId}
                    role="listbox"
                    className={`absolute left-0 z-50 mt-1 w-full overflow-hidden rounded-md border border-studio-border-strong bg-studio-surface shadow-lg ${
                        compact ? 'min-w-[220px]' : ''
                    }`}
                >
                    <div className={`${compact ? 'max-h-52' : 'max-h-64'} overflow-y-auto py-1 text-xs`}>
                        {loading ? (
                            <div className="px-3 py-2 text-studio-ink-muted">Loading repositories from GitHub...</div>
                        ) : groupedRepos.length > 0 ? (
                            groupedRepos.map(([owner, ownerRepos]) => (
                                <div key={owner}>
                                    <div className="sticky top-0 bg-studio-subtle px-2.5 py-1 text-[10px] font-semibold uppercase tracking-wide text-studio-ink-subtle">
                                        {owner}
                                    </div>
                                    {ownerRepos.map((repo) => {
                                        const isDisabled = Boolean(disabledRepos?.has(repo.full_name.toLowerCase()));
                                        const flatIdx = flatOptions.findIndex(
                                            (opt) => opt.kind === 'repo' && opt.repo.full_name === repo.full_name,
                                        );
                                        const isHighlighted = flatIdx === highlightedIndex;
                                        return (
                                            <button
                                                key={repo.full_name}
                                                type="button"
                                                role="option"
                                                aria-selected={value.toLowerCase() === repo.full_name.toLowerCase()}
                                                disabled={isDisabled}
                                                onMouseDown={(e) => {
                                                    e.preventDefault();
                                                    if (!isDisabled) {
                                                        selectRepo(repo.full_name);
                                                    }
                                                }}
                                                onMouseEnter={() => {
                                                    if (flatIdx >= 0) {
                                                        setHighlightedIndex(flatIdx);
                                                    }
                                                }}
                                                className={`flex w-full items-center justify-between gap-2 px-2.5 py-1.5 text-left transition-colors ${
                                                    isDisabled
                                                        ? 'cursor-not-allowed opacity-50'
                                                        : isHighlighted
                                                          ? 'bg-studio-accent/10 text-studio-ink'
                                                          : 'text-studio-ink hover:bg-studio-subtle'
                                                }`}
                                            >
                                                <span className="truncate font-mono">{repo.full_name}</span>
                                                <span className="flex shrink-0 items-center gap-1">
                                                    {repo.private && (
                                                        <span className="rounded border border-studio-border bg-studio-bg px-1 py-0.5 text-[10px] text-studio-ink-muted">
                                                            private
                                                        </span>
                                                    )}
                                                    {isDisabled && (
                                                        <span className="rounded border border-studio-border bg-studio-bg px-1 py-0.5 text-[10px] text-studio-ink-subtle">
                                                            connected
                                                        </span>
                                                    )}
                                                </span>
                                            </button>
                                        );
                                    })}
                                </div>
                            ))
                        ) : (
                            <div className="px-3 py-2 text-studio-ink-muted">
                                {repos.length === 0
                                    ? 'No repositories loaded yet. Type owner/repo or connect GitHub.'
                                    : 'No matching repositories.'}
                            </div>
                        )}

                        {showCustomOption && (
                            <button
                                type="button"
                                role="option"
                                aria-selected={false}
                                onMouseDown={(e) => {
                                    e.preventDefault();
                                    selectRepo(trimmedQuery);
                                }}
                                className="flex w-full items-center justify-between border-t border-studio-border px-2.5 py-1.5 text-left text-studio-accent hover:bg-studio-subtle"
                            >
                                <span className="truncate font-mono">Use &quot;{trimmedQuery}&quot;</span>
                            </button>
                        )}
                    </div>

                    <div className="flex items-center justify-between gap-2 border-t border-studio-border bg-studio-bg px-2.5 py-1.5 text-[11px] text-studio-ink-muted">
                        {!githubConnected && githubOAuthEnabled ? (
                            <a
                                href={connectHref}
                                onMouseDown={(e) => e.stopPropagation()}
                                className="font-medium text-studio-accent hover:underline"
                            >
                                Connect GitHub to load repos
                            </a>
                        ) : (
                            <span>{repos.length} loaded</span>
                        )}
                        {onRefresh && (githubConnected || repos.length > 0) && (
                            <button
                                type="button"
                                disabled={loading}
                                onMouseDown={(e) => {
                                    e.preventDefault();
                                    onRefresh();
                                }}
                                className="font-medium text-studio-ink transition-colors hover:text-studio-accent disabled:opacity-50"
                            >
                                {loading ? 'Refreshing…' : 'Refresh'}
                            </button>
                        )}
                    </div>
                </div>
            )}

            {error && <p className="mt-1 text-[11px] text-rose-700">{error}</p>}
            {!open && !githubConnected && githubOAuthEnabled && repos.length === 0 && !loading && (
                <p className="mt-1 text-[11px] text-studio-ink-muted">
                    <a
                        href={connectHref}
                        className="font-medium text-studio-accent underline decoration-studio-accent/40 underline-offset-2 hover:text-studio-accent-hover"
                    >
                        Connect GitHub
                    </a>{' '}
                    to search your repos.
                </p>
            )}
        </div>
    );
}
