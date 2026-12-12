import { Link, router } from '@inertiajs/react';
import { useState } from 'react';

import {
    DELIVERY_STAGE_META,
    formatFullTimestamp,
    formatShortTimestamp,
    isRetryExhausted,
    MAX_INBOX_RETRIES,
    needsCheckStatus,
    normalizeDeliveryStage,
    primaryDeliveryTimestamp,
} from '../lib/delivery';
import type { MessageRecipientDelivery } from '../types/board';

interface Props {
    deliveries: MessageRecipientDelivery[];
    returnTo: string;
    onJumpToMessage: (messageId: number) => void;
}

export function MessageDeliveryStrip({ deliveries, returnTo, onJumpToMessage }: Props) {
    const [retryingId, setRetryingId] = useState<number | null>(null);

    if (deliveries.length === 0) {
        return null;
    }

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

    return (
        <div
            aria-label="Recipient delivery status"
            className="mt-2.5 space-y-1.5 border-t border-studio-border/80 pt-2 text-[11px]"
        >
            {deliveries.map((d) => {
                const stage = normalizeDeliveryStage(d.delivery_stage, d.state);
                const stageMeta = DELIVERY_STAGE_META[stage];
                const ts = primaryDeliveryTimestamp(d);
                const showCheckStatus = needsCheckStatus(d);
                const exhausted = isRetryExhausted(d);
                const isRetrying = retryingId === d.inbox_item_id;

                return (
                    <div
                        key={d.inbox_item_id}
                        className="rounded border border-studio-border/70 bg-studio-bg/70 px-2.5 py-1.5"
                    >
                        <div className="flex flex-wrap items-center justify-between gap-x-2 gap-y-1">
                            <div className="flex flex-wrap items-center gap-1.5">
                                <span className="font-mono font-medium text-studio-ink">@{d.recipient_handle}</span>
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

                        {d.last_error && (
                            <p className="mt-1 [overflow-wrap:anywhere] text-[11px] text-rose-700">{d.last_error}</p>
                        )}
                    </div>
                );
            })}
        </div>
    );
}
