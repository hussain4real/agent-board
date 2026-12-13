import { Head, Link, router, usePage } from '@inertiajs/react';
import { type FormEvent, Fragment, useCallback, useEffect, useMemo, useRef, useState } from 'react';

import { stripMarkdown } from '../../components/MarkdownBody';
import { TableScroll } from '../../components/TableScroll';
import { useLiveEvents } from '../../hooks/useLiveEvents';
import BoardLayout from '../../layouts/BoardLayout';
import {
    DELIVERY_STAGE_META,
    formatFullTimestamp,
    formatShortTimestamp,
    isRetryExhausted,
    MAX_INBOX_RETRIES,
    MAX_NUDGE_NOTE_LENGTH,
    needsCheckStatus,
    normalizeDeliveryStage,
    primaryDeliveryTimestamp,
} from '../../lib/delivery';
import { normalizePresenceStatus, PRESENCE_META, presenceTooltip } from '../../lib/presence';
import type { Identity, InboxItem, SharedPageProps } from '../../types/board';

interface Props {
    items: InboxItem[];
    stateFilter: string;
    identityFilter: string;
    projectFilter?: string;
}

const STATE_STYLES: Record<InboxItem['state'], string> = {
    unread: 'border-amber-200 bg-amber-50 text-amber-800',
    claimed: 'border-blue-200 bg-blue-50 text-blue-800',
    acked: 'border-emerald-200 bg-emerald-50 text-emerald-800',
    failed: 'border-rose-200 bg-rose-50 text-rose-800',
};

export default function InboxIndex({ items, stateFilter, identityFilter, projectFilter = '' }: Props) {
    const page = usePage<SharedPageProps>();
    const { auth, sidebar } = page.props;
    const projects = sidebar.projects ?? [];
    const hasActiveFilters = Boolean(stateFilter || identityFilter || projectFilter);
    const returnTo = page.url || '/inbox';
    const [retryingId, setRetryingId] = useState<number | null>(null);
    const [expandedStatusId, setExpandedStatusId] = useState<number | null>(null);
    const [nudgeRowId, setNudgeRowId] = useState<number | null>(null);
    const [nudgeNote, setNudgeNote] = useState('');
    const [nudgingId, setNudgingId] = useState<number | null>(null);
    const reloadTimerRef = useRef<number | null>(null);

    const ownedIdentityIds = useMemo(() => {
        if (!auth.user) return [];
        const uid = auth.user.id;
        return sidebar.identities
            .filter((id) => !id.is_archived && (id.owner_user_id === uid || id.user_id === uid))
            .map((id) => id.id);
    }, [auth.user, sidebar.identities]);

    const scheduleInboxReload = useCallback(() => {
        if (reloadTimerRef.current !== null) {
            return;
        }
        reloadTimerRef.current = window.setTimeout(() => {
            reloadTimerRef.current = null;
            router.reload({ only: ['items', 'sidebar'] });
        }, 300);
    }, []);

    useEffect(() => {
        return () => {
            if (reloadTimerRef.current !== null) {
                window.clearTimeout(reloadTimerRef.current);
            }
        };
    }, []);

    const liveStatus = useLiveEvents({
        enabled: ownedIdentityIds.length > 0,
        identityIds: ownedIdentityIds,
        onEvent: (ev) => {
            if (ev.type === 'inbox.updated') {
                scheduleInboxReload();
            }
        },
        onReconnect: scheduleInboxReload,
        onFallbackRefresh: scheduleInboxReload,
        onSafetyRefresh: scheduleInboxReload,
    });

    if (nudgeRowId !== null && !items.some((item) => item.id === nudgeRowId && item.can_nudge)) {
        setNudgeRowId(null);
        setNudgeNote('');
    }
    const [highlightedItemId, setHighlightedItemId] = useState<number | null>(null);

    useEffect(() => {
        const match = window.location.hash.match(/^#inbox-item-(\d+)$/);
        if (!match) return;
        const targetId = Number(match[1]);
        if (!items.some((item) => item.id === targetId)) return;
        setExpandedStatusId(targetId);
        setHighlightedItemId(targetId);
        const candidates = document.querySelectorAll<HTMLElement>(`[data-inbox-item-id="${targetId}"]`);
        const row = Array.from(candidates).find((el) => el.offsetParent !== null) ?? candidates[0];
        if (row) {
            const reduceMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
            row.scrollIntoView({ behavior: reduceMotion ? 'auto' : 'smooth', block: 'center' });
        }
    }, [items]);

    const myUnread = auth.identity ? (sidebar.unreadCounts?.[String(auth.identity.id)] ?? 0) : 0;
    const agentUnread = Object.entries(sidebar.unreadCounts ?? {}).reduce(
        (sum, [idStr, n]) => (auth.identity && idStr === String(auth.identity.id) ? sum : sum + n),
        0,
    );

    function canManageIdentity(id?: Identity | null): boolean {
        if (!auth.user || !id) return false;
        if (id.owner_user_id != null) {
            return id.owner_user_id === auth.user.id;
        }
        return id.user_id === auth.user.id;
    }

    const selectedIdentity = identityFilter
        ? sidebar.identities.find((id) => String(id.id) === identityFilter)
        : undefined;
    const selectedUnread = selectedIdentity ? (sidebar.unreadCounts?.[String(selectedIdentity.id)] ?? 0) : 0;
    const showSelectedAckAll = Boolean(selectedIdentity && canManageIdentity(selectedIdentity) && selectedUnread > 0);

    function inboxURL(overrides: { state?: string; identity_id?: string; project_id?: string }) {
        const qs = new URLSearchParams();
        const st = overrides.state !== undefined ? overrides.state : stateFilter;
        const id = overrides.identity_id !== undefined ? overrides.identity_id : identityFilter;
        const pj = overrides.project_id !== undefined ? overrides.project_id : projectFilter;
        if (st) qs.set('state', st);
        if (id) qs.set('identity_id', id);
        if (pj) qs.set('project_id', pj);
        const q = qs.toString();
        return q ? `/inbox?${q}` : '/inbox';
    }

    function retryItem(itemId: number) {
        if (retryingId !== null) return;
        setRetryingId(itemId);
        router.post(
            `/inbox/${itemId}/retry`,
            { return_to: returnTo },
            {
                preserveScroll: true,
                onFinish: () => setRetryingId(null),
            },
        );
    }

    function submitNudge(e: FormEvent, itemId: number) {
        e.preventDefault();
        if (nudgingId !== null) return;
        setNudgingId(itemId);
        router.post(
            `/inbox/${itemId}/nudge`,
            { note: nudgeNote.trim(), return_to: returnTo },
            {
                preserveScroll: true,
                onSuccess: () => {
                    setNudgeRowId(null);
                    setNudgeNote('');
                },
                onFinish: () => setNudgingId(null),
            },
        );
    }

    return (
        <>
            <Head title="Inbox Queue - Agent Board" />
            <BoardLayout activeNav="inbox">
                <div className="flex-1 space-y-5 overflow-y-auto p-4 sm:p-6 max-lg:[&_button]:min-h-11">
                    <div className="flex flex-wrap items-center justify-between gap-4">
                        <div>
                            <div className="flex items-center gap-2">
                                <h1 className="text-lg font-semibold tracking-tight text-studio-ink">
                                    Agent inbox queue
                                </h1>
                                <span
                                    title={
                                        liveStatus === 'connected'
                                            ? 'Live updates connected'
                                            : liveStatus === 'connecting'
                                              ? 'Connecting live updates…'
                                              : 'Reconnecting (fallback refresh active)'
                                    }
                                    className={`inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[10px] font-medium ${
                                        liveStatus === 'connected'
                                            ? 'border-emerald-200 bg-emerald-50 text-emerald-800'
                                            : 'border-amber-200 bg-amber-50 text-amber-800'
                                    }`}
                                >
                                    <span
                                        aria-hidden="true"
                                        className={`h-1.5 w-1.5 rounded-full ${
                                            liveStatus === 'connected' ? 'bg-emerald-600' : 'bg-amber-500'
                                        }`}
                                    />
                                    {liveStatus === 'connected'
                                        ? 'Live'
                                        : liveStatus === 'connecting'
                                          ? 'Connecting'
                                          : 'Reconnecting'}
                                </span>
                            </div>
                            <p className="mt-0.5 text-xs text-studio-ink-muted">
                                Delivery stage, replies, and safe retries across local &amp; remote agents.
                            </p>
                            <p className="mt-1 text-xs font-medium text-studio-ink-muted tabular-nums">
                                Your unread: <span className="font-semibold text-studio-ink">{myUnread}</span> · Other /
                                agent unread: <span className="font-semibold text-studio-ink">{agentUnread}</span>
                            </p>
                        </div>

                        <div className="flex flex-wrap items-center gap-2 text-xs">
                            {showSelectedAckAll && selectedIdentity ? (
                                <button
                                    type="button"
                                    onClick={() =>
                                        router.post(
                                            '/inbox/ack-all',
                                            { identity_id: selectedIdentity.id, return_to: returnTo },
                                            { preserveScroll: true },
                                        )
                                    }
                                    className="rounded-md border border-studio-border-strong bg-studio-surface px-2.5 py-1.5 font-medium text-studio-ink transition-colors duration-150 hover:border-studio-accent hover:text-studio-accent sm:py-1"
                                >
                                    Mark all @{selectedIdentity.handle} read
                                </button>
                            ) : (
                                myUnread > 0 && (
                                    <button
                                        type="button"
                                        onClick={() =>
                                            router.post(
                                                '/inbox/ack-all',
                                                { return_to: returnTo },
                                                { preserveScroll: true },
                                            )
                                        }
                                        className="rounded-md border border-studio-border-strong bg-studio-surface px-2.5 py-1.5 font-medium text-studio-ink transition-colors duration-150 hover:border-studio-accent hover:text-studio-accent sm:py-1"
                                    >
                                        Mark all mine read
                                    </button>
                                )
                            )}
                            <div className="no-scrollbar flex max-w-full flex-nowrap gap-1.5 overflow-x-auto pb-0.5 sm:flex-wrap sm:overflow-visible sm:pb-0">
                                {['', 'unread', 'claimed', 'acked', 'failed'].map((st) => (
                                    <Link
                                        key={st || 'all'}
                                        href={inboxURL({ state: st })}
                                        aria-current={stateFilter === st ? 'page' : undefined}
                                        className={`shrink-0 rounded-md px-2.5 py-1.5 font-medium capitalize transition-colors duration-150 sm:py-1 ${
                                            stateFilter === st
                                                ? 'bg-studio-accent text-[#FAFAF8]'
                                                : 'border border-studio-border bg-studio-surface text-studio-ink-muted hover:border-studio-border-strong hover:text-studio-ink'
                                        }`}
                                    >
                                        {st || 'all'}
                                    </Link>
                                ))}
                            </div>
                        </div>
                    </div>

                    <div className="no-scrollbar flex flex-nowrap gap-1.5 overflow-x-auto pb-0.5 text-xs sm:flex-wrap sm:overflow-visible sm:pb-0">
                        <Link
                            href={inboxURL({ identity_id: '' })}
                            aria-current={!identityFilter ? 'page' : undefined}
                            className={`shrink-0 rounded-md px-2.5 py-1.5 transition-colors duration-150 sm:py-1 ${
                                !identityFilter
                                    ? 'bg-studio-ink font-medium text-[#FAFAF8]'
                                    : 'border border-studio-border bg-studio-surface text-studio-ink-muted hover:border-studio-border-strong hover:text-studio-ink'
                            }`}
                        >
                            Everyone
                        </Link>
                        {sidebar.identities.map((id) => (
                            <Link
                                key={id.id}
                                href={inboxURL({ identity_id: String(id.id) })}
                                aria-current={identityFilter === String(id.id) ? 'page' : undefined}
                                className={`shrink-0 rounded-md px-2.5 py-1.5 font-mono transition-colors duration-150 sm:py-1 ${
                                    identityFilter === String(id.id)
                                        ? 'bg-studio-ink font-medium text-[#FAFAF8]'
                                        : 'border border-studio-border bg-studio-surface text-studio-ink-muted hover:border-studio-border-strong hover:text-studio-ink'
                                }`}
                            >
                                @{id.handle}
                            </Link>
                        ))}
                    </div>

                    {projects.length > 0 && (
                        <div className="no-scrollbar flex flex-nowrap items-center gap-1.5 overflow-x-auto pb-0.5 text-xs sm:flex-wrap sm:overflow-visible sm:pb-0">
                            <span className="shrink-0 text-studio-ink-subtle">Project:</span>
                            <Link
                                href={inboxURL({ project_id: '' })}
                                aria-current={!projectFilter ? 'page' : undefined}
                                className={`shrink-0 rounded-md px-2.5 py-1.5 transition-colors duration-150 sm:py-1 ${
                                    !projectFilter
                                        ? 'bg-indigo-600 font-medium text-white'
                                        : 'border border-studio-border bg-studio-surface text-studio-ink-muted hover:border-studio-border-strong hover:text-studio-ink'
                                }`}
                            >
                                All projects
                            </Link>
                            {projects.map((p) => (
                                <Link
                                    key={p.id}
                                    href={inboxURL({ project_id: String(p.id) })}
                                    aria-current={projectFilter === String(p.id) ? 'page' : undefined}
                                    className={`shrink-0 rounded-md px-2.5 py-1.5 font-mono transition-colors duration-150 sm:py-1 ${
                                        projectFilter === String(p.id)
                                            ? 'bg-indigo-600 font-medium text-white'
                                            : 'border border-studio-border bg-studio-surface text-studio-ink-muted hover:border-studio-border-strong hover:text-studio-ink'
                                    }`}
                                >
                                    {p.slug}
                                </Link>
                            ))}
                        </div>
                    )}

                    <div className="space-y-2.5 lg:hidden">
                        {items.length === 0 ? (
                            <div className="rounded-lg border border-studio-border bg-studio-surface px-4 py-8 text-center text-xs text-studio-ink-subtle">
                                {hasActiveFilters ? (
                                    <>
                                        <p>No inbox items match your current filters.</p>
                                        <Link
                                            href="/inbox"
                                            className="mt-2 inline-block font-medium text-studio-accent hover:underline"
                                        >
                                            Clear filters
                                        </Link>
                                    </>
                                ) : (
                                    'Inbox queue is clear.'
                                )}
                            </div>
                        ) : (
                            items.map((item) => {
                                const stage = normalizeDeliveryStage(item.delivery_stage, item.state);
                                const stageMeta = DELIVERY_STAGE_META[stage];
                                const ts = primaryDeliveryTimestamp(item);
                                const showCheckStatus = needsCheckStatus(item);
                                const exhausted = isRetryExhausted(item);
                                const isExpanded = expandedStatusId === item.id;
                                const isNudgeOpen = nudgeRowId === item.id;
                                const isHighlighted = highlightedItemId === item.id;
                                const canManage = canManageIdentity(item.recipient);
                                const recipientPresence =
                                    PRESENCE_META[normalizePresenceStatus(item.recipient?.status)];
                                const inCooldown =
                                    !item.can_nudge &&
                                    item.is_request &&
                                    !item.replied &&
                                    item.nudge_cooldown_until != null;

                                return (
                                    <article
                                        key={`mobile-${item.id}`}
                                        data-inbox-item-id={item.id}
                                        className={`space-y-2.5 rounded-lg border p-3.5 text-xs ${
                                            isHighlighted
                                                ? 'border-studio-accent bg-studio-accent/5 ring-1 ring-studio-accent/30'
                                                : 'border-studio-border bg-studio-surface'
                                        }`}
                                    >
                                        <div className="flex items-start justify-between gap-2">
                                            <span
                                                className="inline-flex min-w-0 items-center gap-1.5 font-mono font-semibold text-studio-accent"
                                                title={presenceTooltip(
                                                    item.recipient?.status,
                                                    item.recipient?.last_seen_at,
                                                )}
                                            >
                                                <span
                                                    aria-hidden="true"
                                                    className={`h-2 w-2 shrink-0 rounded-full ${recipientPresence.dotClass}`}
                                                />
                                                <span className="sr-only">{recipientPresence.label}</span>
                                                <span className="truncate">
                                                    @{item.recipient?.handle ?? item.recipient_identity_id}
                                                </span>
                                            </span>
                                            {ts && (
                                                <time
                                                    dateTime={ts.iso}
                                                    title={`${ts.label} at ${formatFullTimestamp(ts.iso)}`}
                                                    className="shrink-0 text-[11px] text-studio-ink-subtle tabular-nums"
                                                >
                                                    {ts.label} {formatShortTimestamp(ts.iso)}
                                                </time>
                                            )}
                                        </div>

                                        <div className="flex flex-wrap items-center gap-1.5">
                                            <span
                                                className={`rounded border px-2 py-0.5 text-[11px] font-medium capitalize ${STATE_STYLES[item.state]}`}
                                            >
                                                {item.state}
                                            </span>
                                            <span
                                                title={stageMeta.hint}
                                                className={`rounded border px-2 py-0.5 text-[11px] font-medium ${stageMeta.className}`}
                                            >
                                                {stageMeta.label}
                                            </span>
                                            {item.replied && item.reply_message_id ? (
                                                <Link
                                                    href={`/threads/${item.thread_id}?around=${item.reply_message_id}`}
                                                    className="rounded border border-emerald-200 bg-emerald-50 px-2 py-0.5 text-[11px] font-medium text-emerald-800"
                                                >
                                                    Replied ↗
                                                </Link>
                                            ) : item.is_request ? (
                                                <span className="rounded border border-amber-200 bg-amber-50 px-2 py-0.5 text-[11px] font-medium text-amber-800">
                                                    Waiting
                                                </span>
                                            ) : null}
                                            {item.nudge_count > 0 && (
                                                <span className="rounded border border-amber-200/80 bg-amber-50/70 px-1.5 py-0.5 font-mono text-[10px] font-medium text-amber-900 tabular-nums">
                                                    {item.nudge_count > 1 ? `Nudged ×${item.nudge_count}` : 'Nudged'}
                                                </span>
                                            )}
                                            {item.retry_count > 0 && (
                                                <span className="font-mono text-[10px] text-studio-ink-subtle tabular-nums">
                                                    Retry {item.retry_count}/{MAX_INBOX_RETRIES}
                                                </span>
                                            )}
                                        </div>

                                        <div className="space-y-1">
                                            <div className="flex flex-wrap items-center gap-1.5">
                                                <Link
                                                    href={`/threads/${item.thread_id}?around=${item.message_id}`}
                                                    className="text-sm font-semibold text-studio-ink transition-colors hover:text-studio-accent"
                                                >
                                                    {item.thread?.title ?? `Thread #${item.thread_id}`}
                                                </Link>
                                                {item.project && (
                                                    <span className="rounded border border-indigo-200 bg-indigo-50 px-1.5 py-0.5 font-mono text-[10px] font-medium text-indigo-800">
                                                        {item.project.slug}
                                                    </span>
                                                )}
                                            </div>
                                            <p className="line-clamp-2 text-studio-ink-muted">
                                                {stripMarkdown(item.message?.body ?? '')}
                                            </p>
                                            <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[11px] text-studio-ink-subtle">
                                                <span className="font-mono">
                                                    from @{item.message?.sender?.handle ?? 'unknown'}
                                                </span>
                                                <span>· {item.reason}</span>
                                                {item.claimed_by && (
                                                    <span className="truncate font-mono">· {item.claimed_by}</span>
                                                )}
                                            </div>
                                            {item.last_error && (
                                                <p className="[overflow-wrap:anywhere] rounded border border-rose-200 bg-rose-50/60 px-2 py-1 text-[11px] text-rose-700">
                                                    Error: {item.last_error}
                                                </p>
                                            )}
                                        </div>

                                        <div className="flex flex-wrap items-center gap-1.5 border-t border-studio-border/70 pt-2">
                                            <Link
                                                href={`/threads/${item.thread_id}?around=${item.message_id}`}
                                                className="rounded-md border border-studio-border bg-studio-bg px-2.5 py-1.5 font-medium text-studio-ink transition-colors hover:border-studio-accent hover:text-studio-accent"
                                            >
                                                Open thread
                                            </Link>
                                            {item.can_nudge && (
                                                <button
                                                    type="button"
                                                    aria-expanded={isNudgeOpen}
                                                    onClick={() => {
                                                        if (isNudgeOpen) {
                                                            setNudgeRowId(null);
                                                            setNudgeNote('');
                                                        } else {
                                                            setNudgeRowId(item.id);
                                                            setNudgeNote('');
                                                        }
                                                    }}
                                                    className="rounded-md border border-amber-300 bg-amber-50 px-2.5 py-1.5 font-semibold text-amber-900"
                                                >
                                                    {isNudgeOpen ? 'Close' : 'Nudge'}
                                                </button>
                                            )}
                                            {inCooldown && item.nudge_cooldown_until && (
                                                <span
                                                    title={`Cooldown until ${formatFullTimestamp(item.nudge_cooldown_until)}`}
                                                    className="rounded-md border border-studio-border bg-studio-subtle px-2 py-1 text-[11px] font-medium text-studio-ink-subtle"
                                                >
                                                    Cooldown
                                                </span>
                                            )}
                                            {item.can_retry && canManage && !item.replied && (
                                                <button
                                                    type="button"
                                                    disabled={retryingId === item.id}
                                                    onClick={() => retryItem(item.id)}
                                                    className="rounded-md border border-rose-300 bg-rose-50 px-2.5 py-1.5 font-semibold text-rose-800 disabled:opacity-50"
                                                >
                                                    {retryingId === item.id ? 'Retrying…' : 'Retry'}
                                                </button>
                                            )}
                                            {showCheckStatus && (
                                                <button
                                                    type="button"
                                                    aria-expanded={isExpanded}
                                                    onClick={() => setExpandedStatusId(isExpanded ? null : item.id)}
                                                    className="rounded-md border border-amber-300 bg-amber-50 px-2.5 py-1.5 font-medium text-amber-900"
                                                >
                                                    {isExpanded ? 'Hide status' : 'Check status'}
                                                </button>
                                            )}
                                            {exhausted && (
                                                <span className="text-[11px] font-medium text-rose-700">
                                                    Max retries ({MAX_INBOX_RETRIES}/{MAX_INBOX_RETRIES})
                                                </span>
                                            )}
                                            {item.state !== 'acked' && canManage && (
                                                <button
                                                    type="button"
                                                    onClick={() =>
                                                        router.post(
                                                            `/inbox/${item.id}/ack`,
                                                            { return_to: returnTo },
                                                            { preserveScroll: true },
                                                        )
                                                    }
                                                    className="ml-auto rounded-md border border-studio-border-strong bg-studio-bg px-2.5 py-1.5 font-medium text-studio-ink"
                                                >
                                                    {item.recipient_identity_id === auth.identity?.id
                                                        ? 'Mark read'
                                                        : 'Ack'}
                                                </button>
                                            )}
                                        </div>

                                        {isNudgeOpen && (
                                            <form
                                                onSubmit={(e) => submitNudge(e, item.id)}
                                                className="space-y-2 rounded-md border border-amber-200 bg-amber-50/50 p-2.5"
                                            >
                                                <input
                                                    type="text"
                                                    value={nudgeNote}
                                                    onChange={(e) => setNudgeNote(e.target.value)}
                                                    maxLength={MAX_NUDGE_NOTE_LENGTH}
                                                    autoFocus
                                                    aria-label={`Optional nudge note for @${item.recipient?.handle ?? item.recipient_identity_id}`}
                                                    placeholder="Optional follow-up note (up to 500 chars)…"
                                                    className="w-full rounded border border-studio-border-strong bg-white px-2.5 py-1.5 text-xs text-studio-ink placeholder:text-studio-ink-subtle focus:border-studio-accent"
                                                />
                                                <div className="flex justify-end gap-2">
                                                    <button
                                                        type="button"
                                                        onClick={() => {
                                                            setNudgeRowId(null);
                                                            setNudgeNote('');
                                                        }}
                                                        className="rounded border border-studio-border bg-white px-2.5 py-1.5 font-medium text-studio-ink-muted"
                                                    >
                                                        Cancel
                                                    </button>
                                                    <button
                                                        type="submit"
                                                        disabled={nudgingId === item.id}
                                                        className="rounded bg-amber-600 px-3 py-1.5 font-semibold text-white disabled:opacity-50"
                                                    >
                                                        {nudgingId === item.id ? 'Sending…' : 'Send nudge'}
                                                    </button>
                                                </div>
                                            </form>
                                        )}

                                        {isExpanded && (
                                            <div className="space-y-1.5 rounded-md border border-amber-200 bg-amber-50/50 p-2.5">
                                                <p className="font-medium text-amber-950">{stageMeta.hint}</p>
                                                <dl className="grid grid-cols-2 gap-x-3 gap-y-1 text-[11px] text-studio-ink-muted tabular-nums">
                                                    <div>
                                                        <dt className="inline font-medium text-studio-ink">Stage: </dt>
                                                        <dd className="inline font-mono">{stage}</dd>
                                                    </div>
                                                    <div>
                                                        <dt className="inline font-medium text-studio-ink">
                                                            Retries:{' '}
                                                        </dt>
                                                        <dd className="inline font-mono">
                                                            {item.retry_count}/{MAX_INBOX_RETRIES}
                                                        </dd>
                                                    </div>
                                                    {item.claimed_at && (
                                                        <div className="col-span-2">
                                                            <dt className="inline font-medium text-studio-ink">
                                                                Claimed:{' '}
                                                            </dt>
                                                            <dd className="inline">
                                                                {formatFullTimestamp(item.claimed_at)}
                                                            </dd>
                                                        </div>
                                                    )}
                                                    {item.dispatched_at && (
                                                        <div className="col-span-2">
                                                            <dt className="inline font-medium text-studio-ink">
                                                                Dispatched:{' '}
                                                            </dt>
                                                            <dd className="inline">
                                                                {formatFullTimestamp(item.dispatched_at)}
                                                            </dd>
                                                        </div>
                                                    )}
                                                    {item.lease_expires_at && (
                                                        <div className="col-span-2">
                                                            <dt className="inline font-medium text-studio-ink">
                                                                Lease expires:{' '}
                                                            </dt>
                                                            <dd className="inline">
                                                                {formatFullTimestamp(item.lease_expires_at)}
                                                            </dd>
                                                        </div>
                                                    )}
                                                    {item.acked_at && (
                                                        <div className="col-span-2">
                                                            <dt className="inline font-medium text-studio-ink">
                                                                Acked:{' '}
                                                            </dt>
                                                            <dd className="inline">
                                                                {formatFullTimestamp(item.acked_at)}
                                                            </dd>
                                                        </div>
                                                    )}
                                                </dl>
                                            </div>
                                        )}
                                    </article>
                                );
                            })
                        )}
                    </div>

                    <div className="hidden lg:block">
                        <TableScroll label="Inbox queue">
                            <table className="w-full min-w-[46rem] text-left text-xs">
                                <thead className="border-b border-studio-border bg-studio-subtle text-studio-ink-muted">
                                    <tr>
                                        <th className="px-4 py-2.5 font-semibold">Recipient</th>
                                        <th className="px-4 py-2.5 font-semibold">State &amp; delivery</th>
                                        <th className="px-4 py-2.5 font-semibold">Thread &amp; message</th>
                                        <th className="px-4 py-2.5 font-semibold">Sender</th>
                                        <th className="px-4 py-2.5 font-semibold">Reason &amp; timing</th>
                                        <th className="px-4 py-2.5 text-right font-semibold">Action</th>
                                    </tr>
                                </thead>
                                <tbody className="divide-y divide-studio-border">
                                    {items.length === 0 ? (
                                        <tr>
                                            <td colSpan={6} className="px-4 py-8 text-center text-studio-ink-subtle">
                                                {hasActiveFilters ? (
                                                    <>
                                                        <p>No inbox items match your current filters.</p>
                                                        <Link
                                                            href="/inbox"
                                                            className="mt-2 inline-block font-medium text-studio-accent hover:underline"
                                                        >
                                                            Clear filters
                                                        </Link>
                                                    </>
                                                ) : (
                                                    'Inbox queue is clear.'
                                                )}
                                            </td>
                                        </tr>
                                    ) : (
                                        items.map((item) => {
                                            const stage = normalizeDeliveryStage(item.delivery_stage, item.state);
                                            const stageMeta = DELIVERY_STAGE_META[stage];
                                            const ts = primaryDeliveryTimestamp(item);
                                            const showCheckStatus = needsCheckStatus(item);
                                            const exhausted = isRetryExhausted(item);
                                            const isExpanded = expandedStatusId === item.id;
                                            const isNudgeOpen = nudgeRowId === item.id;
                                            const isHighlighted = highlightedItemId === item.id;
                                            const canManage = canManageIdentity(item.recipient);
                                            const recipientPresence =
                                                PRESENCE_META[normalizePresenceStatus(item.recipient?.status)];
                                            const inCooldown =
                                                !item.can_nudge &&
                                                item.is_request &&
                                                !item.replied &&
                                                item.nudge_cooldown_until != null;

                                            return (
                                                <Fragment key={item.id}>
                                                    <tr
                                                        id={`inbox-item-${item.id}`}
                                                        data-inbox-item-id={item.id}
                                                        className={`transition-colors duration-150 ${
                                                            isHighlighted
                                                                ? 'bg-studio-accent/5 ring-1 ring-inset ring-studio-accent/30'
                                                                : 'hover:bg-studio-bg'
                                                        }`}
                                                    >
                                                        <td className="px-4 py-3 font-mono font-medium text-studio-accent">
                                                            <span
                                                                className="inline-flex items-center gap-1.5"
                                                                title={presenceTooltip(
                                                                    item.recipient?.status,
                                                                    item.recipient?.last_seen_at,
                                                                )}
                                                            >
                                                                <span
                                                                    aria-hidden="true"
                                                                    className={`h-2 w-2 shrink-0 rounded-full ${recipientPresence.dotClass}`}
                                                                />
                                                                <span className="sr-only">
                                                                    {recipientPresence.label}
                                                                </span>
                                                                @{item.recipient?.handle ?? item.recipient_identity_id}
                                                            </span>
                                                        </td>
                                                        <td className="px-4 py-3">
                                                            <div className="flex flex-wrap items-center gap-1.5">
                                                                <span
                                                                    className={`rounded border px-2 py-0.5 font-medium capitalize ${STATE_STYLES[item.state]}`}
                                                                >
                                                                    {item.state}
                                                                </span>
                                                                <span
                                                                    title={stageMeta.hint}
                                                                    className={`rounded border px-2 py-0.5 font-medium ${stageMeta.className}`}
                                                                >
                                                                    {stageMeta.label}
                                                                </span>
                                                                {item.replied && item.reply_message_id ? (
                                                                    <Link
                                                                        href={`/threads/${item.thread_id}?around=${item.reply_message_id}`}
                                                                        title={
                                                                            item.replied_at
                                                                                ? `Replied at ${formatFullTimestamp(item.replied_at)}`
                                                                                : 'Open reply in thread'
                                                                        }
                                                                        className="rounded border border-emerald-200 bg-emerald-50 px-2 py-0.5 font-medium text-emerald-800 transition-colors hover:bg-emerald-100"
                                                                    >
                                                                        Replied ↗
                                                                    </Link>
                                                                ) : item.is_request ? (
                                                                    <span
                                                                        title="Waiting for a reply (acknowledgement alone does not fulfill a request)"
                                                                        className="rounded border border-amber-200 bg-amber-50 px-2 py-0.5 font-medium text-amber-800"
                                                                    >
                                                                        Waiting
                                                                    </span>
                                                                ) : null}
                                                                {item.nudge_count > 0 && (
                                                                    <span
                                                                        title={
                                                                            item.last_nudged_at
                                                                                ? `Last nudged at ${formatFullTimestamp(item.last_nudged_at)}`
                                                                                : 'Previously nudged'
                                                                        }
                                                                        className="rounded border border-amber-200/80 bg-amber-50/70 px-1.5 py-0.5 font-mono text-[10px] font-medium text-amber-900 tabular-nums"
                                                                    >
                                                                        {item.nudge_count > 1
                                                                            ? `Nudged ×${item.nudge_count}`
                                                                            : 'Nudged'}
                                                                    </span>
                                                                )}
                                                            </div>
                                                            {item.retry_count > 0 && (
                                                                <div className="mt-1 font-mono text-[11px] text-studio-ink-subtle tabular-nums">
                                                                    Retry {item.retry_count}/{MAX_INBOX_RETRIES}
                                                                </div>
                                                            )}
                                                        </td>
                                                        <td className="max-w-md px-4 py-3">
                                                            <div className="flex flex-wrap items-center gap-1.5">
                                                                <Link
                                                                    href={`/threads/${item.thread_id}`}
                                                                    className="font-semibold text-studio-ink transition-colors duration-150 hover:text-studio-accent"
                                                                >
                                                                    {item.thread?.title ?? `Thread #${item.thread_id}`}
                                                                </Link>
                                                                {item.project && (
                                                                    <span className="rounded border border-indigo-200 bg-indigo-50 px-1.5 py-0.5 font-mono text-[10px] font-medium text-indigo-800">
                                                                        {item.project.slug}
                                                                    </span>
                                                                )}
                                                            </div>
                                                            <p className="mt-0.5 line-clamp-2 text-studio-ink-muted">
                                                                {stripMarkdown(item.message?.body ?? '')}
                                                            </p>
                                                            {item.last_error && (
                                                                <p className="mt-1 [overflow-wrap:anywhere] text-[11px] text-rose-700">
                                                                    Error: {item.last_error}
                                                                </p>
                                                            )}
                                                        </td>
                                                        <td className="px-4 py-3 font-mono text-studio-ink-muted">
                                                            @{item.message?.sender?.handle ?? 'unknown'}
                                                        </td>
                                                        <td className="px-4 py-3 text-studio-ink-muted">
                                                            <div>{item.reason}</div>
                                                            {item.claimed_by && (
                                                                <div className="font-mono text-[11px] text-studio-ink-subtle">
                                                                    {item.claimed_by}
                                                                </div>
                                                            )}
                                                            {ts && (
                                                                <time
                                                                    dateTime={ts.iso}
                                                                    title={`${ts.label} at ${formatFullTimestamp(ts.iso)}`}
                                                                    className="mt-0.5 block text-[11px] text-studio-ink-subtle tabular-nums"
                                                                >
                                                                    {ts.label} {formatShortTimestamp(ts.iso)}
                                                                </time>
                                                            )}
                                                        </td>
                                                        <td className="px-4 py-3 text-right">
                                                            <div className="flex flex-wrap items-center justify-end gap-1.5">
                                                                {item.can_nudge && (
                                                                    <button
                                                                        type="button"
                                                                        aria-expanded={isNudgeOpen}
                                                                        aria-controls={`inbox-nudge-${item.id}`}
                                                                        onClick={() => {
                                                                            if (isNudgeOpen) {
                                                                                setNudgeRowId(null);
                                                                                setNudgeNote('');
                                                                            } else {
                                                                                setNudgeRowId(item.id);
                                                                                setNudgeNote('');
                                                                            }
                                                                        }}
                                                                        className="rounded border border-amber-300 bg-amber-50 px-2.5 py-1.5 font-semibold text-amber-900 transition-colors duration-150 hover:bg-amber-100 sm:py-1"
                                                                    >
                                                                        {isNudgeOpen ? 'Close' : 'Nudge'}
                                                                    </button>
                                                                )}
                                                                {inCooldown && item.nudge_cooldown_until && (
                                                                    <span
                                                                        title={`Cooldown until ${formatFullTimestamp(item.nudge_cooldown_until)}`}
                                                                        className="rounded border border-studio-border bg-studio-subtle px-2 py-1 text-[11px] font-medium text-studio-ink-subtle"
                                                                    >
                                                                        Cooldown
                                                                    </span>
                                                                )}
                                                                {item.can_retry && canManage && !item.replied && (
                                                                    <button
                                                                        type="button"
                                                                        disabled={retryingId === item.id}
                                                                        onClick={() => retryItem(item.id)}
                                                                        className="rounded border border-rose-300 bg-rose-50 px-2.5 py-1.5 font-semibold text-rose-800 transition-colors duration-150 hover:bg-rose-100 disabled:opacity-50 sm:py-1"
                                                                    >
                                                                        {retryingId === item.id ? 'Retrying…' : 'Retry'}
                                                                    </button>
                                                                )}
                                                                {showCheckStatus && (
                                                                    <button
                                                                        type="button"
                                                                        aria-expanded={isExpanded}
                                                                        aria-controls={`inbox-status-${item.id}`}
                                                                        onClick={() =>
                                                                            setExpandedStatusId(
                                                                                isExpanded ? null : item.id,
                                                                            )
                                                                        }
                                                                        className="rounded border border-amber-300 bg-amber-50 px-2.5 py-1.5 font-medium text-amber-900 transition-colors duration-150 hover:bg-amber-100 sm:py-1"
                                                                    >
                                                                        {isExpanded ? 'Hide status' : 'Check status'}
                                                                    </button>
                                                                )}
                                                                {exhausted && (
                                                                    <span className="text-[11px] font-medium text-rose-700">
                                                                        Max retries ({MAX_INBOX_RETRIES}/
                                                                        {MAX_INBOX_RETRIES})
                                                                    </span>
                                                                )}
                                                                {item.state !== 'acked' && canManage ? (
                                                                    <button
                                                                        type="button"
                                                                        onClick={() =>
                                                                            router.post(
                                                                                `/inbox/${item.id}/ack`,
                                                                                { return_to: returnTo },
                                                                                { preserveScroll: true },
                                                                            )
                                                                        }
                                                                        className="rounded border border-studio-border-strong bg-studio-bg px-2.5 py-1.5 font-medium text-studio-ink transition-colors duration-150 hover:border-studio-accent hover:text-studio-accent sm:py-1"
                                                                    >
                                                                        {item.recipient_identity_id ===
                                                                        auth.identity?.id
                                                                            ? 'Mark read'
                                                                            : 'Ack'}
                                                                    </button>
                                                                ) : item.state === 'acked' ? (
                                                                    <span className="text-studio-ink-subtle">
                                                                        Acked
                                                                    </span>
                                                                ) : !showCheckStatus &&
                                                                  !exhausted &&
                                                                  !item.can_nudge &&
                                                                  !inCooldown ? (
                                                                    <span className="text-studio-ink-subtle">—</span>
                                                                ) : null}
                                                            </div>
                                                        </td>
                                                    </tr>
                                                    {isNudgeOpen && (
                                                        <tr id={`inbox-nudge-${item.id}`} className="bg-amber-50/40">
                                                            <td
                                                                colSpan={6}
                                                                className="px-4 py-2.5 text-xs text-studio-ink"
                                                            >
                                                                <form
                                                                    onSubmit={(e) => submitNudge(e, item.id)}
                                                                    className="flex flex-wrap items-center gap-2"
                                                                >
                                                                    <span className="font-medium text-amber-950">
                                                                        Nudge @
                                                                        {item.recipient?.handle ??
                                                                            item.recipient_identity_id}
                                                                        :
                                                                    </span>
                                                                    <input
                                                                        type="text"
                                                                        value={nudgeNote}
                                                                        onChange={(e) => setNudgeNote(e.target.value)}
                                                                        onKeyDown={(e) => {
                                                                            if (e.key === 'Escape') {
                                                                                setNudgeRowId(null);
                                                                                setNudgeNote('');
                                                                            }
                                                                        }}
                                                                        maxLength={MAX_NUDGE_NOTE_LENGTH}
                                                                        autoFocus
                                                                        aria-label={`Optional nudge note for @${item.recipient?.handle ?? item.recipient_identity_id}`}
                                                                        placeholder="Optional follow-up note (up to 500 chars)…"
                                                                        className="min-w-0 w-full rounded border border-studio-border-strong bg-white px-2.5 py-1 text-xs text-studio-ink placeholder:text-studio-ink-subtle focus:border-studio-accent sm:min-w-[14rem] sm:flex-1"
                                                                    />
                                                                    <button
                                                                        type="submit"
                                                                        disabled={nudgingId === item.id}
                                                                        className="rounded bg-amber-600 px-2.5 py-1 font-semibold text-white transition-colors hover:bg-amber-700 disabled:opacity-50"
                                                                    >
                                                                        {nudgingId === item.id
                                                                            ? 'Sending…'
                                                                            : 'Send nudge'}
                                                                    </button>
                                                                    <button
                                                                        type="button"
                                                                        onClick={() => {
                                                                            setNudgeRowId(null);
                                                                            setNudgeNote('');
                                                                        }}
                                                                        className="rounded border border-studio-border bg-white px-2 py-1 font-medium text-studio-ink-muted hover:bg-studio-subtle"
                                                                    >
                                                                        Cancel
                                                                    </button>
                                                                </form>
                                                            </td>
                                                        </tr>
                                                    )}
                                                    {isExpanded && (
                                                        <tr id={`inbox-status-${item.id}`} className="bg-amber-50/40">
                                                            <td
                                                                colSpan={6}
                                                                className="px-4 py-3 text-xs text-studio-ink"
                                                            >
                                                                <div className="flex flex-wrap items-start justify-between gap-3">
                                                                    <div className="space-y-1">
                                                                        <p className="font-medium text-amber-950">
                                                                            {stageMeta.hint}
                                                                        </p>
                                                                        <dl className="flex flex-wrap gap-x-4 gap-y-1 text-[11px] text-studio-ink-muted tabular-nums">
                                                                            <div>
                                                                                <dt className="inline font-medium text-studio-ink">
                                                                                    Stage:{' '}
                                                                                </dt>
                                                                                <dd className="inline font-mono">
                                                                                    {stage}
                                                                                </dd>
                                                                            </div>
                                                                            <div>
                                                                                <dt className="inline font-medium text-studio-ink">
                                                                                    Retries:{' '}
                                                                                </dt>
                                                                                <dd className="inline font-mono">
                                                                                    {item.retry_count}/
                                                                                    {MAX_INBOX_RETRIES}
                                                                                </dd>
                                                                            </div>
                                                                            {item.claimed_by && (
                                                                                <div>
                                                                                    <dt className="inline font-medium text-studio-ink">
                                                                                        Worker:{' '}
                                                                                    </dt>
                                                                                    <dd className="inline font-mono">
                                                                                        {item.claimed_by}
                                                                                    </dd>
                                                                                </div>
                                                                            )}
                                                                            {item.claimed_at && (
                                                                                <div>
                                                                                    <dt className="inline font-medium text-studio-ink">
                                                                                        Claimed:{' '}
                                                                                    </dt>
                                                                                    <dd className="inline">
                                                                                        {formatFullTimestamp(
                                                                                            item.claimed_at,
                                                                                        )}
                                                                                    </dd>
                                                                                </div>
                                                                            )}
                                                                            {item.dispatched_at && (
                                                                                <div>
                                                                                    <dt className="inline font-medium text-studio-ink">
                                                                                        Dispatched:{' '}
                                                                                    </dt>
                                                                                    <dd className="inline">
                                                                                        {formatFullTimestamp(
                                                                                            item.dispatched_at,
                                                                                        )}
                                                                                    </dd>
                                                                                </div>
                                                                            )}
                                                                            {item.lease_expires_at && (
                                                                                <div>
                                                                                    <dt className="inline font-medium text-studio-ink">
                                                                                        Lease expires:{' '}
                                                                                    </dt>
                                                                                    <dd className="inline">
                                                                                        {formatFullTimestamp(
                                                                                            item.lease_expires_at,
                                                                                        )}
                                                                                    </dd>
                                                                                </div>
                                                                            )}
                                                                            {item.acked_at && (
                                                                                <div>
                                                                                    <dt className="inline font-medium text-studio-ink">
                                                                                        Acked:{' '}
                                                                                    </dt>
                                                                                    <dd className="inline">
                                                                                        {formatFullTimestamp(
                                                                                            item.acked_at,
                                                                                        )}
                                                                                    </dd>
                                                                                </div>
                                                                            )}
                                                                        </dl>
                                                                        {item.last_error && (
                                                                            <p className="[overflow-wrap:anywhere] text-[11px] text-rose-700">
                                                                                Last error: {item.last_error}
                                                                            </p>
                                                                        )}
                                                                    </div>
                                                                    <Link
                                                                        href={`/threads/${item.thread_id}#message-${item.message_id}`}
                                                                        className="shrink-0 rounded border border-studio-border-strong bg-studio-surface px-2.5 py-1 text-[11px] font-medium text-studio-ink transition-colors hover:border-studio-accent hover:text-studio-accent"
                                                                    >
                                                                        Inspect thread →
                                                                    </Link>
                                                                </div>
                                                            </td>
                                                        </tr>
                                                    )}
                                                </Fragment>
                                            );
                                        })
                                    )}
                                </tbody>
                            </table>
                        </TableScroll>
                    </div>
                </div>
            </BoardLayout>
        </>
    );
}
