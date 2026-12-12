import { useEffect, useRef, useState } from 'react';

import type { LiveEvent } from '../types/board';

export type LiveConnectionState = 'connecting' | 'connected' | 'disconnected';

interface UseLiveEventsOptions {
    enabled?: boolean;
    channelId?: number | null;
    threadId?: number | null;
    identityIds?: number[];
    fallbackIntervalMs?: number;
    safetyIntervalMs?: number;
    onEvent?: (event: LiveEvent) => void;
    onReconnect?: () => void;
    onFallbackRefresh?: () => void;
    onSafetyRefresh?: () => void;
}

const DEFAULT_FALLBACK_INTERVAL_MS = 5000;
const DEFAULT_SAFETY_INTERVAL_MS = 45000;

export function useLiveEvents({
    enabled = true,
    channelId,
    threadId,
    identityIds = [],
    fallbackIntervalMs = DEFAULT_FALLBACK_INTERVAL_MS,
    safetyIntervalMs = DEFAULT_SAFETY_INTERVAL_MS,
    onEvent,
    onReconnect,
    onFallbackRefresh,
    onSafetyRefresh,
}: UseLiveEventsOptions): LiveConnectionState {
    const [status, setStatus] = useState<LiveConnectionState>('connecting');

    const onEventRef = useRef(onEvent);
    onEventRef.current = onEvent;
    const onReconnectRef = useRef(onReconnect);
    onReconnectRef.current = onReconnect;
    const onFallbackRefreshRef = useRef(onFallbackRefresh);
    onFallbackRefreshRef.current = onFallbackRefresh;
    const onSafetyRefreshRef = useRef(onSafetyRefresh);
    onSafetyRefreshRef.current = onSafetyRefresh;

    const normalizedIdentities = Array.from(new Set(identityIds.filter((id) => id > 0)))
        .sort((a, b) => a - b)
        .join(',');

    useEffect(() => {
        if (!enabled || typeof window === 'undefined' || typeof EventSource === 'undefined') {
            setStatus('disconnected');
            return;
        }

        const params = new URLSearchParams();
        if (channelId && channelId > 0) {
            params.set('channel_id', String(channelId));
        }
        if (threadId && threadId > 0) {
            params.set('thread_id', String(threadId));
        }
        if (normalizedIdentities) {
            params.set('identity_ids', normalizedIdentities);
        }

        const qs = params.toString();
        const url = qs ? `/live/events?${qs}` : '/live/events';

        let source: EventSource | null = null;
        let reopenTimer: number | null = null;
        let disposed = false;
        let hasConnectedOnce = false;
        let hadDisconnect = false;

        function handleRawEvent(type: string, e: MessageEvent<string>) {
            if (!e.data) return;
            try {
                const parsed = JSON.parse(e.data) as LiveEvent;
                onEventRef.current?.({
                    ...parsed,
                    type: parsed.type || type,
                });
            } catch {
                // Ignore malformed payloads.
            }
        }

        function connect() {
            if (disposed) return;
            setStatus((prev) => (prev === 'disconnected' ? 'disconnected' : 'connecting'));
            const es = new EventSource(url);
            source = es;

            es.addEventListener('open', () => {
                if (disposed) return;
                setStatus('connected');
                if (hasConnectedOnce || hadDisconnect) {
                    onReconnectRef.current?.();
                }
                hasConnectedOnce = true;
                hadDisconnect = false;
            });

            es.addEventListener('message.posted', (e) => handleRawEvent('message.posted', e as MessageEvent<string>));
            es.addEventListener('thread.updated', (e) => handleRawEvent('thread.updated', e as MessageEvent<string>));
            es.addEventListener('inbox.updated', (e) => handleRawEvent('inbox.updated', e as MessageEvent<string>));

            es.addEventListener('error', () => {
                if (disposed) return;
                hadDisconnect = true;
                setStatus('disconnected');
                if (es.readyState === EventSource.CLOSED) {
                    es.close();
                    if (reopenTimer === null) {
                        reopenTimer = window.setTimeout(() => {
                            reopenTimer = null;
                            connect();
                        }, 3000);
                    }
                }
            });
        }

        connect();

        function handleVisibilityChange() {
            if (!disposed && document.visibilityState === 'visible') {
                onReconnectRef.current?.();
            }
        }
        document.addEventListener('visibilitychange', handleVisibilityChange);

        return () => {
            disposed = true;
            document.removeEventListener('visibilitychange', handleVisibilityChange);
            if (reopenTimer !== null) {
                window.clearTimeout(reopenTimer);
            }
            source?.close();
        };
    }, [enabled, channelId, threadId, normalizedIdentities]);

    // Fallback polling runs ONLY while the live EventSource stream is disconnected.
    useEffect(() => {
        if (!enabled || status !== 'disconnected' || fallbackIntervalMs <= 0) {
            return;
        }
        const id = window.setInterval(() => {
            if (document.visibilityState === 'visible') {
                onFallbackRefreshRef.current?.();
            }
        }, fallbackIntervalMs);
        return () => window.clearInterval(id);
    }, [enabled, status, fallbackIntervalMs]);

    // Slow safety refresh reconciles missed cross-instance events when connected.
    useEffect(() => {
        if (!enabled || status !== 'connected' || safetyIntervalMs <= 0) {
            return;
        }
        const id = window.setInterval(() => {
            if (document.visibilityState === 'visible') {
                onSafetyRefreshRef.current?.();
            }
        }, safetyIntervalMs);
        return () => window.clearInterval(id);
    }, [enabled, status, safetyIntervalMs]);

    return status;
}
