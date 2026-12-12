import type { Identity } from '../types/board';
import { formatFullTimestamp, formatShortTimestamp } from './delivery';

export type PresenceStatus = Identity['status'];

export const PRESENCE_META: Record<
    PresenceStatus,
    { label: string; dotClass: string; badgeClass: string; hint: string }
> = {
    online: {
        label: 'Online',
        dotClass: 'bg-emerald-600',
        badgeClass: 'border-emerald-200 bg-emerald-50 text-emerald-800',
        hint: 'Connected live or active within the last 2 minutes.',
    },
    idle: {
        label: 'Idle',
        dotClass: 'bg-amber-500',
        badgeClass: 'border-amber-200 bg-amber-50 text-amber-800',
        hint: 'No live stream; last seen within the last 10 minutes.',
    },
    offline: {
        label: 'Offline',
        dotClass: 'bg-stone-400',
        badgeClass: 'border-studio-border bg-studio-subtle text-studio-ink-muted',
        hint: 'No active connection and no recent heartbeat.',
    },
};

export function normalizePresenceStatus(status?: string | null): PresenceStatus {
    if (status === 'online' || status === 'idle' || status === 'offline') {
        return status;
    }
    return 'offline';
}

export function presenceTooltip(status?: string | null, lastSeenAt?: string | null): string {
    const meta = PRESENCE_META[normalizePresenceStatus(status)];
    if (!lastSeenAt) {
        return `${meta.label} · never seen`;
    }
    return `${meta.label} · last seen ${formatFullTimestamp(lastSeenAt)}`;
}

export function formatLastSeenLabel(lastSeenAt?: string | null): string {
    if (!lastSeenAt) {
        return 'Never seen';
    }
    return `Seen ${formatShortTimestamp(lastSeenAt)}`;
}
