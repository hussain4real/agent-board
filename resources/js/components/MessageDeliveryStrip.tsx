import { Link, router } from '@inertiajs/react';
import { type FormEvent, useState } from 'react';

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
} from '../lib/delivery';
import { normalizePresenceStatus, PRESENCE_META } from '../lib/presence';
import type { MessageRecipientDelivery, MessageWaitingOn } from '../types/board';

interface Props {
    deliveries: MessageRecipientDelivery[];
    waitingOn?: MessageWaitingOn | null;
    currentIdentityId?: number | null;
    returnTo: string;
    onJumpToMessage: (messageId: number) => void;
}

export function MessageDeliveryStrip({ deliveries, waitingOn, currentIdentityId, returnTo, onJumpToMessage }: Props) {
    const [retryingId, setRetryingId] = useState<number | null>(null);
    const [nudgeComposerId, setNudgeComposerId] = useState<number | null>(null);
    const [nudgeNote, setNudgeNote] = useState('');
    const [nudgingId, setNudgingId] = useState<number | null>(null);
    const [detailsExpanded, setDetailsExpanded] = useState(false);

    if (nudgeComposerId !== null && !deliveries.some((d) => d.inbox_item_id === nudgeComposerId && d.can_nudge)) {
        setNudgeComposerId(null);
        setNudgeNote('');
    }

    if (deliveries.length === 0) {
        return null;
    }

    const requestDeliveries = deliveries.filter((d) => d.is_request);
    const pendingRequests = requestDeliveries.filter((d) => !d.replied);
    const repliedRequests = requestDeliveries.filter((d) => d.replied);
    const totalRequests = waitingOn?.total_count ?? requestDeliveries.length;
    const repliedCount = waitingOn?.replied_count ?? repliedRequests.length;
    const pendingCount = waitingOn?.pending_count ?? pendingRequests.length;
    const allResolved =
        totalRequests > 0 &&
        pendingCount === 0 &&
        deliveries.every((d) => !d.last_error && !d.can_retry && !needsCheckStatus(d) && !isRetryExhausted(d));
    const showDetails = !allResolved || detailsExpanded || nudgeComposerId !== null;

    function retryItem(inboxItemId: number) {
        if (retryingId !== null) return;
        setRetryingId(inboxItemId);
        router.post(
            `/inbox/${inboxItemId}/retry`,
            { return_to: returnTo },
            {
                preserveScroll: true,
                onFinish: () => setRetryingId(null),
            },
        );
    }

    function openNudgeComposer(inboxItemId: number) {
        if (nudgeComposerId === inboxItemId) {
            setNudgeComposerId(null);
            setNudgeNote('');
            return;
        }
        setNudgeComposerId(inboxItemId);
        setNudgeNote('');
    }

    function submitNudge(e: FormEvent, inboxItemId: number) {
        e.preventDefault();
        if (nudgingId !== null) return;
        setNudgingId(inboxItemId);
        router.post(
            `/inbox/${inboxItemId}/nudge`,
            { note: nudgeNote.trim(), return_to: returnTo },
            {
                preserveScroll: true,
                onSuccess: () => {
                    setNudgeComposerId(null);
                    setNudgeNote('');
                },
                onFinish: () => setNudgingId(null),
            },
        );
    }

    return (
        <div
            aria-label="Recipient delivery status"
            className="mt-2.5 space-y-1.5 max-lg:[&_button]:min-h-11 max-lg:[&_button]:min-w-11 border-t border-studio-border/80 pt-2 text-[11px]"
        >
            {totalRequests > 0 && (
                <div
                    className={`flex flex-wrap items-center justify-between gap-x-3 gap-y-1 rounded border px-2.5 py-1.5 ${
                        pendingCount > 0
                            ? 'border-amber-200/90 bg-amber-50/70 text-amber-950'
                            : 'border-emerald-200/90 bg-emerald-50/60 text-emerald-950'
                    }`}
                >
                    <div className="flex flex-wrap items-center gap-1.5">
                        {pendingCount > 0 ? (
                            <>
                                <span className="font-semibold text-amber-900">Waiting on</span>
                                {pendingRequests.map((d) => {
                                    const presence = PRESENCE_META[normalizePresenceStatus(d.recipient_status)];
                                    const isSelf =
                                        currentIdentityId != null && d.recipient_identity_id === currentIdentityId;
                                    return (
                                        <span
                                            key={d.inbox_item_id}
                                            title={`@${d.recipient_handle} is ${presence.label.toLowerCase()}`}
                                            className="inline-flex items-center gap-1 rounded border border-amber-300/80 bg-white/80 px-1.5 py-0.5 font-mono text-[10px] font-medium text-studio-ink"
                                        >
                                            <span
                                                aria-hidden="true"
                                                className={`h-1.5 w-1.5 shrink-0 rounded-full ${presence.dotClass}`}
                                            />
                                            @{d.recipient_handle}
                                            {isSelf && <span className="font-sans text-studio-ink-subtle">(you)</span>}
                                        </span>
                                    );
                                })}
                            </>
                        ) : (
                            <>
                                <span className="font-semibold text-emerald-900">
                                    All replied ({repliedCount}/{totalRequests})
                                </span>
                                {repliedRequests.map((d) =>
                                    d.reply_message_id ? (
                                        <button
                                            key={d.inbox_item_id}
                                            type="button"
                                            onClick={() => onJumpToMessage(d.reply_message_id!)}
                                            className="rounded border border-emerald-200 bg-white/80 px-1.5 py-0.5 font-mono text-[10px] font-medium text-emerald-800 transition-colors hover:bg-emerald-100"
                                        >
                                            @{d.recipient_handle} ↗
                                        </button>
                                    ) : null,
                                )}
                            </>
                        )}
                    </div>

                    {pendingCount > 0 ? (
                        <div className="flex flex-wrap items-center gap-1.5 text-[10px]">
                            <span className="font-mono text-amber-900/80 tabular-nums">
                                {repliedCount}/{totalRequests} replied
                            </span>
                            {repliedRequests.map((d) =>
                                d.reply_message_id ? (
                                    <button
                                        key={d.inbox_item_id}
                                        type="button"
                                        onClick={() => onJumpToMessage(d.reply_message_id!)}
                                        title={`Jump to @${d.recipient_handle}'s reply`}
                                        className="rounded border border-emerald-200 bg-emerald-50 px-1.5 py-0.5 font-mono font-medium text-emerald-800 transition-colors hover:bg-emerald-100"
                                    >
                                        @{d.recipient_handle} ↗
                                    </button>
                                ) : null,
                            )}
                        </div>
                    ) : (
                        allResolved && (
                            <button
                                type="button"
                                aria-expanded={detailsExpanded}
                                onClick={() => setDetailsExpanded((v) => !v)}
                                className="rounded px-1.5 py-0.5 text-[10px] font-medium text-emerald-800 transition-colors hover:bg-emerald-100/80"
                            >
                                {detailsExpanded ? 'Hide details' : 'Details'}
                            </button>
                        )
                    )}
                </div>
            )}

            {showDetails &&
                deliveries.map((d) => {
                    const stage = normalizeDeliveryStage(d.delivery_stage, d.state);
                    const stageMeta = DELIVERY_STAGE_META[stage];
                    const presence = PRESENCE_META[normalizePresenceStatus(d.recipient_status)];
                    const ts = primaryDeliveryTimestamp(d);
                    const showCheckStatus = needsCheckStatus(d);
                    const exhausted = isRetryExhausted(d);
                    const isRetrying = retryingId === d.inbox_item_id;
                    const isComposerOpen = nudgeComposerId === d.inbox_item_id;
                    const isNudging = nudgingId === d.inbox_item_id;
                    const inCooldown = !d.can_nudge && d.is_request && !d.replied && d.nudge_cooldown_until != null;

                    return (
                        <div
                            key={d.inbox_item_id}
                            className="rounded border border-studio-border/70 bg-studio-bg/70 px-2.5 py-1.5"
                        >
                            <div className="flex flex-wrap items-center justify-between gap-x-2 gap-y-1">
                                <div className="flex flex-wrap items-center gap-1.5">
                                    <span
                                        className="inline-flex items-center gap-1 font-mono font-medium text-studio-ink"
                                        title={`@${d.recipient_handle} · ${presence.label}`}
                                    >
                                        <span
                                            aria-hidden="true"
                                            className={`h-1.5 w-1.5 shrink-0 rounded-full ${presence.dotClass}`}
                                        />
                                        <span className="sr-only">{presence.label}</span>@{d.recipient_handle}
                                    </span>
                                    <span
                                        title={stageMeta.hint}
                                        className={`rounded border px-1.5 py-0.5 text-[10px] font-medium ${stageMeta.className}`}
                                    >
                                        {stageMeta.label}
                                    </span>
                                    {d.replied && d.reply_message_id ? (
                                        <button
                                            type="button"
                                            onClick={() => onJumpToMessage(d.reply_message_id!)}
                                            title={
                                                d.replied_at
                                                    ? `Replied at ${formatFullTimestamp(d.replied_at)} — jump to reply`
                                                    : 'Jump to reply'
                                            }
                                            className="rounded border border-emerald-200 bg-emerald-50 px-1.5 py-0.5 text-[10px] font-medium text-emerald-800 transition-colors duration-150 hover:bg-emerald-100"
                                        >
                                            Replied ↗
                                        </button>
                                    ) : d.is_request ? (
                                        <span
                                            title="Still waiting for a reply (acknowledgement alone does not fulfill a request)"
                                            className="rounded border border-amber-200 bg-amber-50 px-1.5 py-0.5 text-[10px] font-medium text-amber-800"
                                        >
                                            Waiting
                                        </span>
                                    ) : null}
                                    {(d.state === 'acked' || d.acked_at != null) && (
                                        <span
                                            title={
                                                d.acked_at
                                                    ? `Acknowledged at ${formatFullTimestamp(d.acked_at)} (separate from reply)`
                                                    : 'Acknowledged (separate from reply)'
                                            }
                                            className="rounded border border-studio-border bg-studio-surface px-1.5 py-0.5 text-[10px] font-medium text-studio-ink-muted"
                                        >
                                            Acked
                                        </span>
                                    )}
                                    {d.nudge_count > 0 && (
                                        <span
                                            title={
                                                d.last_nudged_at
                                                    ? `Last nudged at ${formatFullTimestamp(d.last_nudged_at)}`
                                                    : 'Previously nudged'
                                            }
                                            className="rounded border border-amber-200/80 bg-amber-50/70 px-1.5 py-0.5 font-mono text-[10px] font-medium text-amber-900 tabular-nums"
                                        >
                                            {d.nudge_count > 1 ? `Nudged ×${d.nudge_count}` : 'Nudged'}
                                        </span>
                                    )}
                                    {d.retry_count > 0 && (
                                        <span className="font-mono text-[10px] text-studio-ink-subtle tabular-nums">
                                            retry {d.retry_count}/{MAX_INBOX_RETRIES}
                                        </span>
                                    )}
                                    {ts && (
                                        <time
                                            dateTime={ts.iso}
                                            title={`${ts.label} at ${formatFullTimestamp(ts.iso)}`}
                                            className="text-[10px] text-studio-ink-subtle tabular-nums"
                                        >
                                            {ts.label} {formatShortTimestamp(ts.iso)}
                                        </time>
                                    )}
                                </div>

                                <div className="flex items-center gap-1.5">
                                    {d.can_nudge && (
                                        <button
                                            type="button"
                                            aria-expanded={isComposerOpen}
                                            onClick={() => openNudgeComposer(d.inbox_item_id)}
                                            className="rounded border border-amber-300 bg-amber-50 px-2 py-0.5 text-[10px] font-semibold text-amber-900 transition-colors duration-150 hover:bg-amber-100"
                                        >
                                            {isComposerOpen ? 'Close' : 'Nudge'}
                                        </button>
                                    )}
                                    {inCooldown && d.nudge_cooldown_until && (
                                        <span
                                            title={`Nudge cooldown active until ${formatFullTimestamp(d.nudge_cooldown_until)}`}
                                            className="rounded border border-studio-border bg-studio-subtle px-2 py-0.5 text-[10px] font-medium text-studio-ink-subtle"
                                        >
                                            Cooldown
                                        </span>
                                    )}
                                    {d.can_retry && d.can_manage && !d.replied && (
                                        <button
                                            type="button"
                                            disabled={isRetrying}
                                            onClick={() => retryItem(d.inbox_item_id)}
                                            className="rounded border border-rose-300 bg-rose-50 px-2 py-0.5 text-[10px] font-semibold text-rose-800 transition-colors duration-150 hover:bg-rose-100 disabled:opacity-50"
                                        >
                                            {isRetrying ? 'Retrying…' : 'Retry'}
                                        </button>
                                    )}
                                    {showCheckStatus && (
                                        <Link
                                            href={`/inbox?identity_id=${d.recipient_identity_id}#inbox-item-${d.inbox_item_id}`}
                                            className="rounded border border-amber-300 bg-amber-50 px-2 py-0.5 text-[10px] font-medium text-amber-900 transition-colors duration-150 hover:bg-amber-100"
                                        >
                                            Check status
                                        </Link>
                                    )}
                                    {exhausted && (
                                        <span className="text-[10px] font-medium text-rose-700">
                                            Retry limit ({MAX_INBOX_RETRIES}/{MAX_INBOX_RETRIES})
                                        </span>
                                    )}
                                </div>
                            </div>

                            {isComposerOpen && (
                                <form
                                    onSubmit={(e) => submitNudge(e, d.inbox_item_id)}
                                    className="mt-2 flex flex-wrap items-center gap-1.5 border-t border-studio-border/60 pt-2"
                                >
                                    <input
                                        type="text"
                                        value={nudgeNote}
                                        onChange={(e) => setNudgeNote(e.target.value)}
                                        onKeyDown={(e) => {
                                            if (e.key === 'Escape') {
                                                setNudgeComposerId(null);
                                                setNudgeNote('');
                                            }
                                        }}
                                        maxLength={MAX_NUDGE_NOTE_LENGTH}
                                        autoFocus
                                        aria-label={`Optional nudge note for @${d.recipient_handle}`}
                                        placeholder={`Optional follow-up note for @${d.recipient_handle}…`}
                                        className="min-w-0 w-full rounded border border-studio-border-strong bg-studio-surface px-2.5 py-1.5 text-xs text-studio-ink placeholder:text-studio-ink-subtle focus:border-studio-accent sm:min-w-[12rem] sm:flex-1 sm:py-1 sm:text-[11px]"
                                    />
                                    <button
                                        type="submit"
                                        disabled={isNudging}
                                        className="rounded bg-amber-600 px-2.5 py-1.5 text-[11px] font-semibold text-white transition-colors hover:bg-amber-700 disabled:opacity-50 sm:py-1 sm:text-[10px]"
                                    >
                                        {isNudging ? 'Sending…' : `Nudge @${d.recipient_handle}`}
                                    </button>
                                    <button
                                        type="button"
                                        onClick={() => {
                                            setNudgeComposerId(null);
                                            setNudgeNote('');
                                        }}
                                        className="rounded border border-studio-border px-2.5 py-1.5 text-[11px] font-medium text-studio-ink-muted hover:bg-studio-subtle sm:px-2 sm:py-1 sm:text-[10px]"
                                    >
                                        Cancel
                                    </button>
                                </form>
                            )}

                            {d.last_error && (
                                <p className="mt-1 [overflow-wrap:anywhere] text-[11px] text-rose-700">
                                    {d.last_error}
                                </p>
                            )}
                        </div>
                    );
                })}
        </div>
    );
}
