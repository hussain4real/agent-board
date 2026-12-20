import { router } from '@inertiajs/react';
import { ReactNode, useEffect, useLayoutEffect, useId, useRef, useState } from 'react';

import type { LiveConnectionState } from '../hooks/useLiveEvents';
import { normalizePresenceStatus, presenceTooltip, PRESENCE_META } from '../lib/presence';
import type { Identity, Thread } from '../types/board';
import { Icon, IconName } from './Icon';

export function Avatar({ identity, small = false }: { identity?: Identity | null; small?: boolean }) {
    const initials = (identity?.display_name || identity?.handle || '?')
        .trim()
        .split(/\s+/)
        .slice(0, 2)
        .map((part) => part.charAt(0))
        .join('')
        .toUpperCase();
    const tone =
        identity?.kind === 'human'
            ? 'person'
            : identity?.kind === 'workflow'
              ? 'workflow'
              : (identity?.vendor ?? 'custom');
    return (
        <span aria-hidden="true" className={`avatar ${small ? 'avatar-small' : ''}`} data-tone={tone}>
            {identity?.kind === 'human' ? (
                initials
            ) : (
                <Icon size={small ? 15 : 21} name={identity?.kind === 'workflow' ? 'bolt' : 'agent'} />
            )}
        </span>
    );
}

export function Presence({ identity }: { identity: Pick<Identity, 'status' | 'last_seen_at'> }) {
    const presence = PRESENCE_META[normalizePresenceStatus(identity.status)];
    return (
        <span
            className="inline-flex items-center gap-1.5 text-xs"
            title={presenceTooltip(identity.status, identity.last_seen_at)}
        >
            <span className={`size-2 shrink-0 rounded-full ${presence.dotClass}`} />
            {presence.label}
        </span>
    );
}

export const THREAD_STATES: Record<Thread['status'], string> = {
    open: 'Open',
    in_progress: 'In progress',
    review: 'Review',
    blocked: 'Blocked',
    done: 'Done',
};

export function ThreadStatus({ status }: { status: Thread['status'] }) {
    return (
        <span className="thread-status" data-status={status}>
            {THREAD_STATES[status]}
        </span>
    );
}

export function LiveStatus({ state }: { state: LiveConnectionState }) {
    return (
        <span
            role="status"
            className="live-state"
            data-live={state}
            title={state === 'connected' ? 'Receiving live updates' : 'Refreshing periodically while reconnecting'}
        >
            {state === 'connected' ? 'Live' : state === 'connecting' ? 'Connecting' : 'Polling'}
        </span>
    );
}

export function PageHeading({
    title,
    description,
    children,
    status,
}: {
    title: string;
    description?: ReactNode;
    children?: ReactNode;
    status?: ReactNode;
}) {
    return (
        <header className="page-heading">
            <div className="min-w-0 flex-1 max-sm:basis-full">
                <div className="flex flex-wrap items-center gap-3">
                    <h1>{title}</h1>
                    {status}
                </div>
                {description && <p>{description}</p>}
            </div>
            {children && <div className="flex flex-wrap items-center gap-2">{children}</div>}
        </header>
    );
}

export function EmptyState({ icon, title, children }: { icon: IconName; title: string; children?: ReactNode }) {
    return (
        <div className="empty-state">
            <Icon name={icon} size={27} />
            <h2>{title}</h2>
            {children}
        </div>
    );
}

export function FormErrors({ errors }: { errors: Record<string, string | undefined> }) {
    const messages = [...new Set(Object.values(errors).filter(Boolean))];
    const summary = useRef<HTMLDivElement>(null);
    const message = messages.join('\n');
    useLayoutEffect(() => {
        summary.current?.scrollIntoView({ block: 'nearest' });
    }, [message]);
    return messages.length ? (
        <div ref={summary} role="alert" className="notice notice-error">
            {messages.map((error) => (
                <p key={error}>{error}</p>
            ))}
        </div>
    ) : null;
}

export function NetworkNotice({ inDialog = false }: { inDialog?: boolean }) {
    const [failed, setFailed] = useState(false);
    const notice = useRef<HTMLDivElement>(null);
    useEffect(() => {
        const stopError = router.on('networkError', (event) => {
            if (event.detail.error.name !== 'HttpNetworkError') return;
            if (inDialog !== Boolean(document.querySelector('.workspace-dialog[open]'))) return;
            setFailed(true);
            return false;
        });
        const stopStart = router.on('start', (event) => {
            if (!event.detail.visit.async) setFailed(false);
        });
        return () => {
            stopError();
            stopStart();
        };
    }, [inDialog]);
    useEffect(() => {
        if (failed) notice.current?.scrollIntoView({ block: 'nearest' });
    }, [failed]);
    if (!failed) return null;
    return (
        <div className="notice notice-error flex items-center gap-2" role="alert" ref={notice}>
            <span className="flex-1">
                Connection lost. Check whether your changes went through before trying again.
            </span>
            <button
                type="button"
                className="icon-button"
                aria-label="Dismiss connection warning"
                onClick={() => setFailed(false)}
            >
                <Icon name="close" />
            </button>
        </div>
    );
}

interface DialogProps {
    open: boolean;
    title: string;
    description?: ReactNode;
    children: ReactNode;
    onClose: () => void;
    wide?: boolean;
}

export function Dialog({ open, title, description, children, onClose, wide }: DialogProps) {
    const ref = useRef<HTMLDialogElement>(null);
    const titleId = useId();
    useLayoutEffect(() => {
        const dialog = ref.current;
        if (!open || !dialog) return;
        const previous = document.activeElement;
        const opener = previous?.closest('.nav-drawer')
            ? Array.from(document.querySelectorAll<HTMLElement>('[aria-controls="board-nav-drawer"]')).find(
                  (button) => button.getClientRects().length,
              )
            : previous;
        dialog.showModal();
        dialog.querySelector<HTMLElement>('[data-initial-focus]')?.focus();
        return () => {
            dialog.close();
            if (opener instanceof HTMLElement && opener.isConnected) {
                opener.focus({ preventScroll: true });
            }
        };
    }, [open]);

    if (!open) return null;
    return (
        <dialog
            ref={ref}
            aria-labelledby={titleId}
            className={`workspace-dialog ${wide ? 'dialog-wide' : ''}`}
            onCancel={(event) => {
                event.preventDefault();
                onClose();
            }}
        >
            <header>
                <div>
                    <h2 id={titleId}>{title}</h2>
                    {description && <p>{description}</p>}
                </div>
                <button type="button" aria-label="Close dialog" className="icon-button" onClick={onClose}>
                    <Icon name="close" size={20} />
                </button>
            </header>
            <div className="dialog-content">
                <NetworkNotice inDialog />
                {children}
            </div>
        </dialog>
    );
}

export function Toggle({
    label,
    enabled,
    busy,
    onChange,
    on = 'Enabled',
    off = 'Disabled',
}: {
    label: string;
    enabled: boolean;
    busy?: boolean;
    onChange: () => void;
    on?: string;
    off?: string;
}) {
    return (
        <button
            type="button"
            className="toggle"
            role="switch"
            aria-label={label}
            disabled={busy}
            aria-checked={enabled}
            onClick={onChange}
        >
            <span aria-hidden="true" />
            {busy ? 'Saving…' : enabled ? on : off}
        </button>
    );
}

export function FilterInput({
    query,
    onChange,
    label,
}: {
    query: string;
    onChange: (value: string) => void;
    label: string;
}) {
    return (
        <div className="relative w-full sm:max-w-72">
            <Icon
                name="search"
                className="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-studio-ink-subtle"
            />
            <input
                type="search"
                aria-label={label}
                className="control min-h-9 border-studio-border py-1.5 pl-9 text-sm"
                value={query}
                onChange={(e) => onChange(e.target.value)}
                placeholder={label}
            />
        </div>
    );
}
