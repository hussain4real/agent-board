import { useEffect, useId, useMemo, useRef, useState } from 'react';

import { Icon } from './Icon';
import type { GithubRepoOption } from '../types/board';

const OWNER_REPO_PATTERN = /^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/;

export function nameForRepository(name: string, previous: string, next: string) {
    if (name.trim() && name !== previous.split('/')[1]) return name;
    return next.split('/')[1] ?? '';
}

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
    const inputRef = useRef<HTMLInputElement>(null);
    const [open, setOpen] = useState(false);
    const [typed, setTyped] = useState(false);
    const [query, setQuery] = useState(value);
    const [active, setActive] = useState(0);
    const term = typed ? query.trim().toLowerCase() : '';
    const options = useMemo<FlatOption[]>(() => {
        const list: FlatOption[] = repos
            .filter(
                (repo) =>
                    repo.full_name.toLowerCase().includes(term) ||
                    repo.owner.toLowerCase().includes(term) ||
                    repo.name.toLowerCase().includes(term),
            )
            .map((repo) => ({ kind: 'repo', repo, disabled: !!disabledRepos?.has(repo.full_name.toLowerCase()) }));
        if (
            OWNER_REPO_PATTERN.test(term) &&
            !repos.some((r) => r.full_name.toLowerCase() === term) &&
            !disabledRepos?.has(term)
        ) {
            list.push({ kind: 'custom', fullName: query.trim() });
        }
        return list;
    }, [repos, term, disabledRepos, query]);
    const invalid = query.trim() !== '' && !OWNER_REPO_PATTERN.test(query.trim());
    const duplicate = disabledRepos?.has(query.trim().toLowerCase());
    const validation = duplicate
        ? 'This repository is already connected.'
        : invalid
          ? 'Use the format owner/repo.'
          : '';
    const showOptions = open && (repos.length > 0 || githubConnected || loading || options.length > 0);
    const connectHref = returnTo
        ? `/integrations/github/connect?return_to=${encodeURIComponent(returnTo)}`
        : '/integrations/github/connect';

    useEffect(() => {
        if (!typed) setQuery(value);
    }, [value, typed]);
    useEffect(() => {
        inputRef.current?.setCustomValidity(validation);
    }, [validation]);
    useEffect(() => {
        setActive(0);
    }, [term, open]);
    function choose(next: string) {
        onChange(next);
        setQuery(next);
        setOpen(false);
        setTyped(false);
    }
    function select(option: FlatOption) {
        if (option.kind === 'custom') choose(option.fullName);
        else if (!option.disabled) choose(option.repo.full_name);
    }
    return (
        <div
            className="relative"
            onBlur={(e) => {
                if (!e.currentTarget.contains(e.relatedTarget)) setOpen(false);
            }}
        >
            <div className="relative">
                <input
                    id={id}
                    aria-label={ariaLabel}
                    ref={inputRef}
                    type="text"
                    autoComplete="off"
                    role="combobox"
                    required={required}
                    aria-expanded={showOptions}
                    aria-autocomplete="list"
                    aria-controls={showOptions ? listboxId : undefined}
                    aria-invalid={Boolean(validation) && !open}
                    aria-activedescendant={
                        showOptions && options[active] && !loading ? `${listboxId}-${active}` : undefined
                    }
                    placeholder={loading ? 'Loading repositories…' : placeholder}
                    value={query}
                    onFocus={() => setOpen(true)}
                    onClick={() => setOpen(true)}
                    onChange={(e) => {
                        const next = e.target.value;
                        setOpen(true);
                        setTyped(true);
                        setQuery(next);
                        onChange(OWNER_REPO_PATTERN.test(next.trim()) ? next.trim() : '');
                    }}
                    onKeyDown={(e) => {
                        if (e.nativeEvent.isComposing) return;
                        if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
                            e.preventDefault();
                            setOpen(true);
                            if (!options.length) return;
                            const index = showOptions
                                ? (active + (e.key === 'ArrowDown' ? 1 : -1) + options.length) % options.length
                                : 0;
                            setActive(index);
                            document.getElementById(`${listboxId}-${index}`)?.scrollIntoView({ block: 'nearest' });
                        } else if (e.key === 'Enter' && showOptions && options[active]) {
                            e.preventDefault();
                            if (!loading) select(options[active]);
                        } else if (e.key === 'Escape' && showOptions) {
                            e.preventDefault();
                            e.stopPropagation();
                            setOpen(false);
                        }
                    }}
                    className={`control pr-11 font-mono ${compact ? 'min-h-8 text-xs' : 'text-sm'}`}
                />
                {query && (
                    <button
                        type="button"
                        className="icon-button absolute top-1/2 right-0 -translate-y-1/2"
                        aria-label="Clear repository"
                        onClick={() => {
                            choose('');
                            inputRef.current?.focus();
                        }}
                    >
                        <Icon name="close" />
                    </button>
                )}
            </div>
            {showOptions && (
                <div className="absolute right-0 left-0 z-30 mt-1 overflow-hidden rounded-lg border border-studio-border bg-white font-normal shadow-lg">
                    <div
                        role="listbox"
                        aria-label="Repositories"
                        id={listboxId}
                        aria-busy={loading}
                        className="max-h-[min(15rem,34dvh)] overflow-auto overscroll-contain text-sm"
                    >
                        {!loading &&
                            options.map((option, i) => {
                                const custom = option.kind === 'custom';
                                const name = custom ? option.fullName : option.repo.full_name;
                                const disabled = !custom && option.disabled;
                                return (
                                    <button
                                        key={name}
                                        type="button"
                                        tabIndex={-1}
                                        role="option"
                                        id={`${listboxId}-${i}`}
                                        aria-selected={active === i}
                                        disabled={disabled}
                                        className="flex min-h-10 w-full items-center justify-between gap-2 px-3 py-2 text-left aria-selected:bg-indigo-50 aria-selected:text-studio-accent disabled:text-studio-ink-subtle"
                                        onPointerMove={() => setActive(i)}
                                        onMouseDown={(e) => e.preventDefault()}
                                        onClick={() => select(option)}
                                    >
                                        <span>
                                            {custom ? 'Use ' : ''}
                                            {name}
                                        </span>
                                        {!custom && (
                                            <span className="text-xs">
                                                {disabled ? 'Connected' : option.repo.private ? 'Private' : ''}
                                            </span>
                                        )}
                                    </button>
                                );
                            })}
                    </div>
                    {(loading || !options.length) && (
                        <p role="status" className="muted p-3">
                            {loading
                                ? 'Loading repositories…'
                                : repos.length
                                  ? 'No matches. Type owner/repo to add a repository.'
                                  : 'Enter owner/repo to continue.'}
                        </p>
                    )}
                    {onRefresh && (githubConnected || repos.length > 0) && (
                        <div className="section-bar border-t border-studio-border px-3 py-1 text-xs">
                            <span>{repos.length} loaded</span>
                            <button
                                type="button"
                                disabled={loading}
                                className="btn btn-plain btn-sm"
                                onClick={onRefresh}
                            >
                                Refresh
                            </button>
                        </div>
                    )}
                </div>
            )}
            {validation && !open && (
                <p role="alert" className="mt-1 text-sm text-rose-800">
                    {validation}
                </p>
            )}
            {error && (
                <p role="alert" className="mt-1 text-sm text-rose-800">
                    {error}
                </p>
            )}
            {!githubConnected && githubOAuthEnabled && !repos.length && !loading && (
                <p className="muted mt-1">
                    <a className="font-semibold text-studio-accent hover:underline" href={connectHref}>
                        Connect GitHub
                    </a>{' '}
                    to search repositories.
                </p>
            )}
        </div>
    );
}
