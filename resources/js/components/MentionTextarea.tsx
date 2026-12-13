import { KeyboardEvent, useCallback, useEffect, useId, useLayoutEffect, useMemo, useRef, useState } from 'react';

export interface MentionCandidate {
    handle: string;
    label: string;
    badge?: string;
    status?: 'online' | 'idle' | 'offline';
    isBroadcast?: boolean;
}

interface ActiveMention {
    query: string;
    start: number;
    end: number;
}

interface MentionTextareaProps {
    value: string;
    onChange: (value: string) => void;
    candidates: MentionCandidate[];
    onSubmitShortcut?: () => void;
    onEscape?: () => void;
    focusTrigger?: number;
    placeholder?: string;
    ariaLabel?: string;
    rows?: number;
    autoGrow?: boolean;
    maxHeightPx?: number;
    className?: string;
    popoverDirection?: 'up' | 'down';
}

const ACTIVE_MENTION_PATTERN = /(?:^|[\s(["'])@([a-z0-9_-]*)$/i;

function detectMentionAtCaret(text: string, caret: number): ActiveMention | null {
    const beforeCaret = text.slice(0, caret);
    const match = ACTIVE_MENTION_PATTERN.exec(beforeCaret);
    if (!match) {
        return null;
    }
    const query = match[1] ?? '';
    const start = caret - query.length - 1;
    if (start < 0 || text[start] !== '@') {
        return null;
    }
    return { query, start, end: caret };
}

export function MentionTextarea({
    value,
    onChange,
    candidates,
    onSubmitShortcut,
    onEscape,
    focusTrigger = 0,
    placeholder,
    ariaLabel,
    rows = 3,
    autoGrow = false,
    maxHeightPx = 144,
    className = '',
    popoverDirection = 'up',
}: MentionTextareaProps) {
    const listboxId = useId();
    const textareaRef = useRef<HTMLTextAreaElement>(null);
    const suppressNextNewlineRef = useRef(false);
    const suppressTimerRef = useRef<number | null>(null);
    const lastInsertedRef = useRef<{
        beforeLen: number;
        inserted: string;
        afterLen: number;
        expectedPrefix: string;
        expectedSuffix: string;
    } | null>(null);
    const [activeMention, setActiveMention] = useState<ActiveMention | null>(null);
    const [dismissedStart, setDismissedStart] = useState<number | null>(null);
    const [highlightedIndex, setHighlightedIndex] = useState(0);

    useEffect(() => {
        if (focusTrigger > 0) {
            textareaRef.current?.focus();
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

    const filteredCandidates = useMemo(() => {
        if (!activeMention) {
            return [];
        }
        const q = activeMention.query.trim().toLowerCase();
        const matches = q
            ? candidates.filter(
                  (c) =>
                      c.handle.toLowerCase().includes(q) ||
                      c.label.toLowerCase().includes(q) ||
                      (c.badge?.toLowerCase().includes(q) ?? false),
              )
            : candidates;
        return matches.slice(0, 8);
    }, [activeMention, candidates]);

    const isOpen = activeMention !== null && dismissedStart !== activeMention.start && filteredCandidates.length > 0;

    useEffect(() => {
        setHighlightedIndex(0);
    }, [activeMention?.query, activeMention?.start]);

    useEffect(() => {
        if (highlightedIndex >= filteredCandidates.length) {
            setHighlightedIndex(0);
        }
    }, [highlightedIndex, filteredCandidates.length]);

    function updateMentionFromTextarea(nextValue: string, caret: number | null) {
        if (caret === null) {
            setActiveMention(null);
            return;
        }
        const detected = detectMentionAtCaret(nextValue, caret);
        setActiveMention(detected);
        if (!detected || detected.start !== dismissedStart) {
            setDismissedStart(null);
        }
    }

    function insertCandidate(candidate: MentionCandidate, fromEnter = false) {
        if (!activeMention) {
            return;
        }
        const before = value.slice(0, activeMention.start);
        const after = value.slice(activeMention.end);
        const inserted = `@${candidate.handle} `;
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

        setActiveMention(null);
        setDismissedStart(null);
        onChange(nextValue);

        requestAnimationFrame(() => {
            const el = textareaRef.current;
            if (el) {
                el.focus();
                el.setSelectionRange(nextCaret, nextCaret);
            }
        });
    }

    function handleKeyDown(e: KeyboardEvent<HTMLTextAreaElement>) {
        if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
            e.preventDefault();
            setActiveMention(null);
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
        if (e.key === 'Enter' || e.key === 'Tab') {
            e.preventDefault();
            const chosen = filteredCandidates[highlightedIndex] ?? filteredCandidates[0];
            if (chosen) {
                insertCandidate(chosen, e.key === 'Enter');
            }
            return;
        }
        if (e.key === 'Escape') {
            e.preventDefault();
            if (activeMention) {
                setDismissedStart(activeMention.start);
            }
            setActiveMention(null);
        }
    }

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
        <div className="relative min-w-0 flex-1">
            {isOpen && (
                <div
                    id={listboxId}
                    role="listbox"
                    aria-label="Mention suggestions"
                    className={`absolute left-0 right-0 z-30 overflow-y-auto overscroll-contain rounded-lg border border-studio-border-strong bg-studio-surface p-1 shadow-lg ${
                        popoverDirection === 'down' ? 'top-full mt-1.5 max-h-48' : 'bottom-full mb-1.5 max-h-60'
                    }`}
                >
                    {filteredCandidates.map((item, idx) => {
                        const active = idx === highlightedIndex;
                        return (
                            <button
                                key={item.handle}
                                type="button"
                                role="option"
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
                                    <span className={`h-2 w-2 shrink-0 rounded-full ${statusDotClass(item)}`} />
                                    <span
                                        className={`shrink-0 font-mono font-semibold ${
                                            item.isBroadcast ? 'text-amber-800' : 'text-studio-accent'
                                        }`}
                                    >
                                        @{item.handle}
                                    </span>
                                    <span className="truncate text-studio-ink-muted">{item.label}</span>
                                </span>
                                {item.badge && (
                                    <span className="shrink-0 rounded border border-studio-border bg-studio-bg px-1.5 py-0.5 text-[10px] text-studio-ink-subtle">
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
                            requestAnimationFrame(() => {
                                const el = textareaRef.current;
                                if (el) {
                                    el.focus();
                                    el.setSelectionRange(splitIdx, splitIdx);
                                }
                            });
                        }
                    }
                    onChange(nextVal);
                    updateMentionFromTextarea(nextVal, nextCaret);
                }}
                onClick={(e) => updateMentionFromTextarea(e.currentTarget.value, e.currentTarget.selectionStart)}
                onKeyUp={(e) => {
                    if (e.key === 'ArrowLeft' || e.key === 'ArrowRight' || e.key === 'Home' || e.key === 'End') {
                        updateMentionFromTextarea(e.currentTarget.value, e.currentTarget.selectionStart);
                    }
                }}
                onBlur={() => setActiveMention(null)}
                onKeyDown={handleKeyDown}
                placeholder={placeholder}
                className={className}
            />
        </div>
    );
}
