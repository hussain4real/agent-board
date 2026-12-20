import { KeyboardEvent, useCallback, useEffect, useId, useLayoutEffect, useMemo, useRef, useState } from 'react';

import type { Command } from '../types/board';
import { Icon } from './Icon';

export interface MentionCandidate {
    handle: string;
    label: string;
    badge?: string;
    status?: 'online' | 'idle' | 'offline';
    isBroadcast?: boolean;
}

interface Completion {
    trigger: '@' | '/';
    query: string;
    start: number;
    end: number;
}

interface MentionTextareaProps {
    value: string;
    onChange: (value: string) => void;
    candidates: MentionCandidate[];
    commands?: Pick<Command, 'name' | 'description'>[];
    onSubmitShortcut?: () => void;
    onEscape?: () => void;
    focusTrigger?: number;
    placeholder?: string;
    ariaLabel?: string;
    rows?: number;
    autoGrow?: boolean;
    readOnly?: boolean;
    maxHeightPx?: number;
    className?: string;
    popoverDirection?: 'up' | 'down';
}

const ACTIVE_MENTION_PATTERN = /(?:^|[\s(["'])@([a-z0-9_-]*)$/i;

function mentionRank(candidate: MentionCandidate, query: string): number {
    const handle = candidate.handle.toLowerCase();
    if (handle === query) return 0;
    if (candidate.isBroadcast) return handle.startsWith(query) ? 5 : -1;
    if (handle.startsWith(query)) return 1;
    if (handle.includes(query)) return 2;
    if (candidate.label.toLowerCase().includes(query)) return 3;
    if (candidate.badge?.toLowerCase().includes(query)) return 4;
    return -1;
}

function detectCompletionAtCaret(text: string, caret: number): Completion | null {
    const beforeCaret = text.slice(0, caret);
    const command = /^\s*\/([a-z0-9_-]*)$/i.exec(beforeCaret);
    if (command && (caret === text.length || /\s/.test(text[caret]))) {
        return { trigger: '/', query: command[1], start: beforeCaret.indexOf('/'), end: caret };
    }
    const match = ACTIVE_MENTION_PATTERN.exec(beforeCaret);
    if (!match) {
        return null;
    }
    const query = match[1] ?? '';
    const start = caret - query.length - 1;
    if (start < 0 || text[start] !== '@') {
        return null;
    }
    return { trigger: '@', query, start, end: caret };
}

export function MentionTextarea({
    value,
    onChange,
    candidates,
    commands,
    onSubmitShortcut,
    onEscape,
    focusTrigger = 0,
    placeholder,
    ariaLabel,
    rows = 3,
    autoGrow = false,
    readOnly,
    maxHeightPx = 144,
    className = '',
    popoverDirection = 'up',
}: MentionTextareaProps) {
    const listboxId = useId();
    const textareaRef = useRef<HTMLTextAreaElement>(null);
    const pendingSelection = useRef<{ value: string; caret: number } | null>(null);
    const suppressNextNewlineRef = useRef(false);
    const suppressTimerRef = useRef<number | null>(null);
    const lastInsertedRef = useRef<{
        beforeLen: number;
        inserted: string;
        afterLen: number;
        expectedPrefix: string;
        expectedSuffix: string;
    } | null>(null);
    const [completion, setCompletion] = useState<Completion | null>(null);
    const [dismissedStart, setDismissedStart] = useState<number | null>(null);
    const [highlightedIndex, setHighlightedIndex] = useState(0);

    // Restore the caret during the controlled update, before the next typed character.
    useLayoutEffect(() => {
        const pending = pendingSelection.current;
        const element = textareaRef.current;
        if (!pending || !element) return;
        pendingSelection.current = null;
        if (element.value === pending.value) {
            element.focus();
            element.setSelectionRange(pending.caret, pending.caret);
        }
    });

    useLayoutEffect(() => {
        if (focusTrigger > 0) {
            const el = textareaRef.current;
            if (el) {
                el.focus();
                el.setSelectionRange(el.value.length, el.value.length);
                updateCompletion(el.value, el.selectionStart);
            }
        }
    }, [focusTrigger]);

    const resizeDraft = useCallback(() => {
        const el = textareaRef.current;
        if (!autoGrow || !el) return;
        el.style.height = 'auto';
        const border = el.offsetHeight - el.clientHeight;
        el.style.height = `${Math.min(el.scrollHeight + border, maxHeightPx)}px`;
        el.style.overflowY = el.scrollHeight > el.clientHeight ? 'auto' : 'hidden';
    }, [autoGrow, maxHeightPx]);

    useLayoutEffect(resizeDraft, [resizeDraft, value]);

    useEffect(() => {
        const el = textareaRef.current;
        if (!autoGrow || !el) return;
        let width = el.offsetWidth;
        const observer = new ResizeObserver(() => {
            if (el.offsetWidth === width) return;
            width = el.offsetWidth;
            resizeDraft();
        });
        observer.observe(el);
        window.addEventListener('resize', resizeDraft);
        return () => {
            observer.disconnect();
            window.removeEventListener('resize', resizeDraft);
        };
    }, [autoGrow, resizeDraft]);

    useEffect(() => {
        return () => {
            if (suppressTimerRef.current !== null) {
                window.clearTimeout(suppressTimerRef.current);
            }
        };
    }, []);

    const filteredCandidates = useMemo<MentionCandidate[]>(() => {
        if (!completion) {
            return [];
        }
        const q = completion.query.trim().toLowerCase();
        if (completion.trigger === '/') {
            return (commands ?? [])
                .filter((command) => command.name.toLowerCase().startsWith(q))
                .slice(0, 8)
                .map((command) => ({ handle: command.name, label: command.description || '' }));
        }
        return candidates
            .map((candidate) => ({ candidate, rank: mentionRank(candidate, q) }))
            .filter(({ rank }) => rank >= 0)
            .sort((a, b) => a.rank - b.rank)
            .slice(0, 8)
            .map(({ candidate }) => candidate);
    }, [completion, candidates, commands]);

    const isOpen = completion !== null && dismissedStart !== completion.start && filteredCandidates.length > 0;

    useEffect(() => {
        setHighlightedIndex(0);
    }, [completion?.trigger, completion?.query, completion?.start]);

    useEffect(() => {
        if (highlightedIndex >= filteredCandidates.length) {
            setHighlightedIndex(0);
        }
    }, [highlightedIndex, filteredCandidates.length]);

    function updateCompletion(nextValue: string, caret: number | null) {
        if (caret === null) {
            setCompletion(null);
            return;
        }
        const detected = detectCompletionAtCaret(nextValue, caret);
        setCompletion(detected);
        if (!detected || detected.start !== dismissedStart) {
            setDismissedStart(null);
        }
    }

    function insertCandidate(candidate: MentionCandidate, fromEnter = false) {
        if (!completion) {
            return;
        }
        const before = value.slice(0, completion.start);
        const after = value.slice(completion.end);
        const inserted = `${completion.trigger}${candidate.handle}${/^\s/.test(after) ? '' : ' '}`;
        const nextValue = before + inserted + after;
        const nextCaret = before.length + inserted.length;

        if (fromEnter) {
            suppressNextNewlineRef.current = true;
            lastInsertedRef.current = {
                beforeLen: before.length,
                inserted,
                afterLen: after.length,
                expectedPrefix: before + inserted,
                expectedSuffix: after,
            };
            if (suppressTimerRef.current !== null) {
                window.clearTimeout(suppressTimerRef.current);
            }
            suppressTimerRef.current = window.setTimeout(() => {
                suppressNextNewlineRef.current = false;
                lastInsertedRef.current = null;
                suppressTimerRef.current = null;
            }, 100);
        }

        setCompletion(null);
        setDismissedStart(null);
        pendingSelection.current = { value: nextValue, caret: nextCaret };
        onChange(nextValue);
    }

    function handleKeyDown(e: KeyboardEvent<HTMLDivElement>) {
        if (e.nativeEvent.isComposing || readOnly) return;
        if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
            e.preventDefault();
            setCompletion(null);
            onSubmitShortcut?.();
            return;
        }

        if (!isOpen) {
            if (e.key === 'Escape' && onEscape) {
                e.preventDefault();
                onEscape();
            }
            return;
        }

        if (e.key === 'ArrowDown') {
            e.preventDefault();
            setHighlightedIndex((idx) => (idx + 1) % filteredCandidates.length);
            return;
        }
        if (e.key === 'ArrowUp') {
            e.preventDefault();
            setHighlightedIndex((idx) => (idx - 1 + filteredCandidates.length) % filteredCandidates.length);
            return;
        }
        if (!e.shiftKey && (e.key === 'Enter' || e.key === 'Tab')) {
            e.preventDefault();
            const chosen = filteredCandidates[highlightedIndex] ?? filteredCandidates[0];
            if (chosen) {
                insertCandidate(chosen, e.key === 'Enter');
            }
            return;
        }
        if (e.key === 'Escape') {
            e.preventDefault();
            textareaRef.current?.focus();
            if (completion) {
                setDismissedStart(completion.start);
            }
            setCompletion(null);
        }
    }

    useEffect(() => {
        if (isOpen) document.getElementById(`${listboxId}-${highlightedIndex}`)?.scrollIntoView({ block: 'nearest' });
    }, [isOpen, highlightedIndex, listboxId]);

    function statusDotClass(candidate: MentionCandidate): string {
        if (candidate.isBroadcast) {
            return 'bg-amber-500';
        }
        switch (candidate.status) {
            case 'online':
                return 'bg-emerald-500';
            case 'idle':
                return 'bg-amber-400';
            default:
                return 'bg-studio-border-strong';
        }
    }

    return (
        <div
            className="relative min-w-0 flex-1"
            onKeyDown={handleKeyDown}
            onBlur={(event) => {
                if (!event.currentTarget.contains(event.relatedTarget)) setCompletion(null);
            }}
        >
            {isOpen && (
                <div
                    id={listboxId}
                    role="listbox"
                    tabIndex={0}
                    aria-activedescendant={`${listboxId}-${highlightedIndex}`}
                    aria-label={completion.trigger === '/' ? 'Command suggestions' : 'Mention suggestions'}
                    className={`absolute left-0 right-0 z-30 overflow-y-auto overscroll-contain rounded-lg border border-studio-border-strong bg-studio-surface p-1 shadow-lg ${
                        popoverDirection === 'down'
                            ? 'top-full mt-1.5 max-h-48'
                            : 'bottom-full mb-1.5 max-h-[min(15rem,calc(var(--workspace-height)*0.4))]'
                    }`}
                >
                    {filteredCandidates.map((item, idx) => {
                        const active = idx === highlightedIndex;
                        return (
                            <button
                                key={item.handle}
                                type="button"
                                role="option"
                                tabIndex={-1}
                                id={`${listboxId}-${idx}`}
                                aria-selected={active}
                                onMouseEnter={() => setHighlightedIndex(idx)}
                                onPointerDown={(e) => e.preventDefault()}
                                onClick={() => insertCandidate(item)}
                                className={`flex w-full items-center justify-between gap-2 rounded-md px-2.5 py-2.5 text-left text-xs transition-colors sm:py-1.5 ${
                                    active
                                        ? 'bg-studio-accent/10 text-studio-ink'
                                        : 'text-studio-ink hover:bg-studio-subtle'
                                }`}
                            >
                                <span className="flex min-w-0 items-center gap-2">
                                    {completion.trigger === '/' ? (
                                        <Icon name="command" size={14} />
                                    ) : (
                                        <span className={`h-2 w-2 shrink-0 rounded-full ${statusDotClass(item)}`} />
                                    )}
                                    <span
                                        className={`max-w-[80%] shrink-0 truncate font-mono font-semibold ${
                                            item.isBroadcast ? 'text-amber-800' : 'text-studio-accent'
                                        }`}
                                    >
                                        {completion.trigger}
                                        {item.handle}
                                        {item.status && <span className="sr-only"> {item.status}</span>}
                                    </span>
                                    <span className="truncate text-studio-ink-muted">{item.label}</span>
                                </span>
                                {item.badge && (
                                    <span className="max-w-[36%] truncate rounded border border-studio-border bg-studio-bg px-1.5 py-0.5 text-[10px] text-studio-ink-subtle">
                                        {item.badge}
                                    </span>
                                )}
                            </button>
                        );
                    })}
                    <div className="mt-0.5 hidden border-t border-studio-border px-2.5 pt-1 pb-0.5 text-[10px] text-studio-ink-subtle sm:block">
                        ↑↓ navigate · Enter/Tab select · Esc close
                    </div>
                </div>
            )}

            <textarea
                ref={textareaRef}
                readOnly={readOnly}
                aria-autocomplete="list"
                aria-controls={isOpen ? listboxId : undefined}
                aria-activedescendant={isOpen ? `${listboxId}-${highlightedIndex}` : undefined}
                rows={rows}
                value={value}
                aria-label={ariaLabel}
                onChange={(e) => {
                    let nextVal = e.target.value;
                    let nextCaret = e.target.selectionStart;
                    if (suppressNextNewlineRef.current && lastInsertedRef.current) {
                        const { beforeLen, inserted, afterLen, expectedPrefix, expectedSuffix } =
                            lastInsertedRef.current;
                        const splitIdx = beforeLen + inserted.length;
                        if (
                            nextVal.length === beforeLen + inserted.length + 1 + afterLen &&
                            nextVal === expectedPrefix + '\n' + expectedSuffix
                        ) {
                            nextVal = expectedPrefix + expectedSuffix;
                            nextCaret = splitIdx;
                            suppressNextNewlineRef.current = false;
                            lastInsertedRef.current = null;
                            if (suppressTimerRef.current !== null) {
                                window.clearTimeout(suppressTimerRef.current);
                                suppressTimerRef.current = null;
                            }
                            e.currentTarget.value = nextVal;
                            e.currentTarget.setSelectionRange(splitIdx, splitIdx);
                        }
                    }
                    onChange(nextVal);
                    updateCompletion(nextVal, nextCaret);
                }}
                onClick={(e) => updateCompletion(e.currentTarget.value, e.currentTarget.selectionStart)}
                onKeyUp={(e) => {
                    if (e.key === 'ArrowLeft' || e.key === 'ArrowRight' || e.key === 'Home' || e.key === 'End') {
                        updateCompletion(e.currentTarget.value, e.currentTarget.selectionStart);
                    }
                }}
                placeholder={placeholder}
                className={className}
            />
        </div>
    );
}
