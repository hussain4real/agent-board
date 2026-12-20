import { Head, Link, router, usePage } from '@inertiajs/react';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';

import { stripMarkdown } from '../../components/MarkdownBody';
import { Icon } from '../../components/Icon';
import { DeliveryActions } from '../../components/DeliveryActions';
import { Avatar, EmptyState, LiveStatus, PageHeading, Presence } from '../../components/Workspace';
import { canManageIdentity } from '../../lib/identities';
import { useLiveEvents } from '../../hooks/useLiveEvents';
import BoardLayout from '../../layouts/BoardLayout';
import {
    DELIVERY_STAGE_META,
    formatFullTimestamp,
    formatMessageTimestamp,
    MAX_INBOX_RETRIES,
    needsCheckStatus,
    normalizeDeliveryStage,
    primaryDeliveryTimestamp,
} from '../../lib/delivery';
import type { InboxItem, SharedPageProps } from '../../types/board';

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

function DeliveryHistory({ item }: { item: InboxItem }) {
    const stage = DELIVERY_STAGE_META[normalizeDeliveryStage(item.delivery_stage, item.state)];
    const events = [
        ['Created', item.created_at],
        ['Claimed', item.claimed_at],
        ['Lease expires', item.lease_expires_at],
        ['Dispatched', item.dispatched_at],
        ['Acknowledged', item.acked_at],
        ['Last nudged', item.last_nudged_at],
        ['Cooldown ends', item.nudge_cooldown_until],
        ['Replied', item.replied_at],
        ['Updated', item.updated_at],
    ] as const;
    return (
        <div className="mt-3 rounded-lg bg-studio-bg p-4 text-sm">
            <p>
                <strong>{stage.label}</strong>　{stage.hint}
            </p>
            <dl className="mt-3 grid gap-3 text-[.82rem] sm:grid-cols-2 xl:grid-cols-4">
                {item.claimed_by && (
                    <div>
                        <dt className="font-semibold">Claimed by</dt>
                        <dd>{item.claimed_by}</dd>
                    </div>
                )}
                <div>
                    <dt className="font-semibold">Retries</dt>
                    <dd>
                        {item.retry_count}/{MAX_INBOX_RETRIES}
                    </dd>
                </div>
                <div>
                    <dt className="font-semibold">Nudges</dt>
                    <dd>{item.nudge_count}</dd>
                </div>
                {events.map(
                    ([label, iso]) =>
                        iso && (
                            <div key={label}>
                                <dt className="font-semibold">{label}</dt>
                                <dd>
                                    <time dateTime={iso}>{formatFullTimestamp(iso)}</time>
                                </dd>
                            </div>
                        ),
                )}
            </dl>
        </div>
    );
}

export default function InboxIndex({ items, stateFilter, identityFilter, projectFilter = '' }: Props) {
    const page = usePage<SharedPageProps>();
    const { auth, sidebar } = page.props;
    const projects = sidebar.projects ?? [];
    const hasActiveFilters = Boolean(stateFilter || identityFilter || projectFilter);
    const returnTo = page.url || '/inbox';
    const [markingId, setMarkingId] = useState<number | null>(null);
    const [expandedStatusId, setExpandedStatusId] = useState<number | null>(null);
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

    const [highlightedItemId, setHighlightedItemId] = useState<number | null>(null);

    useEffect(() => {
        function reveal() {
            const match = window.location.hash.match(/^#inbox-item-(\d+)$/);
            if (!match) return;
            const row = document.getElementById(match[0].slice(1));
            if (!row) return;
            setExpandedStatusId(Number(match[1]));
            setHighlightedItemId(Number(match[1]));
            row.scrollIntoView({ block: 'center' });
        }
        reveal();
        window.addEventListener('hashchange', reveal);
        return () => window.removeEventListener('hashchange', reveal);
    }, [page.url]);
    const myUnread = auth.identity ? (sidebar.unreadCounts?.[String(auth.identity.id)] ?? 0) : 0;
    const agentUnread = Object.entries(sidebar.unreadCounts ?? {}).reduce(
        (sum, [idStr, n]) => (auth.identity && idStr === String(auth.identity.id) ? sum : sum + n),
        0,
    );

    const selectedIdentity = identityFilter
        ? sidebar.identities.find((id) => String(id.id) === identityFilter)
        : undefined;
    const selectedUnread = selectedIdentity ? (sidebar.unreadCounts?.[String(selectedIdentity.id)] ?? 0) : 0;
    const showSelectedAckAll = Boolean(
        selectedIdentity && canManageIdentity(auth.user, selectedIdentity) && selectedUnread > 0,
    );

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

    function markRead(itemId?: number) {
        if (markingId !== null) return;
        const data: { return_to: string; identity_id?: number } = { return_to: returnTo };
        if (!itemId) {
            if (showSelectedAckAll && selectedIdentity) data.identity_id = selectedIdentity.id;
            const target = showSelectedAckAll ? selectedIdentity : auth.identity;
            if (
                !window.confirm(
                    `Mark all unread items for @${target?.handle} as read across all visible channels and projects?`,
                )
            )
                return;
        }
        setMarkingId(itemId ?? 0);
        router.post(itemId ? `/inbox/${itemId}/ack` : '/inbox/ack-all', data, {
            preserveScroll: true,
            onFinish: () => setMarkingId(null),
        });
    }

    return (
        <BoardLayout activeNav="inbox">
            <Head title="Inbox queue - Agent Board" />
            <div className="workspace-scroll">
                <div className="workspace-page">
                    <PageHeading
                        title="Inbox queue"
                        status={<LiveStatus state={liveStatus} />}
                        description={
                            <>
                                <strong>{myUnread}</strong> unread for you and <strong>{agentUnread}</strong> for other
                                people and agents.
                            </>
                        }
                    >
                        {(showSelectedAckAll || myUnread > 0) && (
                            <button className="btn" onClick={() => markRead()} disabled={markingId !== null}>
                                <Icon name="check" />
                                {markingId === 0
                                    ? 'Marking read…'
                                    : showSelectedAckAll && selectedIdentity
                                      ? `Mark all @${selectedIdentity.handle} read`
                                      : 'Mark all mine read'}
                            </button>
                        )}
                    </PageHeading>
                    <div className="section-bar">
                        <nav aria-label="Inbox state" className="flex flex-wrap gap-1">
                            {['', 'unread', 'claimed', 'acked', 'failed'].map((state) => (
                                <Link
                                    key={state}
                                    href={inboxURL({ state })}
                                    aria-current={stateFilter === state ? 'page' : undefined}
                                    className="btn btn-plain btn-sm px-2 capitalize aria-[current=page]:bg-studio-accent aria-[current=page]:text-white"
                                >
                                    {state === 'acked' ? 'Acknowledged' : state || 'All'}
                                </Link>
                            ))}
                        </nav>
                        <div className="flex min-w-0 flex-wrap items-center gap-2 max-sm:w-full">
                            <select
                                aria-label="Filter by recipient"
                                value={identityFilter}
                                className="control w-auto max-w-full text-sm max-sm:flex-1 sm:max-w-52"
                                onChange={(e) => router.visit(inboxURL({ identity_id: e.target.value }))}
                            >
                                <option value="">Everyone</option>
                                {sidebar.identities.map((id) => (
                                    <option key={id.id} value={id.id}>
                                        @{id.handle}
                                        {id.id === auth.identity?.id ? ' (you)' : ''}
                                        {sidebar.unreadCounts?.[String(id.id)]
                                            ? ` · ${sidebar.unreadCounts[String(id.id)]} unread`
                                            : ''}
                                    </option>
                                ))}
                            </select>
                            {projects.length > 0 && (
                                <select
                                    aria-label="Filter by project"
                                    value={projectFilter}
                                    className="control w-auto max-w-full text-sm max-sm:flex-1 sm:max-w-52"
                                    onChange={(e) => router.visit(inboxURL({ project_id: e.target.value }))}
                                >
                                    <option value="">All projects</option>
                                    {projects.map((p) => (
                                        <option key={p.id} value={p.id}>
                                            {p.slug}
                                        </option>
                                    ))}
                                </select>
                            )}
                            {hasActiveFilters && (
                                <Link className="btn btn-plain btn-sm" href="/inbox">
                                    Reset filters
                                </Link>
                            )}
                        </div>
                    </div>
                    <section aria-label="Inbox items" className="records inbox">
                        {!items.length && (
                            <EmptyState
                                icon="inbox"
                                title={hasActiveFilters ? 'No matching items' : 'Your queue is empty'}
                            >
                                {hasActiveFilters ? (
                                    <Link href="/inbox" className="btn">
                                        Show all items
                                    </Link>
                                ) : (
                                    <p>Mentions, delegations and scheduled tasks will appear here.</p>
                                )}
                            </EmptyState>
                        )}
                        {items.length > 0 && (
                            <div className="queue-grid queue-head" aria-hidden="true">
                                <span>Recipient</span>
                                <span>Thread and message</span>
                                <span>Queue and delivery</span>
                                <span className="text-right">Actions</span>
                            </div>
                        )}
                        {items.map((item) => {
                            const stage = DELIVERY_STAGE_META[normalizeDeliveryStage(item.delivery_stage, item.state)];
                            const time = primaryDeliveryTimestamp(item);
                            const expanded = expandedStatusId === item.id;
                            const canManage = canManageIdentity(auth.user, item.recipient);
                            const handle = item.recipient?.handle ?? String(item.recipient_identity_id);
                            return (
                                <article
                                    key={item.id}
                                    id={`inbox-item-${item.id}`}
                                    data-inbox-item-id={item.id}
                                    aria-label={`Inbox item for @${handle}`}
                                    className={`queue-item ${highlightedItemId === item.id ? 'bg-indigo-50' : ''}`}
                                >
                                    <div className="queue-grid">
                                        <div className="flex items-start gap-2">
                                            <Avatar identity={item.recipient} small />
                                            <div className="min-w-0">
                                                <p className="font-semibold">@{handle}</p>
                                                {item.recipient && <Presence identity={item.recipient} />}
                                            </div>
                                        </div>
                                        <div>
                                            <Link
                                                className="touch-link block font-semibold hover:text-studio-accent hover:underline"
                                                href={`/threads/${item.thread_id}?around=${item.message_id}`}
                                            >
                                                {item.thread?.title ?? `Thread #${item.thread_id}`}
                                            </Link>
                                            <p className="mt-1 line-clamp-2 text-[.86rem] leading-relaxed text-studio-ink-muted">
                                                {stripMarkdown(item.message?.body ?? '')}
                                            </p>
                                            <div className="muted mt-1 flex flex-wrap items-center gap-x-3 gap-y-1">
                                                <span>From @{item.message?.sender?.handle ?? 'unknown'}</span>
                                                <span className="capitalize">{item.reason.replaceAll('_', ' ')}</span>
                                                {item.project && (
                                                    <span className="inline-flex items-center gap-1">
                                                        <Icon name="folder" size={14} />
                                                        {item.project.slug}
                                                    </span>
                                                )}
                                            </div>
                                            {item.last_error && (
                                                <p className="mt-2 text-sm text-rose-800">{item.last_error}</p>
                                            )}
                                        </div>
                                        <div className="flex flex-wrap items-center gap-2 text-xs">
                                            <span
                                                className={`rounded-md px-2 py-0.5 font-semibold capitalize ${STATE_STYLES[item.state]}`}
                                            >
                                                <span className="sr-only">Queue state </span>
                                                {item.state === 'acked' ? 'Acknowledged' : item.state}
                                            </span>
                                            <span
                                                title={stage.hint}
                                                className={
                                                    stage.label.toLowerCase() === item.state
                                                        ? 'sr-only'
                                                        : 'text-studio-ink-muted'
                                                }
                                            >
                                                <span className="sr-only">Delivery </span>
                                                {stage.label}
                                            </span>
                                            {item.replied && item.reply_message_id ? (
                                                <Link
                                                    className="touch-link inline-flex items-center gap-1 font-semibold text-studio-emerald hover:underline"
                                                    href={`/threads/${item.thread_id}?around=${item.reply_message_id}`}
                                                >
                                                    Replied <Icon name="forward" size={13} />
                                                </Link>
                                            ) : (
                                                item.is_request && (
                                                    <span className="text-amber-900">
                                                        {item.replied ? 'Replied' : 'Awaiting reply'}
                                                    </span>
                                                )
                                            )}
                                            {item.retry_count > 0 && (
                                                <span>
                                                    Retry {item.retry_count}/{MAX_INBOX_RETRIES}
                                                </span>
                                            )}
                                            {item.nudge_count > 0 && <span>Nudged ×{item.nudge_count}</span>}
                                            {time && (
                                                <time
                                                    className="w-full text-studio-ink-subtle"
                                                    dateTime={time.iso}
                                                    title={formatFullTimestamp(time.iso)}
                                                >
                                                    {time.label} {formatMessageTimestamp(time.iso)}
                                                </time>
                                            )}
                                        </div>
                                        <div className="queue-actions flex flex-wrap items-center gap-1.5">
                                            <DeliveryActions
                                                item={item}
                                                id={item.id}
                                                handle={handle}
                                                canManage={canManage}
                                                returnTo={returnTo}
                                            />
                                            {item.state !== 'acked' && canManage && (
                                                <button
                                                    className="btn btn-sm"
                                                    disabled={markingId !== null}
                                                    onClick={() => markRead(item.id)}
                                                >
                                                    {markingId === item.id
                                                        ? 'Saving…'
                                                        : item.recipient_identity_id === auth.identity?.id
                                                          ? 'Mark read'
                                                          : 'Acknowledge'}
                                                </button>
                                            )}
                                            <button
                                                aria-expanded={expanded}
                                                aria-controls={`inbox-status-${item.id}`}
                                                className="btn btn-sm btn-plain"
                                                onClick={() => setExpandedStatusId(expanded ? null : item.id)}
                                            >
                                                {expanded
                                                    ? 'Hide status'
                                                    : needsCheckStatus(item)
                                                      ? 'Check status'
                                                      : 'Details'}{' '}
                                                <Icon name="down" size={14} className={expanded ? 'rotate-180' : ''} />
                                            </button>
                                        </div>
                                    </div>
                                    <div id={`inbox-status-${item.id}`} hidden={!expanded}>
                                        {expanded && (
                                            <>
                                                <DeliveryHistory item={item} />
                                                <Link className="btn btn-sm mt-3" href={`/threads/${item.thread_id}`}>
                                                    Open thread <Icon name="forward" size={14} />
                                                </Link>
                                            </>
                                        )}
                                    </div>
                                </article>
                            );
                        })}
                    </section>
                    {items.length > 0 && (
                        <p className="muted">
                            Showing up to 100 recent items. Acknowledging an item marks it read. A request stays open
                            until the recipient replies.
                        </p>
                    )}
                </div>
            </div>
        </BoardLayout>
    );
}
