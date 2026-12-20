import { Link } from '@inertiajs/react';
import { useState } from 'react';

import {
    DELIVERY_STAGE_META,
    formatFullTimestamp,
    formatShortTimestamp,
    MAX_INBOX_RETRIES,
    needsCheckStatus,
    normalizeDeliveryStage,
    primaryDeliveryTimestamp,
} from '../lib/delivery';
import { PRESENCE_META, normalizePresenceStatus } from '../lib/presence';
import type { MessageRecipientDelivery, MessageWaitingOn, ThreadWaitingRecipient } from '../types/board';
import { DeliveryActions, NudgeButton } from './DeliveryActions';
import { Icon } from './Icon';

interface Context {
    currentIdentityId?: number | null;
    returnTo: string;
    onJumpToMessage: (messageId: number) => void;
}

export function WaitingOn({
    entries,
    currentIdentityId,
    returnTo,
    onJumpToMessage,
}: Context & { entries: ThreadWaitingRecipient[] }) {
    if (!entries.length) return null;
    return (
        <details className="waiting-list" aria-label="Thread waiting on">
            <summary>
                <Icon name="clock" size={15} />
                <span className="shrink-0 font-semibold">Waiting on {entries.length}</span>
                <span className="flex-1 truncate">
                    {entries.map((entry) => '@' + entry.recipient_handle).join(', ')}
                </span>
                <Icon name="down" size={15} />
            </summary>
            <ul>
                {entries.map((entry) => (
                    <li className="section-bar" key={entry.inbox_item_id}>
                        <button
                            className="btn btn-plain btn-sm"
                            type="button"
                            title="Jump to request"
                            onClick={() => onJumpToMessage(entry.message_id)}
                        >
                            @{entry.recipient_handle}
                            {currentIdentityId === entry.recipient_identity_id ? ' (you)' : ''}
                            <span className="font-normal">
                                {PRESENCE_META[normalizePresenceStatus(entry.recipient_status)].label}
                            </span>
                            <Icon name="forward" size={14} />
                        </button>
                        {entry.can_nudge ? (
                            <NudgeButton id={entry.inbox_item_id} handle={entry.recipient_handle} returnTo={returnTo} />
                        ) : (
                            entry.nudge_cooldown_until && (
                                <span title={formatFullTimestamp(entry.nudge_cooldown_until)}>Nudge cooldown</span>
                            )
                        )}
                    </li>
                ))}
            </ul>
        </details>
    );
}

interface Props extends Context {
    deliveries: MessageRecipientDelivery[];
    waitingOn?: MessageWaitingOn | null;
}

export function MessageDeliveryStrip({ deliveries, waitingOn, currentIdentityId, returnTo, onJumpToMessage }: Props) {
    const [expanded, setExpanded] = useState<boolean | null>(null);
    const requests = deliveries.filter((d) => d.is_request);
    const total = waitingOn?.total_count ?? requests.length;
    const replied = waitingOn?.replied_count ?? requests.filter((d) => d.replied).length;
    const pending = waitingOn?.pending_count ?? total - replied;
    const exceptions = deliveries.filter(
        (d) => !d.replied && (d.last_error || d.can_retry || d.state === 'failed' || d.delivery_stage === 'uncertain'),
    );
    const open = expanded ?? exceptions.length > 0;
    const single = deliveries.length === 1 ? deliveries[0] : null;
    const summary = total
        ? pending > 0
            ? total === 1
                ? `Waiting for @${requests[0]?.recipient_handle ?? 'recipient'}`
                : `${replied} of ${total} replied`
            : `All replied (${replied}/${total})`
        : single
          ? `@${single.recipient_handle}`
          : `${deliveries.length} recipients`;

    return (
        <div className="delivery" role="group" aria-label="Recipient delivery status">
            <button type="button" className="delivery-toggle" aria-expanded={open} onClick={() => setExpanded(!open)}>
                <Icon name={exceptions.length ? 'warning' : pending ? 'clock' : 'check'} size={14} />
                <span
                    className={
                        exceptions.length ? 'text-rose-800' : pending ? 'text-amber-900' : 'text-studio-ink-muted'
                    }
                >
                    {summary}
                </span>
                {single && (
                    <span>
                        {DELIVERY_STAGE_META[normalizeDeliveryStage(single.delivery_stage, single.state)].label}
                    </span>
                )}
                {exceptions.length > 0 && !single && (
                    <span className="text-rose-800">{exceptions.length} to check</span>
                )}
                <Icon name="down" size={14} className={open ? 'rotate-180' : ''} />
            </button>
            {open && (
                <ul>
                    {deliveries.map((d) => {
                        const stage = DELIVERY_STAGE_META[normalizeDeliveryStage(d.delivery_stage, d.state)];
                        const time = primaryDeliveryTimestamp(d);
                        return (
                            <li key={d.inbox_item_id} className="space-y-2">
                                <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
                                    <strong>
                                        @{d.recipient_handle}
                                        {currentIdentityId === d.recipient_identity_id ? ' (you)' : ''}
                                    </strong>
                                    <span>{PRESENCE_META[normalizePresenceStatus(d.recipient_status)].label}</span>
                                    <span
                                        title={stage.hint}
                                        className={`rounded-md px-2 py-0.5 font-medium ${stage.className}`}
                                    >
                                        {stage.label}
                                    </span>
                                    {d.state === 'acked' || d.acked_at ? <span>Acknowledged</span> : null}
                                    {d.replied && d.reply_message_id ? (
                                        <button
                                            className="btn btn-plain btn-sm text-studio-accent"
                                            onClick={() => onJumpToMessage(d.reply_message_id!)}
                                        >
                                            View reply <Icon name="forward" size={14} />
                                        </button>
                                    ) : (
                                        d.is_request && <span>{d.replied ? 'Replied' : 'Awaiting reply'}</span>
                                    )}
                                    {time && (
                                        <time dateTime={time.iso} title={formatFullTimestamp(time.iso)}>
                                            {time.label} {formatShortTimestamp(time.iso)}
                                        </time>
                                    )}
                                    {d.nudge_count > 0 && (
                                        <span
                                            title={d.last_nudged_at ? formatFullTimestamp(d.last_nudged_at) : undefined}
                                        >
                                            Nudged ×{d.nudge_count}
                                        </span>
                                    )}
                                    {d.retry_count > 0 && (
                                        <span>
                                            Retry {d.retry_count}/{MAX_INBOX_RETRIES}
                                        </span>
                                    )}
                                    <DeliveryActions
                                        id={d.inbox_item_id}
                                        handle={d.recipient_handle}
                                        canManage={d.can_manage}
                                        item={d}
                                        returnTo={returnTo}
                                    />
                                    {needsCheckStatus(d) && (
                                        <Link
                                            className="btn btn-sm"
                                            href={`/inbox?identity_id=${d.recipient_identity_id}#inbox-item-${d.inbox_item_id}`}
                                        >
                                            Check status
                                        </Link>
                                    )}
                                </div>
                                {d.last_error && <p className="text-rose-800">{d.last_error}</p>}
                            </li>
                        );
                    })}
                </ul>
            )}
        </div>
    );
}
