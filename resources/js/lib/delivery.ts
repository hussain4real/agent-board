import type { DeliveryStage, InboxItem } from '../types/board';

export const MAX_INBOX_RETRIES = 3;
export const MAX_NUDGE_NOTE_LENGTH = 500;

export const DELIVERY_STAGE_META: Record<DeliveryStage, { label: string; className: string; hint: string }> = {
    pending: {
        label: 'Pending',
        className: 'border-stone-200 bg-stone-50 text-stone-700',
        hint: 'Waiting for a bridge or agent to claim this item.',
    },
    claimed: {
        label: 'Claimed',
        className: 'border-blue-200 bg-blue-50 text-blue-800',
        hint: 'Leased by a bridge or agent before handoff.',
    },
    dispatching: {
        label: 'Dispatching',
        className: 'border-sky-200 bg-sky-50 text-sky-800',
        hint: 'The agent runtime is receiving this request. Check its status before taking further action.',
    },
    queued: {
        label: 'Queued',
        className: 'border-indigo-200 bg-indigo-50 text-indigo-800',
        hint: 'An open agent session has queued the request. A second run could duplicate work.',
    },
    dispatched: {
        label: 'Dispatched',
        className: 'border-teal-200 bg-teal-50 text-teal-800',
        hint: 'Handed off to the agent runtime.',
    },
    failed: {
        label: 'Failed',
        className: 'border-rose-200 bg-rose-50 text-rose-800',
        hint: 'Confirmed pre-handoff delivery failure.',
    },
    uncertain: {
        label: 'Uncertain',
        className: 'border-amber-200 bg-amber-50 text-amber-800',
        hint: 'Handoff started, but its outcome could not be confirmed. Check the agent session before sending another request.',
    },
};

export function normalizeDeliveryStage(stage?: string | null, state?: InboxItem['state']): DeliveryStage {
    switch (stage) {
        case 'pending':
        case 'claimed':
        case 'dispatching':
        case 'queued':
        case 'dispatched':
        case 'failed':
        case 'uncertain':
            return stage;
        default:
            if (state === 'failed') return 'failed';
            if (state === 'claimed') return 'claimed';
            return 'pending';
    }
}

export function needsCheckStatus(item: {
    delivery_stage?: string | null;
    state: InboxItem['state'];
    can_retry?: boolean;
    replied?: boolean;
}): boolean {
    if (item.can_retry || item.replied) {
        return false;
    }
    const stage = normalizeDeliveryStage(item.delivery_stage, item.state);
    return stage === 'queued' || stage === 'dispatching' || stage === 'uncertain';
}

export function isRetryExhausted(item: {
    state: InboxItem['state'];
    delivery_stage?: string | null;
    retry_count?: number;
    can_retry?: boolean;
    replied?: boolean;
}): boolean {
    if (item.replied) {
        return false;
    }
    const stage = normalizeDeliveryStage(item.delivery_stage, item.state);
    return (
        item.state === 'failed' && stage === 'failed' && !item.can_retry && (item.retry_count ?? 0) >= MAX_INBOX_RETRIES
    );
}

export function primaryDeliveryTimestamp(item: {
    replied?: boolean;
    replied_at?: string | null;
    dispatched_at?: string | null;
    claimed_at?: string | null;
    acked_at?: string | null;
    updated_at?: string | null;
    created_at?: string | null;
}): { label: string; iso: string } | null {
    if (item.replied && item.replied_at) {
        return { label: 'Replied', iso: item.replied_at };
    }
    if (item.dispatched_at) {
        return { label: 'Dispatched', iso: item.dispatched_at };
    }
    if (item.claimed_at) {
        return { label: 'Claimed', iso: item.claimed_at };
    }
    if (item.acked_at) {
        return { label: 'Acknowledged', iso: item.acked_at };
    }
    if (item.updated_at) {
        return { label: 'Updated', iso: item.updated_at };
    }
    if (item.created_at) {
        return { label: 'Queued', iso: item.created_at };
    }
    return null;
}

export function formatShortTimestamp(iso: string): string {
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) {
        return iso;
    }
    return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
}

export function formatFullTimestamp(iso: string): string {
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) {
        return iso;
    }
    return d.toLocaleString();
}

export function formatMessageTimestamp(iso: string): string {
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) {
        return iso;
    }
    const now = new Date();
    const sameYear = d.getFullYear() === now.getFullYear();
    const sameDay = sameYear && d.getMonth() === now.getMonth() && d.getDate() === now.getDate();
    if (sameDay) {
        return d.toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' });
    }
    if (sameYear) {
        return d.toLocaleString([], { month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' });
    }
    return d.toLocaleDateString([], { year: 'numeric', month: 'short', day: 'numeric' });
}
