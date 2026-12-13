import { Head, Link, router, useForm, usePage } from '@inertiajs/react';
import { FormEvent, Fragment, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';

import { MarkdownBody } from '../../components/MarkdownBody';
import { MentionTextarea, type MentionCandidate } from '../../components/MentionTextarea';
import { MessageDeliveryStrip } from '../../components/MessageDeliveryStrip';
import { useLiveEvents } from '../../hooks/useLiveEvents';
import BoardLayout, { BoardMenuButton } from '../../layouts/BoardLayout';
import { formatFullTimestamp, formatMessageTimestamp, MAX_NUDGE_NOTE_LENGTH } from '../../lib/delivery';
import { normalizePresenceStatus, PRESENCE_META } from '../../lib/presence';
import type {
    Channel,
    ChannelIdentity,
    ChannelMember,
    Command,
    CommandRun,
    DeliveryStatus,
    LiveEvent,
    Message,
    MessagePagination,
    SharedPageProps,
    Thread,
    ThreadPagination,
    ThreadWaitingRecipient,
    User,
} from '../../types/board';

interface Props {
    channel: Channel;
    threads: Thread[];
    threadPagination?: ThreadPagination;
    activeThread: Thread | null;
    threadSelected?: boolean;
    messages: Message[];
    messagePagination?: MessagePagination | null;
    aroundMessageId?: number;
    threadWaitingOn?: ThreadWaitingRecipient[];
    commandRuns: CommandRun[];
    commands: Command[];
    statusFilter: string;
    canManageChannel?: boolean;
    channelMembers?: ChannelMember[];
    channelIdentities?: ChannelIdentity[];
    workspaceUsers?: User[];
    deliveryStatuses?: Record<string, DeliveryStatus>;
}

const DELIVERY_LABELS: Record<DeliveryStatus, { label: string; className: string }> = {
    hot_session: { label: 'Live session', className: 'border-emerald-200 bg-emerald-50 text-emerald-800' },
    local_spawner: { label: 'Local router', className: 'border-sky-200 bg-sky-50 text-sky-800' },
    cloud_wake: { label: 'Cloud wake', className: 'border-indigo-200 bg-indigo-50 text-indigo-800' },
    queued_no_runner: {
        label: 'No active runner (will queue)',
        className: 'border-amber-200 bg-amber-50 text-amber-800',
    },
};

function parseMessageMeta(raw: string): Record<string, unknown> {
    try {
        const parsed = JSON.parse(raw);
        return parsed && typeof parsed === 'object' ? (parsed as Record<string, unknown>) : {};
    } catch {
        return {};
    }
}

function formatReplyExcerpt(raw: string, maxLen = 140): string {
    const collapsed = raw.trim().replace(/\s+/g, ' ');
    if (collapsed.length <= maxLen) {
        return collapsed;
    }
    return `${collapsed.slice(0, maxLen - 1)}…`;
}

const STATUS_BADGES: Record<Thread['status'], string> = {
    open: 'bg-sky-50 text-sky-800 border-sky-200',
    in_progress: 'bg-blue-50 text-blue-800 border-blue-200',
    review: 'bg-amber-50 text-amber-800 border-amber-200',
    blocked: 'bg-rose-50 text-rose-800 border-rose-200',
    done: 'bg-emerald-50 text-emerald-800 border-emerald-200',
};

const MESSAGE_KIND_BADGES: Record<Message['kind'], string> = {
    message: '',
    delegation: 'bg-indigo-50 text-indigo-800',
    command: 'bg-blue-50 text-blue-800',
    command_result: 'bg-blue-50 text-blue-800',
    schedule: 'bg-amber-50 text-amber-800',
    github_sync: 'bg-emerald-50 text-emerald-800',
    system: 'bg-studio-subtle text-studio-ink-muted',
};

const NEAR_BOTTOM_PX = 120;

// The newest message id the user has scrolled down to, per thread, so the
// thread can show a "New" divider above anything that arrived since.
function seenKey(threadId: number): string {
    return `agent-board:thread-seen:${threadId}`;
}

function readSeenMessageId(threadId: number): number | null {
    try {
        const raw = window.localStorage.getItem(seenKey(threadId));
        return raw ? Number(raw) : null;
    } catch {
        return null;
    }
}

function writeSeenMessageId(threadId: number, messageId: number) {
    try {
        window.localStorage.setItem(seenKey(threadId), String(messageId));
    } catch {
        // Storage can be unavailable (private mode, quota); the divider is optional.
    }
}

function isNearBottom(el: HTMLElement): boolean {
    return el.scrollHeight - el.scrollTop - el.clientHeight < NEAR_BOTTOM_PX;
}

function mergeMessages(existing: Message[], incoming: Message[]): Message[] {
    if (incoming.length === 0) return existing;
    const byId = new Map<number, Message>();
    for (const msg of existing) {
        byId.set(msg.id, msg);
    }
    for (const msg of incoming) {
        byId.set(msg.id, msg);
    }
    return Array.from(byId.values()).sort((a, b) => a.id - b.id);
}

function mergeTopThreads(topPage: Thread[], existing: Thread[]): Thread[] {
    const seen = new Set<number>();
    const merged: Thread[] = [];
    for (const t of topPage) {
        seen.add(t.id);
        merged.push(t);
    }
    for (const t of existing) {
        if (!seen.has(t.id)) {
            seen.add(t.id);
            merged.push(t);
        }
    }
    return merged;
}

function appendThreads(existing: Thread[], more: Thread[]): Thread[] {
    if (more.length === 0) return existing;
    const seen = new Set(existing.map((t) => t.id));
    const merged = [...existing];
    for (const t of more) {
        if (!seen.has(t.id)) {
            seen.add(t.id);
            merged.push(t);
        }
    }
    return merged;
}

interface ThreadMessagesJSONResponse {
    messages: Message[];
    delivery_updates?: Record<number, Pick<Message, 'deliveries' | 'waiting_on'>>;
    pagination: MessagePagination;
    thread_waiting_on?: ThreadWaitingRecipient[];
}

interface ChannelThreadsJSONResponse {
    threads: Thread[];
    pagination: ThreadPagination;
}

async function fetchThreadPage(
    slug: string,
    status: string,
    cursor: string,
    signal: AbortSignal,
): Promise<ChannelThreadsJSONResponse> {
    const params = new URLSearchParams({ cursor, limit: '50' });
    if (status) params.set('status', status);
    const res = await fetch(`/channels/${encodeURIComponent(slug)}/threads?${params}`, {
        headers: { Accept: 'application/json' },
        signal,
    });
    if (!res.ok) throw new Error('Failed to load threads');
    return res.json();
}

export default function BoardIndex({
    channel,
    threads,
    threadPagination,
    activeThread,
    threadSelected = false,
    messages,
    messagePagination = null,
    aroundMessageId = 0,
    threadWaitingOn = [],
    commandRuns,
    commands,
    statusFilter,
    canManageChannel = false,
    channelMembers = [],
    channelIdentities = [],
    workspaceUsers = [],
    deliveryStatuses = {},
}: Props) {
    // Desktop previews the latest thread beside the list; phones show one pane,
    // so only open the thread there once the user actually picked it.
    const showThreadOnMobile = activeThread != null && threadSelected;

    const page = usePage<SharedPageProps>();
    const { auth, sidebar } = page.props;
    const currentIdentityId = auth.identity?.id ?? null;
    const returnTo = page.url || (activeThread ? `/threads/${activeThread.id}` : `/channels/${channel.slug}`);
    const projects = sidebar.projects ?? [];
    const [threadList, setThreadList] = useState<Thread[]>(threads);
    const [threadPage, setThreadPage] = useState<ThreadPagination | undefined>(threadPagination);
    const [loadingMoreThreads, setLoadingMoreThreads] = useState(false);
    const threadScopeKeyRef = useRef(`${channel.id}:${statusFilter}`);
    const threadPageCount = useRef(1);
    const threadRequest = useRef<AbortController | null>(null);

    const [messageList, setMessageList] = useState<Message[]>(messages);
    const [msgPage, setMsgPage] = useState<MessagePagination | null>(messagePagination);
    const [waitingOnList, setWaitingOnList] = useState<ThreadWaitingRecipient[]>(threadWaitingOn);
    const [loadingOlder, setLoadingOlder] = useState(false);
    const [loadingNewer, setLoadingNewer] = useState(false);
    const [hasNewTailActivity, setHasNewTailActivity] = useState(false);
    const msgPageRef = useRef<MessagePagination | null>(msgPage);
    msgPageRef.current = msgPage;
    const messageListRef = useRef<Message[]>(messageList);
    messageListRef.current = messageList;
    const tailFetchInFlightRef = useRef(false);
    const tailFetchPendingRef = useRef(false);
    const pageScope = useRef<AbortController | null>(null);
    const prependingScrollRef = useRef<{ prevScrollHeight: number; prevScrollTop: number } | null>(null);
    useLayoutEffect(() => {
        const scope = new AbortController();
        pageScope.current = scope;
        tailFetchPendingRef.current = false;
        tailFetchInFlightRef.current = false;
        prependingScrollRef.current = null;
        setLoadingOlder(false);
        setLoadingNewer(false);
        return () => scope.abort();
    }, [activeThread?.id, aroundMessageId, channel.id, statusFilter]);
    const partialReloadTimerRef = useRef<number | null>(null);
    const partialReloadKeysRef = useRef<Set<string>>(new Set());

    useEffect(() => {
        const nextScopeKey = `${channel.id}:${statusFilter}`;
        if (threadScopeKeyRef.current !== nextScopeKey) {
            threadScopeKeyRef.current = nextScopeKey;
            threadPageCount.current = 1;
        }
        const request = new AbortController();
        threadRequest.current = request;
        setLoadingMoreThreads(false);
        if (threadPageCount.current === 1 || !threadPagination?.has_more) {
            threadPageCount.current = 1;
            setThreadList(threads);
            setThreadPage(threadPagination);
        } else if (!statusFilter) {
            setThreadList((prev) => mergeTopThreads(threads, prev));
            setThreadPage((prev) => (prev ? { ...prev, total_count: threadPagination.total_count } : threadPagination));
        } else {
            // A missing thread may have left the filter. Rebuild the loaded pages from the fresh cursor.
            setLoadingMoreThreads(true);
            async function refreshFilteredPages(firstPage: ThreadPagination) {
                let list = threads;
                let page = firstPage;
                let loaded = 1;
                while (loaded < threadPageCount.current && page.has_more && page.next_cursor) {
                    const next = await fetchThreadPage(
                        channel.slug,
                        statusFilter,
                        page.next_cursor,
                        request.signal,
                    ).catch(() => null);
                    if (request.signal.aborted) return;
                    // Keep only verified pages and leave the last good cursor available for retry.
                    if (!next) break;
                    list = appendThreads(list, next.threads);
                    page = next.pagination;
                    loaded++;
                }
                threadPageCount.current = loaded;
                setThreadList(list);
                setThreadPage(page);
                setLoadingMoreThreads(false);
            }
            void refreshFilteredPages(threadPagination);
        }
        return () => request.abort();
    }, [channel.id, channel.slug, statusFilter, threads, threadPagination]);

    useEffect(() => {
        setMessageList(messages);
        setMsgPage(messagePagination);
        setHasNewTailActivity(false);
    }, [activeThread?.id, aroundMessageId, messages, messagePagination]);

    useEffect(() => {
        setWaitingOnList(threadWaitingOn);
    }, [activeThread?.id, threadWaitingOn]);

    const ownedIdentityIds = useMemo(() => {
        if (!auth.user) return [];
        const uid = auth.user.id;
        return sidebar.identities
            .filter((id) => !id.is_archived && (id.owner_user_id === uid || id.user_id === uid))
            .map((id) => id.id);
    }, [auth.user, sidebar.identities]);

    useLayoutEffect(() => {
        const keys = partialReloadKeysRef.current;
        return () => {
            if (partialReloadTimerRef.current !== null) window.clearTimeout(partialReloadTimerRef.current);
            partialReloadTimerRef.current = null;
            keys.clear();
        };
    }, [channel.id, statusFilter, activeThread?.id, threadSelected]);

    const schedulePartialReload = useCallback(
        (keys: string[]) => {
            for (const k of keys) {
                partialReloadKeysRef.current.add(k);
            }
            if (partialReloadTimerRef.current !== null) {
                return;
            }
            partialReloadTimerRef.current = window.setTimeout(() => {
                partialReloadTimerRef.current = null;
                const only = Array.from(partialReloadKeysRef.current);
                partialReloadKeysRef.current.clear();
                if (only.length > 0) {
                    const headers: Record<string, string> = {};
                    if (!threadSelected && activeThread) {
                        headers['X-Board-Preview'] = String(activeThread.id);
                    } else if (!activeThread && only.includes('threads')) {
                        only.push('activeThread', 'messages', 'messagePagination', 'threadWaitingOn', 'commandRuns');
                    }
                    router.reload({ only, headers });
                }
            }, 300);
        },
        [activeThread?.id, threadSelected],
    );

    const fetchNewTailMessages = useCallback(async () => {
        const signal = pageScope.current?.signal;
        if (!activeThread || !signal || signal.aborted) return;
        const historical = Boolean(msgPageRef.current?.has_more_after);
        if (tailFetchInFlightRef.current) {
            tailFetchPendingRef.current = true;
            return;
        }
        tailFetchInFlightRef.current = true;
        const threadId = activeThread.id;
        try {
            let iterations = 0;
            while (iterations < 4) {
                iterations++;
                const currentMsgs = messageListRef.current;
                const currentNewest = currentMsgs.length > 0 ? currentMsgs[currentMsgs.length - 1].id : 0;
                const params = new URLSearchParams({ limit: historical ? '1' : '50' });
                const requests = currentMsgs.filter((msg) => msg.deliveries?.length);
                if (requests.length) {
                    const visible =
                        requests.length <= 100
                            ? []
                            : requests.filter((msg) => {
                                  const rect = document.getElementById(`message-${msg.id}`)?.getBoundingClientRect();
                                  return rect && rect.bottom > 0 && rect.top < window.innerHeight;
                              });
                    const ids = new Set([...visible, ...requests.reverse()].map((msg) => msg.id));
                    params.set('refresh_ids', [...ids].slice(0, 100).join(','));
                }
                if (currentNewest > 0) {
                    params.set('after_id', String(currentNewest));
                }
                const res = await fetch(`/threads/${threadId}/messages?${params.toString()}`, {
                    headers: { Accept: 'application/json' },
                    signal,
                });
                if (!res.ok) break;
                const data = (await res.json()) as ThreadMessagesJSONResponse;
                if (signal.aborted) return;
                if (data.thread_waiting_on) {
                    setWaitingOnList(data.thread_waiting_on);
                }
                const updates = data.delivery_updates;
                if (updates) {
                    const refreshed = messageListRef.current.map((msg) =>
                        updates[msg.id] ? { ...msg, ...updates[msg.id] } : msg,
                    );
                    messageListRef.current = refreshed;
                    setMessageList(refreshed);
                }
                if (historical) {
                    if (data.pagination.total_count > (msgPageRef.current?.total_count ?? 0)) {
                        setHasNewTailActivity(true);
                    }
                    break;
                }
                const incoming = Array.isArray(data.messages) ? data.messages : [];
                if (incoming.length > 0) {
                    const merged = mergeMessages(messageListRef.current, incoming);
                    messageListRef.current = merged;
                    setMessageList(merged);
                    setMsgPage((prev) => ({
                        limit: data.pagination.limit,
                        has_more_before: prev ? prev.has_more_before : data.pagination.has_more_before,
                        has_more_after: data.pagination.has_more_after,
                        oldest_id: merged[0]?.id ?? data.pagination.oldest_id,
                        newest_id: merged[merged.length - 1]?.id ?? data.pagination.newest_id,
                        total_count: data.pagination.total_count,
                    }));
                } else {
                    setMsgPage((prev) =>
                        prev
                            ? {
                                  ...prev,
                                  total_count: data.pagination.total_count,
                                  has_more_after: data.pagination.has_more_after,
                              }
                            : data.pagination,
                    );
                }
                if (!data.pagination.has_more_after || incoming.length === 0) {
                    break;
                }
            }
        } catch {
            // Reconnect/fallback refresh will reconcile if transient.
        } finally {
            if (!signal.aborted) {
                tailFetchInFlightRef.current = false;
                if (tailFetchPendingRef.current) {
                    tailFetchPendingRef.current = false;
                    void fetchNewTailMessages();
                }
            }
        }
    }, [activeThread?.id]);

    const handleLiveEvent = useCallback(
        (ev: LiveEvent) => {
            if (ev.type === 'message.posted') {
                if (activeThread && ev.thread_id === activeThread.id) {
                    if (msgPageRef.current?.has_more_after) {
                        setHasNewTailActivity(true);
                    }
                    void fetchNewTailMessages();
                }
                schedulePartialReload(['threads', 'threadPagination', 'sidebar']);
            } else if (ev.type === 'thread.updated') {
                schedulePartialReload(['threads', 'threadPagination', 'activeThread', 'commandRuns']);
            } else if (ev.type === 'inbox.updated') {
                if (activeThread && ev.channel_id === channel.id) {
                    void fetchNewTailMessages();
                    schedulePartialReload(['sidebar', 'threadWaitingOn']);
                } else {
                    schedulePartialReload(['sidebar']);
                }
            }
        },
        [activeThread?.id, channel.id, fetchNewTailMessages, schedulePartialReload],
    );

    const reconcileBoard = useCallback(() => {
        if (activeThread) {
            void fetchNewTailMessages();
        }
        schedulePartialReload(['threads', 'threadPagination', 'activeThread', 'threadWaitingOn', 'sidebar']);
    }, [activeThread?.id, fetchNewTailMessages, schedulePartialReload]);

    const liveStatus = useLiveEvents({
        enabled: true,
        channelId: channel.id,
        threadId: activeThread?.id ?? null,
        identityIds: ownedIdentityIds,
        onEvent: handleLiveEvent,
        onReconnect: reconcileBoard,
        onFallbackRefresh: reconcileBoard,
        onSafetyRefresh: reconcileBoard,
    });

    async function loadMoreThreads() {
        if (loadingMoreThreads || !threadPage?.has_more || !threadPage.next_cursor) return;
        const signal = threadRequest.current?.signal;
        if (!signal || signal.aborted) return;
        setLoadingMoreThreads(true);
        try {
            const data = await fetchThreadPage(channel.slug, statusFilter, threadPage.next_cursor, signal);
            if (signal.aborted) return;
            threadPageCount.current++;
            setThreadList((prev) => appendThreads(prev, data.threads));
            setThreadPage(data.pagination);
        } catch {
            // Keep the current cursor available for retry.
        } finally {
            if (!signal.aborted) setLoadingMoreThreads(false);
        }
    }

    async function loadOlderMessages() {
        if (!activeThread || loadingOlder || !msgPage?.has_more_before) return;
        const oldestId = messageList[0]?.id ?? msgPage.oldest_id;
        if (!oldestId) return;
        const signal = pageScope.current?.signal;
        const el = messagesContainerRef.current;
        if (el) {
            prependingScrollRef.current = {
                prevScrollHeight: el.scrollHeight,
                prevScrollTop: el.scrollTop,
            };
        }
        setLoadingOlder(true);
        try {
            const res = await fetch(`/threads/${activeThread.id}/messages?before_id=${oldestId}&limit=50`, {
                headers: { Accept: 'application/json' },
                signal,
            });
            if (signal?.aborted) return;
            if (!res.ok) {
                prependingScrollRef.current = null;
                return;
            }
            const data = (await res.json()) as ThreadMessagesJSONResponse;
            if (signal?.aborted) return;
            const incoming = Array.isArray(data.messages) ? data.messages : [];
            setMessageList((prev) => {
                const merged = mergeMessages(prev, incoming);
                setMsgPage((cur) => ({
                    limit: data.pagination.limit,
                    has_more_before: data.pagination.has_more_before,
                    has_more_after: cur ? cur.has_more_after : data.pagination.has_more_after,
                    oldest_id: merged[0]?.id ?? data.pagination.oldest_id,
                    newest_id: merged[merged.length - 1]?.id ?? cur?.newest_id,
                    total_count: data.pagination.total_count,
                    around_id: cur?.around_id,
                }));
                return merged;
            });
            if (data.thread_waiting_on) {
                setWaitingOnList(data.thread_waiting_on);
            }
        } catch {
            if (!signal?.aborted) prependingScrollRef.current = null;
        } finally {
            if (!signal?.aborted) setLoadingOlder(false);
        }
    }

    async function loadNewerMessages() {
        if (!activeThread || loadingNewer || !msgPage?.has_more_after) return;
        const newestId = messageList[messageList.length - 1]?.id ?? msgPage.newest_id;
        if (!newestId) return;
        const signal = pageScope.current?.signal;
        setLoadingNewer(true);
        try {
            const res = await fetch(`/threads/${activeThread.id}/messages?after_id=${newestId}&limit=50`, {
                headers: { Accept: 'application/json' },
                signal,
            });
            if (!res.ok) return;
            const data = (await res.json()) as ThreadMessagesJSONResponse;
            if (signal?.aborted) return;
            const incoming = Array.isArray(data.messages) ? data.messages : [];
            setMessageList((prev) => {
                const merged = mergeMessages(prev, incoming);
                setMsgPage((cur) => ({
                    limit: data.pagination.limit,
                    has_more_before: cur ? cur.has_more_before : data.pagination.has_more_before,
                    has_more_after: data.pagination.has_more_after,
                    oldest_id: merged[0]?.id ?? cur?.oldest_id,
                    newest_id: merged[merged.length - 1]?.id ?? data.pagination.newest_id,
                    total_count: data.pagination.total_count,
                    around_id: data.pagination.has_more_after ? cur?.around_id : undefined,
                }));
                return merged;
            });
            if (!data.pagination.has_more_after) {
                setHasNewTailActivity(false);
            }
            if (data.thread_waiting_on) {
                setWaitingOnList(data.thread_waiting_on);
            }
        } catch (error) {
            if (!(error instanceof DOMException && error.name === 'AbortError')) throw error;
        } finally {
            if (!signal?.aborted) setLoadingNewer(false);
        }
    }

    const [showNewThread, setShowNewThread] = useState(false);
    const [showChannelAccess, setShowChannelAccess] = useState(false);
    const [selectedGrantee, setSelectedGrantee] = useState<string>('');
    const [showDelegateBar, setShowDelegateBar] = useState(false);
    const [showThreadDetails, setShowThreadDetails] = useState(false);
    const [showWaitingOnMobile, setShowWaitingOnMobile] = useState(false);
    const [showComposerTools, setShowComposerTools] = useState(false);
    const [replyingTo, setReplyingTo] = useState<Message | null>(null);
    const [composerFocusTick, setComposerFocusTick] = useState(0);
    const [highlightedMessageId, setHighlightedMessageId] = useState<number | null>(null);
    const highlightTimerRef = useRef<number | null>(null);
    const [headerSaved, setHeaderSaved] = useState(false);
    const savedTimerRef = useRef<number | null>(null);
    const [barNudgeId, setBarNudgeId] = useState<number | null>(null);
    const barNudgeTarget = waitingOnList.find((entry) => entry.inbox_item_id === barNudgeId && entry.can_nudge);
    const [barNudgeNote, setBarNudgeNote] = useState('');
    const [barNudgingId, setBarNudgingId] = useState<number | null>(null);

    if (barNudgeId !== null && !barNudgeTarget) {
        setBarNudgeId(null);
        setBarNudgeNote('');
    }

    function submitBarNudge(e: FormEvent) {
        e.preventDefault();
        if (!barNudgeTarget || barNudgingId !== null) return;
        const targetId = barNudgeTarget.inbox_item_id;
        setBarNudgingId(targetId);
        router.post(
            `/inbox/${targetId}/nudge`,
            { note: barNudgeNote.trim(), return_to: returnTo },
            {
                preserveScroll: true,
                onSuccess: () => {
                    setBarNudgeId(null);
                    setBarNudgeNote('');
                },
                onFinish: () => setBarNudgingId(null),
            },
        );
    }
    const messagesContainerRef = useRef<HTMLDivElement>(null);
    const newDividerRef = useRef<HTMLDivElement>(null);
    const wasNearBottomRef = useRef(true);
    const justSentRef = useRef(false);
    const prevWindowKeyRef = useRef<string | null>(null);
    const prevNewestIdRef = useRef<number | null>(messages.length > 0 ? messages[messages.length - 1].id : null);
    const initialScrollDoneForRef = useRef<string | null>(null);
    const [unread, setUnread] = useState<{ windowKey: string | null; firstUnseenId: number | null }>({
        windowKey: null,
        firstUnseenId: null,
    });
    const [showJumpToLatest, setShowJumpToLatest] = useState(false);
    const [newSinceScrolledUp, setNewSinceScrolledUp] = useState(0);
    const latestMessageId = messageList.length > 0 ? messageList[messageList.length - 1].id : null;
    const windowKey = activeThread ? `${activeThread.id}:${aroundMessageId || 0}` : null;
    const firstUnseenId = unread.windowKey === windowKey ? unread.firstUnseenId : null;
    const isViewingOlderWindow = Boolean(msgPage?.has_more_after);

    useEffect(() => {
        return () => {
            if (savedTimerRef.current !== null) {
                window.clearTimeout(savedTimerRef.current);
            }
            if (highlightTimerRef.current !== null) {
                window.clearTimeout(highlightTimerRef.current);
            }
        };
    }, []);

    function markLatestSeen() {
        if (activeThread && latestMessageId !== null && !msgPageRef.current?.has_more_after) {
            writeSeenMessageId(activeThread.id, latestMessageId);
        }
    }

    function settleAtBottom() {
        wasNearBottomRef.current = true;
        setShowJumpToLatest(false);
        setNewSinceScrolledUp(0);
        markLatestSeen();
    }

    // Preserve scroll position seamlessly when prepending older messages.
    useLayoutEffect(() => {
        const pending = prependingScrollRef.current;
        const el = messagesContainerRef.current;
        if (!pending || !el) return;
        prependingScrollRef.current = null;
        el.scrollTop = pending.prevScrollTop + (el.scrollHeight - pending.prevScrollHeight);
    }, [messageList]);

    // On opening a thread or context window, remember where the reader left off
    // (unless landing on an explicit ?around= target).
    useEffect(() => {
        if (windowKey === prevWindowKeyRef.current) {
            return;
        }
        prevWindowKeyRef.current = windowKey;
        prevNewestIdRef.current = latestMessageId;
        justSentRef.current = false;
        setShowJumpToLatest(false);
        setNewSinceScrolledUp(0);

        if (!activeThread || (aroundMessageId && aroundMessageId > 0)) {
            setUnread({ windowKey, firstUnseenId: null });
            return;
        }
        const lastSeen = readSeenMessageId(activeThread.id);
        const firstUnseen = lastSeen === null ? undefined : messageList.find((m) => m.id > lastSeen);
        setUnread({ windowKey, firstUnseenId: firstUnseen?.id ?? null });
    }, [windowKey, activeThread?.id, aroundMessageId, latestMessageId, messageList]);

    // Runs once the divider or ?around= target is rendered.
    useEffect(() => {
        const el = messagesContainerRef.current;
        if (!el || !windowKey || unread.windowKey !== windowKey) return;
        if (initialScrollDoneForRef.current === windowKey) return;
        initialScrollDoneForRef.current = windowKey;

        if (aroundMessageId && aroundMessageId > 0 && messageList.some((m) => m.id === aroundMessageId)) {
            wasNearBottomRef.current = false;
            window.requestAnimationFrame(() => jumpToMessage(aroundMessageId));
            return;
        }

        const divider = newDividerRef.current;
        if (divider) {
            // The scroll container is `relative`, so offsetTop is measured from its top.
            el.scrollTop = Math.max(0, divider.offsetTop - 12);
        } else {
            el.scrollTop = el.scrollHeight;
        }

        if (isNearBottom(el)) {
            settleAtBottom();
        } else {
            wasNearBottomRef.current = false;
            setShowJumpToLatest(true);
        }
    }, [unread, windowKey, aroundMessageId, messageList]);

    // New messages appended at the tail: follow if reader is at the bottom (or
    // just sent one); otherwise leave their place alone and count them on the
    // jump button. Prepending older messages never changes latestMessageId.
    useEffect(() => {
        const el = messagesContainerRef.current;
        if (windowKey !== prevWindowKeyRef.current) return;

        const prevNewest = prevNewestIdRef.current;
        prevNewestIdRef.current = latestMessageId;
        if (!el || latestMessageId === null || msgPage?.has_more_after) return;
        if (prevNewest !== null && latestMessageId <= prevNewest) return;

        const added = prevNewest === null ? messageList.length : messageList.filter((m) => m.id > prevNewest).length;
        if (added <= 0) return;

        if (wasNearBottomRef.current || justSentRef.current) {
            el.scrollTop = el.scrollHeight;
            justSentRef.current = false;
            settleAtBottom();
        } else {
            setNewSinceScrolledUp((n) => n + added);
            setShowJumpToLatest(true);
        }
    }, [windowKey, latestMessageId, messageList, msgPage?.has_more_after]);

    function handleMessagesScroll() {
        const el = messagesContainerRef.current;
        if (!el) return;
        if (isNearBottom(el)) {
            if (!wasNearBottomRef.current || showJumpToLatest) {
                settleAtBottom();
            }
        } else {
            wasNearBottomRef.current = false;
            setShowJumpToLatest(true);
        }
    }

    function jumpToLatest() {
        if (activeThread && (msgPage?.has_more_after || aroundMessageId > 0)) {
            router.visit(`/threads/${activeThread.id}`);
            return;
        }
        const el = messagesContainerRef.current;
        if (!el) return;
        const reduceMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
        el.scrollTo({ top: el.scrollHeight, behavior: reduceMotion ? 'auto' : 'smooth' });
        settleAtBottom();
    }

    function patchThreadHeader(payload: Record<string, unknown>) {
        if (!activeThread) return;
        router.patch(`/threads/${activeThread.id}`, payload as never, {
            preserveScroll: true,
            onSuccess: () => {
                setHeaderSaved(true);
                if (savedTimerRef.current !== null) {
                    window.clearTimeout(savedTimerRef.current);
                }
                savedTimerRef.current = window.setTimeout(() => {
                    setHeaderSaved(false);
                    savedTimerRef.current = null;
                }, 2000);
            },
        });
    }

    const memberUserIds = new Set(channelMembers.map((m) => m.user_id));
    if (channel.created_by_user_id) {
        memberUserIds.add(channel.created_by_user_id);
    }
    const explicitIdentityIds = new Set(channelIdentities.map((ci) => ci.identity_id));
    const inheritedAgents = sidebar.identities.filter(
        (id) =>
            id.kind !== 'human' &&
            !explicitIdentityIds.has(id.id) &&
            id.owner_user_id != null &&
            memberUserIds.has(id.owner_user_id),
    );
    const availableUsers = workspaceUsers.filter((u) => !memberUserIds.has(u.id));
    const availableAgents = sidebar.identities.filter(
        (id) =>
            id.kind !== 'human' &&
            !explicitIdentityIds.has(id.id) &&
            !(id.owner_user_id != null && memberUserIds.has(id.owner_user_id)),
    );
    const displayMemberCount = Math.max(channelMembers.length, channel.created_by_user_id ? 1 : 0);
    const totalAgentsCount = channelIdentities.length + inheritedAgents.length;

    const channelAccessibleIdentities = channel.is_private
        ? sidebar.identities.filter(
              (id) =>
                  explicitIdentityIds.has(id.id) ||
                  (id.user_id != null && memberUserIds.has(id.user_id)) ||
                  (id.owner_user_id != null && memberUserIds.has(id.owner_user_id)),
          )
        : sidebar.identities;
    const channelAccessibleIdentityIds = new Set(channelAccessibleIdentities.map((id) => id.id));
    const broadcastableIdentities = useMemo(() => {
        const list = channelAccessibleIdentities.filter(
            (id) => id.handle !== 'board-bot' && !(id.kind === 'human' && id.user_id == null && !id.token_prefix),
        );
        const statusRank: Record<string, number> = { online: 0, idle: 1, offline: 2 };
        return [...list].sort((a, b) => {
            const sr = (statusRank[a.status] ?? 2) - (statusRank[b.status] ?? 2);
            if (sr !== 0) return sr;
            const ar = a.kind !== 'human' ? 0 : 1;
            const br = b.kind !== 'human' ? 0 : 1;
            if (ar !== br) return ar - br;
            return a.handle.localeCompare(b.handle);
        });
    }, [channelAccessibleIdentities]);

    const mentionCandidates = useMemo<MentionCandidate[]>(() => {
        return [
            {
                handle: 'all',
                label: `All in #${channel.slug}`,
                badge: `${broadcastableIdentities.length} ${broadcastableIdentities.length === 1 ? 'member' : 'members & agents'}`,
                isBroadcast: true,
            },
            ...broadcastableIdentities.map((id) => ({
                handle: id.handle,
                label: id.display_name,
                badge: id.vendor,
                status: id.status,
            })),
        ];
    }, [broadcastableIdentities, channel.slug]);

    const channelCommands = channel.is_private
        ? commands.filter(
              (cmd) => cmd.target_identity_id == null || channelAccessibleIdentityIds.has(cmd.target_identity_id),
          )
        : commands;

    const delegatableAgents = useMemo(
        () => channelAccessibleIdentities.filter((id) => id.kind !== 'human' && id.handle !== 'board-bot'),
        [channelAccessibleIdentities],
    );

    const newThreadForm = useForm({
        channel_id: channel.id,
        project_id: channel.default_project_id ? String(channel.default_project_id) : '',
        title: '',
        body: '',
        assignee_id: '',
        github_repo: channel.github_repo ?? '',
        github_issue_number: '',
        github_kind: 'issue',
        github_sync_enabled: true,
    });

    const msgForm = useForm({
        body: '',
        reply_to_message_id: null as number | null,
    });
    const [githubPushThreadId, setGithubPushThreadId] = useState<number | null>(null);
    const pushToGithub = activeThread != null && githubPushThreadId === activeThread.id;

    useEffect(() => {
        setReplyingTo(null);
        setHighlightedMessageId(null);
        setShowThreadDetails(false);
        setShowWaitingOnMobile(false);
        setShowComposerTools(false);
        setGithubPushThreadId(null);
    }, [activeThread?.id]);

    useEffect(() => {
        if (!activeThread || messageList.length === 0) return;
        const match = window.location.hash.match(/^#message-(\d+)$/);
        if (!match) return;
        const targetId = Number(match[1]);
        if (!messageList.some((m) => m.id === targetId)) return;
        const frame = window.requestAnimationFrame(() => jumpToMessage(targetId));
        return () => window.cancelAnimationFrame(frame);
    }, [activeThread?.id, messageList.length]);

    const delegateForm = useForm({
        recipient_identity_id: delegatableAgents[0] ? String(delegatableAgents[0].id) : '',
        project_id: '',
        body: '',
        assign_thread: true,
    });

    useEffect(() => {
        delegateForm.setData('project_id', '');
    }, [activeThread?.id, activeThread?.project_id]);

    const effectiveDelegateRecipientId =
        delegatableAgents.find((a) => String(a.id) === delegateForm.data.recipient_identity_id)?.id ??
        delegatableAgents[0]?.id ??
        0;
    const effectiveDelegateProjectId = delegateForm.data.project_id
        ? Number(delegateForm.data.project_id)
        : (activeThread?.project_id ?? channel.default_project_id ?? 0);
    const delegateDeliveryStatus: DeliveryStatus =
        effectiveDelegateRecipientId > 0
            ? (deliveryStatuses[`${effectiveDelegateRecipientId}:${effectiveDelegateProjectId}`] ?? 'queued_no_runner')
            : 'queued_no_runner';

    function submitDelegate(e: FormEvent) {
        e.preventDefault();
        if (!activeThread || !effectiveDelegateRecipientId || !delegateForm.data.body.trim()) return;
        delegateForm.transform((data) => ({
            recipient_identity_id: effectiveDelegateRecipientId,
            project_id: effectiveDelegateProjectId > 0 ? effectiveDelegateProjectId : null,
            body: data.body,
            assign_thread: data.assign_thread,
        }));
        delegateForm.post(`/threads/${activeThread.id}/delegate`, {
            preserveScroll: true,
            onSuccess: () => {
                delegateForm.reset('body', 'project_id');
                setShowDelegateBar(false);
            },
        });
    }

    function submitNewThread(e: FormEvent) {
        e.preventDefault();
        newThreadForm.transform((data) => ({
            channel_id: channel.id,
            project_id: data.project_id ? Number(data.project_id) : null,
            title: data.title,
            body: data.body,
            assignee_id: data.assignee_id ? Number(data.assignee_id) : null,
            github_repo: data.github_repo,
            github_issue_number: data.github_issue_number ? Number(data.github_issue_number) : null,
            github_kind: data.github_kind,
            github_sync_enabled: data.github_sync_enabled,
        }));
        newThreadForm.post('/threads', {
            onSuccess: () => {
                newThreadForm.reset();
                setShowNewThread(false);
            },
        });
    }

    const messagesById = useMemo(() => new Map(messageList.map((m) => [m.id, m])), [messageList]);

    function startReply(msg: Message) {
        setReplyingTo(msg);
        msgForm.clearErrors('reply_to_message_id');
        setComposerFocusTick((n) => n + 1);
    }

    function cancelReply() {
        setReplyingTo(null);
        msgForm.clearErrors('reply_to_message_id');
    }

    function jumpToMessage(messageId: number) {
        const target = document.getElementById(`message-${messageId}`);
        if (!target) {
            if (activeThread) {
                router.visit(`/threads/${activeThread.id}?around=${messageId}`);
            }
            return;
        }
        const reduceMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
        target.scrollIntoView({ behavior: reduceMotion ? 'auto' : 'smooth', block: 'center' });
        setHighlightedMessageId(messageId);
        if (highlightTimerRef.current !== null) {
            window.clearTimeout(highlightTimerRef.current);
        }
        highlightTimerRef.current = window.setTimeout(() => {
            setHighlightedMessageId(null);
            highlightTimerRef.current = null;
        }, 1800);
    }

    function sendMessage() {
        if (!activeThread || msgForm.processing || !msgForm.data.body.trim()) return;
        msgForm.transform((data) => ({
            body: data.body,
            reply_to_message_id: replyingTo?.id ?? null,
            force_github_sync: pushToGithub,
        }));
        msgForm.post(`/threads/${activeThread.id}/messages`, {
            preserveScroll: true,
            onSuccess: () => {
                justSentRef.current = true;
                msgForm.reset('body');
                setGithubPushThreadId(null);
                setReplyingTo(null);
            },
        });
    }

    function handleMessageSubmit(e: FormEvent) {
        e.preventDefault();
        sendMessage();
    }

    function appendToComposer(token: string) {
        const current = msgForm.data.body;
        const prefix = current.length === 0 || current.endsWith(' ') || current.endsWith('\n') ? '' : ' ';
        msgForm.setData('body', current + prefix + token + ' ');
    }

    function applyCommandToComposer(cmdName: string) {
        const trimmed = msgForm.data.body.trimStart();
        const leadingCmdMatch = trimmed.match(/^\/[a-zA-Z0-9_-]+(?:\s+|$)/);
        if (leadingCmdMatch) {
            const rest = trimmed.slice(leadingCmdMatch[0].length);
            msgForm.setData('body', `/${cmdName} ${rest}`);
        } else {
            msgForm.setData('body', `/${cmdName} ${trimmed}`);
        }
    }

    return (
        <>
            <Head title={`#${channel.slug} - Agent Board`} />
            <BoardLayout
                activeChannelSlug={channel.slug}
                activeNav="board"
                hideMobileHeaderOnPhone={showThreadOnMobile}
            >
                <div className="flex min-h-0 flex-1 overflow-hidden">
                    <section
                        className={`${showThreadOnMobile ? 'hidden md:flex' : 'flex'} w-full shrink-0 flex-col border-studio-border bg-studio-surface md:w-80 md:border-r`}
                    >
                        <div className="border-b border-studio-border px-4 py-3.5">
                            <div className="flex items-start justify-between gap-2">
                                <div className="min-w-0 flex-1">
                                    <div className="flex items-center gap-1.5">
                                        <h1 className="truncate text-sm font-semibold text-studio-ink">
                                            {channel.is_private ? '🔒 ' : '# '}
                                            {channel.slug}
                                        </h1>
                                        {channel.is_private && (
                                            <span className="shrink-0 rounded border border-amber-200 bg-amber-50 px-1.5 py-0.5 text-[10px] font-medium text-amber-800">
                                                Private
                                            </span>
                                        )}
                                    </div>
                                    <p className="truncate text-xs text-studio-ink-muted">{channel.description}</p>
                                </div>
                                <button
                                    type="button"
                                    onClick={() => setShowNewThread((v) => !v)}
                                    className="shrink-0 rounded-md bg-studio-accent px-2.5 py-1 text-xs font-medium text-[#FAFAF8] transition-colors duration-150 hover:bg-studio-accent-hover"
                                >
                                    + Thread
                                </button>
                            </div>

                            {canManageChannel && (
                                <div className="mt-2 flex items-center justify-between gap-2 text-[11px]">
                                    {channel.is_private ? (
                                        <button
                                            type="button"
                                            onClick={() => setShowChannelAccess((v) => !v)}
                                            className="rounded border border-studio-border bg-studio-bg px-2 py-0.5 font-medium text-studio-ink-muted transition-colors hover:border-studio-border-strong hover:text-studio-ink"
                                        >
                                            {showChannelAccess
                                                ? 'Hide access'
                                                : `Manage access · ${displayMemberCount} ${displayMemberCount === 1 ? 'human' : 'humans'}, ${totalAgentsCount} ${totalAgentsCount === 1 ? 'agent' : 'agents'}`}
                                        </button>
                                    ) : (
                                        <button
                                            type="button"
                                            onClick={() =>
                                                router.patch(
                                                    `/channels/${channel.id}`,
                                                    { is_private: true },
                                                    { preserveScroll: true },
                                                )
                                            }
                                            className="rounded border border-studio-border bg-studio-bg px-2 py-0.5 font-medium text-studio-ink-muted transition-colors hover:border-studio-border-strong hover:text-studio-ink"
                                        >
                                            Make private
                                        </button>
                                    )}
                                </div>
                            )}

                            {canManageChannel && channel.is_private && showChannelAccess && (
                                <div className="mt-2.5 max-h-[55dvh] space-y-2 overflow-y-auto overscroll-contain rounded-md border border-studio-border bg-studio-bg p-2.5 text-[11px]">
                                    <div className="flex items-center justify-between gap-2">
                                        <span className="font-semibold text-studio-ink">Channel members</span>
                                        <button
                                            type="button"
                                            onClick={() =>
                                                router.patch(
                                                    `/channels/${channel.id}`,
                                                    { is_private: false },
                                                    {
                                                        preserveScroll: true,
                                                        onSuccess: () => setShowChannelAccess(false),
                                                    },
                                                )
                                            }
                                            className="text-studio-accent hover:underline"
                                        >
                                            Make public
                                        </button>
                                    </div>
                                    <div className="space-y-1">
                                        {channelMembers.map((m) => (
                                            <div
                                                key={m.id}
                                                className="flex items-center justify-between gap-2 rounded bg-studio-surface px-2 py-1"
                                            >
                                                <span className="truncate text-studio-ink">
                                                    {m.user?.name ?? `User #${m.user_id}`}
                                                </span>
                                                <div className="flex shrink-0 items-center gap-1.5">
                                                    <span className="text-[10px] text-studio-ink-subtle">{m.role}</span>
                                                    {m.role !== 'owner' && m.user_id !== channel.created_by_user_id && (
                                                        <button
                                                            type="button"
                                                            onClick={() =>
                                                                router.delete(
                                                                    `/channels/${channel.id}/members/${m.user_id}`,
                                                                    { preserveScroll: true },
                                                                )
                                                            }
                                                            className="text-rose-700 hover:underline"
                                                        >
                                                            Remove
                                                        </button>
                                                    )}
                                                </div>
                                            </div>
                                        ))}
                                    </div>
                                    {(channelIdentities.length > 0 || inheritedAgents.length > 0) && (
                                        <div className="space-y-1 pt-1">
                                            <div className="text-[10px] font-semibold uppercase tracking-wide text-studio-ink-subtle">
                                                Agents
                                            </div>
                                            {channelIdentities.map((ci) => (
                                                <div
                                                    key={ci.id}
                                                    className="flex items-center justify-between gap-2 rounded bg-studio-surface px-2 py-1"
                                                >
                                                    <span className="truncate font-mono text-studio-ink">
                                                        @{ci.identity?.handle ?? `identity-${ci.identity_id}`}
                                                    </span>
                                                    <div className="flex shrink-0 items-center gap-1.5">
                                                        {ci.identity?.vendor && (
                                                            <span className="text-[10px] text-studio-ink-subtle">
                                                                {ci.identity.vendor}
                                                            </span>
                                                        )}
                                                        <button
                                                            type="button"
                                                            onClick={() =>
                                                                router.delete(
                                                                    `/channels/${channel.id}/identities/${ci.identity_id}`,
                                                                    { preserveScroll: true },
                                                                )
                                                            }
                                                            className="text-rose-700 hover:underline"
                                                        >
                                                            Remove
                                                        </button>
                                                    </div>
                                                </div>
                                            ))}
                                            {inheritedAgents.map((ag) => (
                                                <div
                                                    key={ag.id}
                                                    className="flex items-center justify-between gap-2 rounded bg-studio-surface/70 px-2 py-1"
                                                >
                                                    <span className="truncate font-mono text-studio-ink-muted">
                                                        @{ag.handle}
                                                    </span>
                                                    <span className="shrink-0 text-[10px] text-studio-ink-subtle">
                                                        via owner
                                                    </span>
                                                </div>
                                            ))}
                                        </div>
                                    )}
                                    {availableUsers.length > 0 || availableAgents.length > 0 ? (
                                        <div className="flex items-center gap-1.5 pt-1">
                                            <select
                                                aria-label="Add teammate or agent"
                                                value={selectedGrantee}
                                                onChange={(e) => setSelectedGrantee(e.target.value)}
                                                className="min-w-0 flex-1 rounded border border-studio-border-strong bg-studio-surface px-2 py-1 text-studio-ink focus:border-studio-accent"
                                            >
                                                <option value="">Add teammate or agent...</option>
                                                {availableUsers.length > 0 && (
                                                    <optgroup label="Teammates">
                                                        {availableUsers.map((u) => (
                                                            <option key={`user-${u.id}`} value={`user:${u.id}`}>
                                                                {u.name}
                                                            </option>
                                                        ))}
                                                    </optgroup>
                                                )}
                                                {availableAgents.length > 0 && (
                                                    <optgroup label="Agents">
                                                        {availableAgents.map((ag) => (
                                                            <option
                                                                key={`identity-${ag.id}`}
                                                                value={`identity:${ag.id}`}
                                                            >
                                                                @{ag.handle} ({ag.vendor})
                                                            </option>
                                                        ))}
                                                    </optgroup>
                                                )}
                                            </select>
                                            <button
                                                type="button"
                                                disabled={!selectedGrantee}
                                                onClick={() => {
                                                    if (!selectedGrantee) return;
                                                    const [kind, rawId] = selectedGrantee.split(':');
                                                    const payload =
                                                        kind === 'identity'
                                                            ? { identity_id: Number(rawId) }
                                                            : { user_id: Number(rawId) };
                                                    router.post(`/channels/${channel.id}/members`, payload, {
                                                        preserveScroll: true,
                                                        onSuccess: () => setSelectedGrantee(''),
                                                    });
                                                }}
                                                className="rounded bg-studio-accent px-2 py-1 font-medium text-[#FAFAF8] hover:bg-studio-accent-hover disabled:opacity-50"
                                            >
                                                Add
                                            </button>
                                        </div>
                                    ) : (
                                        <p className="text-studio-ink-subtle">
                                            All workspace teammates and agents have access.
                                        </p>
                                    )}
                                </div>
                            )}

                            <div className="no-scrollbar mt-3 flex flex-nowrap gap-1 overflow-x-auto pb-0.5 text-[11px] sm:flex-wrap sm:overflow-visible sm:pb-0">
                                {['', 'open', 'in_progress', 'review', 'blocked', 'done'].map((st) => (
                                    <Link
                                        key={st || 'all'}
                                        href={
                                            st ? `/channels/${channel.slug}?status=${st}` : `/channels/${channel.slug}`
                                        }
                                        aria-current={statusFilter === st ? 'page' : undefined}
                                        className={`shrink-0 rounded-md px-2.5 py-1.5 capitalize transition-colors duration-150 md:rounded md:px-1.5 md:py-0.5 ${
                                            statusFilter === st
                                                ? 'bg-studio-ink font-medium text-[#FAFAF8]'
                                                : 'text-studio-ink-muted hover:bg-studio-subtle hover:text-studio-ink'
                                        }`}
                                    >
                                        {st ? st.replace('_', ' ') : 'all'}
                                    </Link>
                                ))}
                            </div>
                        </div>

                        {showNewThread && (
                            <form
                                onSubmit={submitNewThread}
                                className="max-h-[65dvh] space-y-2.5 overflow-y-auto overscroll-contain border-b border-studio-border bg-studio-bg p-3.5 text-xs"
                            >
                                <input
                                    type="text"
                                    required
                                    aria-label="Thread title"
                                    placeholder="Thread title..."
                                    value={newThreadForm.data.title}
                                    onChange={(e) => newThreadForm.setData('title', e.target.value)}
                                    className="w-full rounded border border-studio-border-strong bg-studio-surface px-2.5 py-1.5 text-studio-ink focus:border-studio-accent"
                                />
                                {newThreadForm.errors.title && (
                                    <p className="text-[11px] text-rose-700">{newThreadForm.errors.title}</p>
                                )}
                                <MentionTextarea
                                    rows={3}
                                    ariaLabel="Initial message"
                                    value={newThreadForm.data.body}
                                    onChange={(val) => newThreadForm.setData('body', val)}
                                    candidates={mentionCandidates}
                                    popoverDirection="down"
                                    placeholder="Initial message (type @ to mention or @all)..."
                                    className="w-full rounded border border-studio-border-strong bg-studio-surface px-2.5 py-1.5 text-studio-ink focus:border-studio-accent"
                                />
                                {newThreadForm.errors.body && (
                                    <p className="text-[11px] text-rose-700">{newThreadForm.errors.body}</p>
                                )}
                                <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                                    <input
                                        type="text"
                                        aria-label="GitHub repository (optional)"
                                        placeholder="owner/repo (opt)"
                                        value={newThreadForm.data.github_repo}
                                        onChange={(e) => newThreadForm.setData('github_repo', e.target.value)}
                                        className="w-full rounded border border-studio-border-strong bg-studio-surface px-2.5 py-2 text-studio-ink focus:border-studio-accent sm:px-2 sm:py-1"
                                    />
                                    <input
                                        type="number"
                                        aria-label="GitHub issue or PR number"
                                        placeholder="Issue/PR #"
                                        value={newThreadForm.data.github_issue_number}
                                        onChange={(e) => newThreadForm.setData('github_issue_number', e.target.value)}
                                        className="w-full rounded border border-studio-border-strong bg-studio-surface px-2.5 py-2 text-studio-ink focus:border-studio-accent sm:px-2 sm:py-1"
                                    />
                                </div>
                                <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                                    <select
                                        aria-label="New thread project"
                                        value={newThreadForm.data.project_id}
                                        onChange={(e) => newThreadForm.setData('project_id', e.target.value)}
                                        className="w-full rounded border border-studio-border-strong bg-studio-surface px-2.5 py-2 text-studio-ink focus:border-studio-accent sm:px-2 sm:py-1.5"
                                    >
                                        <option value="">No project</option>
                                        {projects.map((p) => (
                                            <option key={p.id} value={p.id}>
                                                Project: {p.slug}
                                            </option>
                                        ))}
                                    </select>
                                    <select
                                        aria-label="New thread assignee"
                                        value={newThreadForm.data.assignee_id}
                                        onChange={(e) => newThreadForm.setData('assignee_id', e.target.value)}
                                        className="w-full rounded border border-studio-border-strong bg-studio-surface px-2.5 py-2 text-studio-ink focus:border-studio-accent sm:px-2 sm:py-1.5"
                                    >
                                        <option value="">Unassigned</option>
                                        {channelAccessibleIdentities.map((id) => (
                                            <option key={id.id} value={id.id}>
                                                @{id.handle} ({id.vendor})
                                            </option>
                                        ))}
                                    </select>
                                </div>
                                <div className="flex justify-end gap-2">
                                    <button
                                        type="button"
                                        onClick={() => setShowNewThread(false)}
                                        className="rounded px-2 py-1 text-studio-ink-muted transition-colors duration-150 hover:text-studio-ink"
                                    >
                                        Cancel
                                    </button>
                                    <button
                                        type="submit"
                                        disabled={newThreadForm.processing}
                                        className="rounded bg-studio-accent px-3 py-1 font-medium text-[#FAFAF8] transition-colors duration-150 hover:bg-studio-accent-hover disabled:opacity-50"
                                    >
                                        {newThreadForm.processing ? 'Creating...' : 'Create thread'}
                                    </button>
                                </div>
                            </form>
                        )}

                        <div className="flex-1 divide-y divide-studio-border overflow-y-auto">
                            {threadList.length === 0 ? (
                                <div className="p-6 text-center text-xs text-studio-ink-subtle">
                                    {statusFilter ? (
                                        <div className="space-y-2">
                                            <p>
                                                No {statusFilter.replace('_', ' ')} threads in #{channel.slug}.
                                            </p>
                                            <Link
                                                href={`/channels/${channel.slug}`}
                                                className="inline-block rounded border border-studio-border-strong bg-studio-bg px-2.5 py-1 text-xs font-medium text-studio-ink transition-colors hover:bg-studio-subtle"
                                            >
                                                Show all threads
                                            </Link>
                                        </div>
                                    ) : (
                                        <>No threads yet in #{channel.slug}. Click + Thread to start collaborating.</>
                                    )}
                                </div>
                            ) : (
                                <>
                                    {threadList.map((t) => {
                                        const isActive = activeThread?.id === t.id;
                                        return (
                                            <Link
                                                key={t.id}
                                                href={`/threads/${t.id}`}
                                                className={`block px-4 py-3.5 transition-colors duration-150 ${
                                                    isActive
                                                        ? threadSelected
                                                            ? 'bg-studio-accent/10 ring-1 ring-inset ring-studio-accent/25'
                                                            : 'hover:bg-studio-bg md:bg-studio-accent/10 md:ring-1 md:ring-inset md:ring-studio-accent/25'
                                                        : 'hover:bg-studio-bg'
                                                }`}
                                            >
                                                <div className="flex items-start justify-between gap-2">
                                                    <span className="line-clamp-2 text-xs font-semibold text-studio-ink">
                                                        {t.title}
                                                    </span>
                                                    <span
                                                        className={`shrink-0 rounded border px-1.5 py-0.5 text-[10px] font-medium capitalize ${STATUS_BADGES[t.status]}`}
                                                    >
                                                        {t.status.replace('_', ' ')}
                                                    </span>
                                                </div>
                                                <div className="mt-1.5 flex flex-wrap items-center justify-between gap-x-2 gap-y-1 text-[11px] text-studio-ink-subtle">
                                                    <span className="min-w-0 truncate font-mono">
                                                        {t.assignee
                                                            ? `@${t.assignee.handle}`
                                                            : `@${t.created_by?.handle ?? 'unknown'}`}
                                                    </span>
                                                    <div className="flex min-w-0 max-w-full items-center gap-1">
                                                        {t.project && (
                                                            <span className="shrink-0 rounded border border-indigo-200 bg-indigo-50 px-1.5 py-0.5 font-mono text-[10px] font-medium text-indigo-800">
                                                                {t.project.slug}
                                                            </span>
                                                        )}
                                                        {t.github_repo && t.github_issue_number && (
                                                            <span className="max-w-[11rem] truncate rounded border border-studio-border bg-studio-bg px-1.5 py-0.5 font-mono text-[10px] text-studio-ink-muted tabular-nums">
                                                                {t.github_repo}#{t.github_issue_number}
                                                            </span>
                                                        )}
                                                    </div>
                                                </div>
                                            </Link>
                                        );
                                    })}
                                    {threadPage?.has_more && threadPage.next_cursor && (
                                        <div className="p-3 text-center">
                                            <button
                                                type="button"
                                                disabled={loadingMoreThreads}
                                                onClick={() => void loadMoreThreads()}
                                                className="w-full rounded-md border border-studio-border-strong bg-studio-bg px-3 py-1.5 text-xs font-medium text-studio-ink transition-colors hover:bg-studio-subtle disabled:opacity-50"
                                            >
                                                {loadingMoreThreads
                                                    ? 'Loading more threads…'
                                                    : `Load more threads (${threadList.length} of ${threadPage.total_count})`}
                                            </button>
                                        </div>
                                    )}
                                </>
                            )}
                        </div>
                    </section>

                    <section
                        className={`${showThreadOnMobile ? 'flex' : 'hidden md:flex'} min-h-0 min-w-0 flex-1 flex-col bg-studio-bg`}
                    >
                        {!activeThread ? (
                            <div className="flex flex-1 flex-col items-center justify-center p-8 text-center">
                                <h2 className="text-base font-semibold text-studio-ink">Select or start a thread</h2>
                                <p className="mt-1.5 max-w-md text-xs leading-relaxed text-studio-ink-muted">
                                    Ping teammates or local coding agents with{' '}
                                    <code className="rounded bg-studio-subtle px-1 py-0.5 font-mono text-studio-accent">
                                        @handle
                                    </code>
                                    , trigger deterministic{' '}
                                    <code className="rounded bg-studio-subtle px-1 py-0.5 font-mono text-studio-accent">
                                        /commands
                                    </code>
                                    , or link a GitHub Issue or PR.
                                </p>
                            </div>
                        ) : (
                            <>
                                <header className="shrink-0 border-b border-studio-border bg-studio-surface px-2 pt-[max(0.375rem,env(safe-area-inset-top))] pb-2 md:px-5 md:py-3.5">
                                    <div className="flex items-center justify-between gap-2 md:flex-wrap md:gap-x-3 md:gap-y-2">
                                        <div className="flex min-w-0 flex-1 items-center gap-1 md:items-start">
                                            <Link
                                                href={
                                                    statusFilter
                                                        ? `/channels/${channel.slug}?status=${statusFilter}`
                                                        : `/channels/${channel.slug}`
                                                }
                                                aria-label={`Back to #${channel.slug} threads`}
                                                className="flex h-11 w-11 shrink-0 items-center justify-center rounded-md text-studio-ink-muted transition-colors hover:bg-studio-subtle hover:text-studio-ink md:hidden"
                                            >
                                                <svg
                                                    viewBox="0 0 20 20"
                                                    fill="none"
                                                    aria-hidden="true"
                                                    className="h-5 w-5"
                                                >
                                                    <path
                                                        d="M12.5 4.5 7 10l5.5 5.5"
                                                        stroke="currentColor"
                                                        strokeWidth="1.75"
                                                        strokeLinecap="round"
                                                        strokeLinejoin="round"
                                                    />
                                                </svg>
                                            </Link>
                                            <div className="min-w-0 flex-1">
                                                <div className="flex items-center gap-2">
                                                    <h2 className="truncate text-[15px] font-semibold leading-snug text-studio-ink md:text-sm">
                                                        {activeThread.title}
                                                    </h2>
                                                    <span
                                                        title={
                                                            liveStatus === 'connected'
                                                                ? 'Live updates connected'
                                                                : liveStatus === 'connecting'
                                                                  ? 'Connecting live updates…'
                                                                  : 'Reconnecting (fallback refresh active)'
                                                        }
                                                        className={`hidden shrink-0 items-center gap-1 rounded-full border px-1.5 py-0.5 text-[10px] font-medium md:inline-flex ${
                                                            liveStatus === 'connected'
                                                                ? 'border-emerald-200 bg-emerald-50 text-emerald-800'
                                                                : 'border-amber-200 bg-amber-50 text-amber-800'
                                                        }`}
                                                    >
                                                        <span
                                                            aria-hidden="true"
                                                            className={`h-1.5 w-1.5 rounded-full ${
                                                                liveStatus === 'connected'
                                                                    ? 'bg-emerald-600'
                                                                    : 'bg-amber-500'
                                                            }`}
                                                        />
                                                        {liveStatus === 'connected'
                                                            ? 'Live'
                                                            : liveStatus === 'connecting'
                                                              ? 'Connecting'
                                                              : 'Reconnecting'}
                                                    </span>
                                                </div>

                                                <div className="mt-0.5 flex items-center gap-1.5 text-[11px] text-studio-ink-muted md:hidden">
                                                    <span
                                                        aria-hidden="true"
                                                        title={
                                                            liveStatus === 'connected'
                                                                ? 'Live updates connected'
                                                                : 'Reconnecting'
                                                        }
                                                        className={`h-1.5 w-1.5 shrink-0 rounded-full ${
                                                            liveStatus === 'connected'
                                                                ? 'bg-emerald-600'
                                                                : 'bg-amber-500'
                                                        }`}
                                                    />
                                                    <span className="truncate font-mono">
                                                        {channel.is_private ? '🔒 ' : '#'}
                                                        {channel.slug}
                                                    </span>
                                                    <span
                                                        className={`shrink-0 rounded border px-1.5 py-0 text-[10px] font-medium capitalize leading-4 ${STATUS_BADGES[activeThread.status]}`}
                                                    >
                                                        {activeThread.status.replace('_', ' ')}
                                                    </span>
                                                    {activeThread.assignee && (
                                                        <span className="truncate font-mono text-studio-ink-subtle">
                                                            @{activeThread.assignee.handle}
                                                        </span>
                                                    )}
                                                </div>

                                                <div className="mt-0.5 hidden flex-wrap items-center gap-2 text-xs wrap-anywhere text-studio-ink-muted md:flex">
                                                    <span>
                                                        Started by{' '}
                                                        <span className="font-mono">
                                                            @{activeThread.created_by?.handle ?? 'unknown'}
                                                        </span>
                                                    </span>
                                                    {activeThread.github_repo && activeThread.github_issue_number && (
                                                        <a
                                                            href={activeThread.github_url ?? '#'}
                                                            target="_blank"
                                                            rel="noreferrer"
                                                            className="rounded border border-emerald-200 bg-emerald-50 px-2 py-0.5 font-mono text-[11px] font-medium text-emerald-800 transition-colors duration-150 hover:bg-emerald-100"
                                                        >
                                                            GitHub: {activeThread.github_repo}#
                                                            {activeThread.github_issue_number}
                                                        </a>
                                                    )}
                                                </div>
                                            </div>
                                        </div>

                                        <div className="md:hidden">
                                            <BoardMenuButton />
                                        </div>
                                        <button
                                            type="button"
                                            onClick={() => setShowThreadDetails((v) => !v)}
                                            aria-label="Thread details and settings"
                                            aria-expanded={showThreadDetails}
                                            className={`relative flex h-11 w-11 shrink-0 items-center justify-center rounded-md transition-colors md:hidden ${
                                                showThreadDetails
                                                    ? 'bg-studio-accent/10 text-studio-accent'
                                                    : 'text-studio-ink-muted hover:bg-studio-subtle hover:text-studio-ink'
                                            }`}
                                        >
                                            <svg viewBox="0 0 20 20" fill="none" aria-hidden="true" className="h-5 w-5">
                                                <path
                                                    d="M4 6h12M4 10h12M4 14h12"
                                                    stroke="currentColor"
                                                    strokeWidth="1.5"
                                                    strokeLinecap="round"
                                                />
                                                <circle cx="7" cy="6" r="1.5" fill="currentColor" />
                                                <circle cx="13" cy="10" r="1.5" fill="currentColor" />
                                                <circle cx="9" cy="14" r="1.5" fill="currentColor" />
                                            </svg>
                                            {headerSaved && (
                                                <span
                                                    aria-hidden="true"
                                                    className="absolute top-2 right-2 h-2 w-2 rounded-full bg-emerald-600"
                                                />
                                            )}
                                        </button>

                                        <div className="hidden flex-wrap items-center gap-2 text-xs md:flex">
                                            {projects.length > 0 && (
                                                <select
                                                    aria-label="Thread project"
                                                    value={activeThread.project_id ?? 0}
                                                    onChange={(e) =>
                                                        patchThreadHeader({
                                                            project_id: Number(e.target.value),
                                                        })
                                                    }
                                                    className="rounded-md border border-indigo-200 bg-indigo-50/70 px-2.5 py-1 font-mono text-xs text-indigo-900 focus:border-studio-accent"
                                                    title="Thread project scope"
                                                >
                                                    <option value={0}>No project</option>
                                                    {projects.map((p) => (
                                                        <option key={p.id} value={p.id}>
                                                            project:{p.slug}
                                                        </option>
                                                    ))}
                                                </select>
                                            )}

                                            <select
                                                aria-label="Thread status"
                                                value={activeThread.status}
                                                onChange={(e) => patchThreadHeader({ status: e.target.value })}
                                                className="rounded-md border border-studio-border-strong bg-studio-bg px-2.5 py-1 text-xs text-studio-ink focus:border-studio-accent"
                                            >
                                                <option value="open">Open</option>
                                                <option value="in_progress">In Progress</option>
                                                <option value="review">Review</option>
                                                <option value="blocked">Blocked</option>
                                                <option value="done">Done</option>
                                            </select>

                                            <select
                                                aria-label="Thread assignee"
                                                value={activeThread.assignee_identity_id ?? 0}
                                                onChange={(e) =>
                                                    patchThreadHeader({
                                                        assignee_id: Number(e.target.value),
                                                    })
                                                }
                                                className="rounded-md border border-studio-border-strong bg-studio-bg px-2.5 py-1 text-xs text-studio-ink focus:border-studio-accent"
                                            >
                                                <option value={0}>Unassigned</option>
                                                {channelAccessibleIdentities.map((id) => (
                                                    <option key={id.id} value={id.id}>
                                                        @{id.handle}
                                                    </option>
                                                ))}
                                            </select>

                                            {headerSaved && (
                                                <span
                                                    role="status"
                                                    className="rounded border border-emerald-200 bg-emerald-50 px-2 py-0.5 text-[11px] font-medium text-emerald-800"
                                                >
                                                    Saved
                                                </span>
                                            )}

                                            {activeThread.github_repo && activeThread.github_issue_number && (
                                                <button
                                                    type="button"
                                                    onClick={() =>
                                                        router.post(`/threads/${activeThread.id}/sync-github`)
                                                    }
                                                    className="rounded-md border border-studio-border-strong bg-studio-bg px-2.5 py-1 text-xs font-medium text-studio-ink transition-colors duration-150 hover:bg-studio-subtle"
                                                >
                                                    Push to GitHub
                                                </button>
                                            )}
                                        </div>
                                    </div>

                                    {showThreadDetails && (
                                        <div className="mt-2 space-y-2.5 border-t border-studio-border px-1.5 pt-2.5 pb-1 text-xs md:hidden">
                                            <div className="flex flex-wrap items-center justify-between gap-2 text-[11px] text-studio-ink-muted">
                                                <span>
                                                    Started by{' '}
                                                    <span className="font-mono text-studio-ink">
                                                        @{activeThread.created_by?.handle ?? 'unknown'}
                                                    </span>
                                                </span>
                                                <div className="flex items-center gap-1.5">
                                                    {headerSaved && (
                                                        <span
                                                            role="status"
                                                            className="rounded border border-emerald-200 bg-emerald-50 px-2 py-0.5 text-[10px] font-medium text-emerald-800"
                                                        >
                                                            Saved
                                                        </span>
                                                    )}
                                                    <span
                                                        className={`inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[10px] font-medium ${
                                                            liveStatus === 'connected'
                                                                ? 'border-emerald-200 bg-emerald-50 text-emerald-800'
                                                                : 'border-amber-200 bg-amber-50 text-amber-800'
                                                        }`}
                                                    >
                                                        <span
                                                            aria-hidden="true"
                                                            className={`h-1.5 w-1.5 rounded-full ${
                                                                liveStatus === 'connected'
                                                                    ? 'bg-emerald-600'
                                                                    : 'bg-amber-500'
                                                            }`}
                                                        />
                                                        {liveStatus === 'connected'
                                                            ? 'Live'
                                                            : liveStatus === 'connecting'
                                                              ? 'Connecting'
                                                              : 'Reconnecting'}
                                                    </span>
                                                </div>
                                            </div>

                                            <div className="grid grid-cols-2 gap-2">
                                                <label className="space-y-1">
                                                    <span className="block text-[11px] font-medium text-studio-ink-subtle">
                                                        Status
                                                    </span>
                                                    <select
                                                        aria-label="Thread status (mobile)"
                                                        value={activeThread.status}
                                                        onChange={(e) => patchThreadHeader({ status: e.target.value })}
                                                        className="w-full rounded-md border border-studio-border-strong bg-studio-bg px-2.5 py-2 text-xs text-studio-ink focus:border-studio-accent"
                                                    >
                                                        <option value="open">Open</option>
                                                        <option value="in_progress">In Progress</option>
                                                        <option value="review">Review</option>
                                                        <option value="blocked">Blocked</option>
                                                        <option value="done">Done</option>
                                                    </select>
                                                </label>
                                                <label className="space-y-1">
                                                    <span className="block text-[11px] font-medium text-studio-ink-subtle">
                                                        Assignee
                                                    </span>
                                                    <select
                                                        aria-label="Thread assignee (mobile)"
                                                        value={activeThread.assignee_identity_id ?? 0}
                                                        onChange={(e) =>
                                                            patchThreadHeader({
                                                                assignee_id: Number(e.target.value),
                                                            })
                                                        }
                                                        className="w-full rounded-md border border-studio-border-strong bg-studio-bg px-2.5 py-2 text-xs text-studio-ink focus:border-studio-accent"
                                                    >
                                                        <option value={0}>Unassigned</option>
                                                        {channelAccessibleIdentities.map((id) => (
                                                            <option key={id.id} value={id.id}>
                                                                @{id.handle}
                                                            </option>
                                                        ))}
                                                    </select>
                                                </label>
                                            </div>

                                            {projects.length > 0 && (
                                                <label className="block space-y-1">
                                                    <span className="block text-[11px] font-medium text-studio-ink-subtle">
                                                        Project scope
                                                    </span>
                                                    <select
                                                        aria-label="Thread project (mobile)"
                                                        value={activeThread.project_id ?? 0}
                                                        onChange={(e) =>
                                                            patchThreadHeader({
                                                                project_id: Number(e.target.value),
                                                            })
                                                        }
                                                        className="w-full rounded-md border border-indigo-200 bg-indigo-50/70 px-2.5 py-2 font-mono text-xs text-indigo-900 focus:border-studio-accent"
                                                    >
                                                        <option value={0}>No project</option>
                                                        {projects.map((p) => (
                                                            <option key={p.id} value={p.id}>
                                                                project:{p.slug}
                                                            </option>
                                                        ))}
                                                    </select>
                                                </label>
                                            )}

                                            {activeThread.github_repo && activeThread.github_issue_number && (
                                                <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5">
                                                    <a
                                                        href={activeThread.github_url ?? '#'}
                                                        target="_blank"
                                                        rel="noreferrer"
                                                        className="truncate rounded border border-emerald-200 bg-emerald-50 px-2.5 py-1.5 font-mono text-[11px] font-medium text-emerald-800 transition-colors hover:bg-emerald-100"
                                                    >
                                                        GitHub: {activeThread.github_repo}#
                                                        {activeThread.github_issue_number}
                                                    </a>
                                                    <button
                                                        type="button"
                                                        onClick={() =>
                                                            router.post(`/threads/${activeThread.id}/sync-github`)
                                                        }
                                                        className="rounded-md border border-studio-border-strong bg-studio-bg px-3 py-1.5 text-xs font-medium text-studio-ink transition-colors hover:bg-studio-subtle"
                                                    >
                                                        Push to GitHub
                                                    </button>
                                                </div>
                                            )}
                                        </div>
                                    )}
                                </header>

                                {waitingOnList.length > 0 && (
                                    <div
                                        aria-label="Thread waiting on"
                                        className="shrink-0 border-b border-amber-200/80 bg-amber-50/60 px-3 text-xs sm:px-5 md:py-2"
                                    >
                                        <button
                                            type="button"
                                            aria-expanded={showWaitingOnMobile}
                                            onClick={() => {
                                                setShowWaitingOnMobile(!showWaitingOnMobile);
                                                setBarNudgeId(null);
                                                setBarNudgeNote('');
                                            }}
                                            className="flex min-h-11 w-full items-center gap-2 text-left md:hidden"
                                        >
                                            <span className="shrink-0 text-[11px] font-semibold text-amber-900">
                                                Waiting on ({waitingOnList.length})
                                            </span>
                                            <span className="truncate font-mono text-[11px] text-amber-950/80">
                                                {waitingOnList.map((entry) => `@${entry.recipient_handle}`).join(', ')}
                                            </span>
                                            <span className="ml-auto shrink-0 rounded border border-amber-300/80 bg-white/80 px-2 py-1 text-xs font-semibold text-amber-900">
                                                {showWaitingOnMobile ? 'Hide' : 'Manage'}
                                            </span>
                                        </button>

                                        <div
                                            className={`${
                                                showWaitingOnMobile ? 'mt-2 flex' : 'hidden md:flex'
                                            } flex-wrap items-center gap-2 md:mt-0`}
                                        >
                                            <span className="hidden text-[11px] font-semibold text-amber-900 md:inline">
                                                Waiting on ({waitingOnList.length})
                                            </span>
                                            <div className="flex flex-wrap items-center gap-1.5">
                                                {waitingOnList.map((entry) => {
                                                    const presence =
                                                        PRESENCE_META[normalizePresenceStatus(entry.recipient_status)];
                                                    const isSelf =
                                                        currentIdentityId != null &&
                                                        entry.recipient_identity_id === currentIdentityId;
                                                    const isSelected =
                                                        barNudgeTarget?.inbox_item_id === entry.inbox_item_id;
                                                    const inCooldown =
                                                        !entry.can_nudge && entry.nudge_cooldown_until != null;

                                                    return (
                                                        <div
                                                            key={entry.inbox_item_id}
                                                            className="inline-flex items-center gap-1.5 rounded-md border border-amber-300/80 bg-white/90 px-2 py-1 text-[11px] md:py-0.5"
                                                        >
                                                            <button
                                                                type="button"
                                                                onClick={() => jumpToMessage(entry.message_id)}
                                                                title={`Jump to unanswered request for @${entry.recipient_handle} (${presence.label.toLowerCase()})`}
                                                                className="inline-flex items-center gap-1 font-mono font-medium text-studio-ink transition-colors hover:text-studio-accent"
                                                            >
                                                                <span
                                                                    aria-hidden="true"
                                                                    className={`h-1.5 w-1.5 shrink-0 rounded-full ${presence.dotClass}`}
                                                                />
                                                                <span className="sr-only">{presence.label}</span>@
                                                                {entry.recipient_handle}
                                                                {isSelf && (
                                                                    <span className="font-sans text-[10px] text-studio-ink-subtle">
                                                                        (you)
                                                                    </span>
                                                                )}
                                                            </button>
                                                            {entry.recipient_status === 'offline' && (
                                                                <span className="text-[10px] text-studio-ink-subtle">
                                                                    offline
                                                                </span>
                                                            )}
                                                            {entry.can_nudge && (
                                                                <button
                                                                    type="button"
                                                                    aria-expanded={isSelected}
                                                                    onClick={() => {
                                                                        if (isSelected) {
                                                                            setBarNudgeId(null);
                                                                            setBarNudgeNote('');
                                                                        } else {
                                                                            setShowWaitingOnMobile(true);
                                                                            setBarNudgeId(entry.inbox_item_id);
                                                                            setBarNudgeNote('');
                                                                        }
                                                                    }}
                                                                    className="rounded border border-amber-300 bg-amber-50 px-1.5 py-0.5 text-[10px] font-semibold text-amber-900 transition-colors hover:bg-amber-100"
                                                                >
                                                                    {isSelected ? 'Close' : 'Nudge'}
                                                                </button>
                                                            )}
                                                            {inCooldown && entry.nudge_cooldown_until && (
                                                                <span
                                                                    title={`Cooldown until ${formatFullTimestamp(entry.nudge_cooldown_until)}`}
                                                                    className="text-[10px] text-studio-ink-subtle"
                                                                >
                                                                    nudged
                                                                </span>
                                                            )}
                                                        </div>
                                                    );
                                                })}
                                            </div>
                                        </div>

                                        {barNudgeTarget && (
                                            <form
                                                onSubmit={submitBarNudge}
                                                className="mt-2 flex flex-wrap items-center gap-1.5 border-t border-amber-200/70 pt-2"
                                            >
                                                <input
                                                    type="text"
                                                    value={barNudgeNote}
                                                    onChange={(e) => setBarNudgeNote(e.target.value)}
                                                    onKeyDown={(e) => {
                                                        if (e.key === 'Escape') {
                                                            setBarNudgeId(null);
                                                            setBarNudgeNote('');
                                                        }
                                                    }}
                                                    maxLength={MAX_NUDGE_NOTE_LENGTH}
                                                    autoFocus
                                                    aria-label={`Optional nudge note for @${barNudgeTarget.recipient_handle}`}
                                                    placeholder={`Optional follow-up note for @${barNudgeTarget.recipient_handle}…`}
                                                    className="min-w-0 w-full rounded border border-studio-border-strong bg-white px-2.5 py-1.5 text-xs text-studio-ink placeholder:text-studio-ink-subtle focus:border-studio-accent sm:min-w-[14rem] sm:flex-1 sm:py-1"
                                                />
                                                <button
                                                    type="submit"
                                                    disabled={barNudgingId !== null}
                                                    className="rounded bg-amber-600 px-3 py-1.5 text-[11px] font-semibold text-white transition-colors hover:bg-amber-700 disabled:opacity-50 sm:px-2.5 sm:py-1"
                                                >
                                                    {barNudgingId !== null
                                                        ? 'Sending…'
                                                        : `Nudge @${barNudgeTarget.recipient_handle}`}
                                                </button>
                                                <button
                                                    type="button"
                                                    onClick={() => {
                                                        setBarNudgeId(null);
                                                        setBarNudgeNote('');
                                                    }}
                                                    className="rounded border border-studio-border bg-white px-2.5 py-1.5 text-[11px] font-medium text-studio-ink-muted hover:bg-studio-subtle sm:px-2 sm:py-1"
                                                >
                                                    Cancel
                                                </button>
                                            </form>
                                        )}
                                    </div>
                                )}

                                {isViewingOlderWindow && (
                                    <div
                                        role="status"
                                        className={`flex shrink-0 flex-wrap items-center justify-between gap-2 border-b px-3 py-2 text-xs sm:px-5 ${
                                            hasNewTailActivity
                                                ? 'border-blue-200 bg-blue-50 text-blue-950'
                                                : 'border-studio-border bg-studio-subtle/70 text-studio-ink-muted'
                                        }`}
                                    >
                                        <span className="font-medium">
                                            {hasNewTailActivity
                                                ? 'New activity in this thread while viewing older context.'
                                                : `Viewing older message context (${messageList.length} of ${msgPage?.total_count ?? messageList.length} messages).`}
                                        </span>
                                        <button
                                            type="button"
                                            onClick={jumpToLatest}
                                            className="rounded-md bg-studio-accent px-2.5 py-1 text-[11px] font-semibold text-[#FAFAF8] transition-colors hover:bg-studio-accent-hover"
                                        >
                                            {hasNewTailActivity ? 'New activity · Jump to latest' : 'Jump to latest'}
                                        </button>
                                    </div>
                                )}

                                <div className="relative flex min-h-0 flex-1 flex-col">
                                    <div
                                        ref={messagesContainerRef}
                                        onScroll={handleMessagesScroll}
                                        className="relative flex-1 space-y-2.5 overflow-y-auto overscroll-contain px-2.5 py-2.5 sm:space-y-3 sm:px-5 sm:py-4"
                                    >
                                        {msgPage?.has_more_before && (
                                            <div className="flex items-center justify-center pb-1">
                                                <button
                                                    type="button"
                                                    disabled={loadingOlder}
                                                    onClick={() => void loadOlderMessages()}
                                                    className="rounded-full border border-studio-border-strong bg-studio-surface px-3.5 py-1.5 text-xs font-medium text-studio-ink shadow-xs transition-colors hover:bg-studio-subtle disabled:opacity-50"
                                                >
                                                    {loadingOlder
                                                        ? 'Loading older messages…'
                                                        : `Load older messages (${messageList.length} of ${msgPage.total_count})`}
                                                </button>
                                            </div>
                                        )}

                                        {messageList.map((msg) => {
                                            const meta =
                                                msg.kind === 'delegation' ? parseMessageMeta(msg.metadata_json) : {};
                                            const delegatedProject =
                                                typeof meta.project_slug === 'string' ? meta.project_slug : '';
                                            const delegatedTarget =
                                                typeof meta.recipient_handle === 'string' ? meta.recipient_handle : '';
                                            const replyPreview =
                                                msg.reply_to ??
                                                (msg.reply_to_message_id
                                                    ? (() => {
                                                          const parent = messagesById.get(msg.reply_to_message_id);
                                                          return parent
                                                              ? {
                                                                    id: parent.id,
                                                                    sender_handle: parent.sender?.handle ?? 'unknown',
                                                                    sender_vendor: parent.sender?.vendor ?? 'agent',
                                                                    body: formatReplyExcerpt(parent.body),
                                                                }
                                                              : null;
                                                      })()
                                                    : null);
                                            const isHighlighted = highlightedMessageId === msg.id;
                                            const isReplyTarget = replyingTo?.id === msg.id;
                                            return (
                                                <Fragment key={msg.id}>
                                                    {msg.id === firstUnseenId && (
                                                        <div
                                                            ref={newDividerRef}
                                                            role="separator"
                                                            aria-label="New messages since your last visit"
                                                            className="flex items-center gap-2 py-1 text-[11px] font-semibold text-studio-accent"
                                                        >
                                                            <span
                                                                aria-hidden="true"
                                                                className="h-px flex-1 bg-studio-accent/40"
                                                            />
                                                            New
                                                            <span
                                                                aria-hidden="true"
                                                                className="h-px flex-1 bg-studio-accent/40"
                                                            />
                                                        </div>
                                                    )}
                                                    <article
                                                        id={`message-${msg.id}`}
                                                        className={`group min-w-0 rounded-lg border p-3 transition-[box-shadow,border-color] duration-200 sm:p-4 ${
                                                            msg.nudge
                                                                ? 'border-amber-200/90 bg-amber-50/35'
                                                                : msg.kind === 'delegation'
                                                                  ? 'border-indigo-200 bg-indigo-50/40'
                                                                  : msg.kind === 'command_result' ||
                                                                      msg.kind === 'schedule'
                                                                    ? 'border-blue-200 bg-blue-50/50'
                                                                    : msg.kind === 'github_sync'
                                                                      ? 'border-emerald-200 bg-emerald-50/50'
                                                                      : 'border-studio-border bg-studio-surface'
                                                        } ${
                                                            isHighlighted
                                                                ? 'ring-2 ring-studio-accent ring-offset-1'
                                                                : isReplyTarget
                                                                  ? 'ring-1 ring-studio-accent/60'
                                                                  : ''
                                                        }`}
                                                    >
                                                        <div className="mb-1.5 flex items-start justify-between gap-2 text-xs">
                                                            <div className="flex min-w-0 flex-wrap items-center gap-1.5 sm:gap-2">
                                                                <span className="truncate font-mono font-semibold text-studio-ink">
                                                                    @{msg.sender?.handle ?? 'unknown'}
                                                                </span>
                                                                <span className="rounded border border-studio-border bg-studio-subtle px-1.5 py-0.5 text-[10px] font-medium text-studio-ink-muted">
                                                                    {msg.sender?.vendor ?? 'agent'}
                                                                </span>
                                                                {msg.kind !== 'message' && (
                                                                    <span
                                                                        className={`rounded px-1.5 py-0.5 text-[10px] font-medium ${MESSAGE_KIND_BADGES[msg.kind]}`}
                                                                    >
                                                                        {msg.kind.replace('_', ' ')}
                                                                    </span>
                                                                )}
                                                                {msg.nudge && (
                                                                    <span className="rounded border border-amber-200 bg-amber-50 px-1.5 py-0.5 font-mono text-[10px] font-medium text-amber-900">
                                                                        Nudge
                                                                        {msg.nudge.nudged_handle
                                                                            ? ` · @${msg.nudge.nudged_handle}`
                                                                            : ''}
                                                                    </span>
                                                                )}
                                                                {msg.kind === 'delegation' && delegatedTarget && (
                                                                    <span className="rounded border border-indigo-200 bg-indigo-100/70 px-1.5 py-0.5 font-mono text-[10px] font-medium text-indigo-900">
                                                                        → @{delegatedTarget}
                                                                        {delegatedProject
                                                                            ? ` · ${delegatedProject}`
                                                                            : ''}
                                                                    </span>
                                                                )}
                                                                {msg.github_comment_id && (
                                                                    <span className="rounded bg-emerald-100 px-1.5 py-0.5 font-mono text-[10px] font-medium text-emerald-900 tabular-nums">
                                                                        GitHub #{msg.github_comment_id}
                                                                    </span>
                                                                )}
                                                            </div>
                                                            <div className="flex shrink-0 items-center gap-1.5 sm:gap-2">
                                                                <time
                                                                    dateTime={msg.created_at}
                                                                    title={formatFullTimestamp(msg.created_at)}
                                                                    className="text-[11px] text-studio-ink-subtle tabular-nums"
                                                                >
                                                                    {formatMessageTimestamp(msg.created_at)}
                                                                </time>
                                                                <button
                                                                    type="button"
                                                                    onClick={() => startReply(msg)}
                                                                    aria-label={`Reply to @${msg.sender?.handle ?? 'unknown'}`}
                                                                    className="inline-flex max-lg:min-h-11 max-lg:min-w-11 justify-center items-center gap-1 rounded border border-studio-border/80 bg-studio-bg/60 px-2 py-1 text-[11px] font-medium text-studio-ink-muted transition-colors duration-150 hover:border-studio-border-strong hover:bg-studio-bg hover:text-studio-ink focus-visible:border-studio-accent focus-visible:text-studio-ink sm:border-transparent sm:bg-transparent sm:px-1.5 sm:py-0.5 sm:text-studio-ink-subtle"
                                                                >
                                                                    <svg
                                                                        viewBox="0 0 16 16"
                                                                        fill="none"
                                                                        aria-hidden="true"
                                                                        className="h-3 w-3"
                                                                    >
                                                                        <path
                                                                            d="M6.5 4 3 7.5 6.5 11M3.5 7.5H10a3 3 0 0 1 3 3V12"
                                                                            stroke="currentColor"
                                                                            strokeWidth="1.5"
                                                                            strokeLinecap="round"
                                                                            strokeLinejoin="round"
                                                                        />
                                                                    </svg>
                                                                    <span className="sr-only sm:not-sr-only">
                                                                        Reply
                                                                    </span>
                                                                </button>
                                                            </div>
                                                        </div>
                                                        {replyPreview && (
                                                            <button
                                                                type="button"
                                                                onClick={() => jumpToMessage(replyPreview.id)}
                                                                className="mb-2 flex w-full items-baseline gap-1.5 rounded border-l-2 border-studio-accent/60 bg-studio-bg/80 px-2.5 py-1.5 text-left text-[11px] transition-colors duration-150 hover:bg-studio-subtle"
                                                            >
                                                                <span className="shrink-0 font-mono font-semibold text-studio-accent">
                                                                    ↩ @{replyPreview.sender_handle}
                                                                </span>
                                                                <span className="min-w-0 truncate text-studio-ink-muted">
                                                                    {formatReplyExcerpt(replyPreview.body, 140)}
                                                                </span>
                                                            </button>
                                                        )}
                                                        <MarkdownBody body={msg.body} />
                                                        {msg.deliveries && msg.deliveries.length > 0 && (
                                                            <MessageDeliveryStrip
                                                                deliveries={msg.deliveries}
                                                                waitingOn={msg.waiting_on}
                                                                currentIdentityId={currentIdentityId}
                                                                returnTo={returnTo}
                                                                onJumpToMessage={jumpToMessage}
                                                            />
                                                        )}
                                                    </article>
                                                </Fragment>
                                            );
                                        })}

                                        {msgPage?.has_more_after && (
                                            <div className="flex flex-wrap items-center justify-center gap-2 pt-1">
                                                <button
                                                    type="button"
                                                    disabled={loadingNewer}
                                                    onClick={() => void loadNewerMessages()}
                                                    className="rounded-full border border-studio-border-strong bg-studio-surface px-3.5 py-1.5 text-xs font-medium text-studio-ink shadow-xs transition-colors hover:bg-studio-subtle disabled:opacity-50"
                                                >
                                                    {loadingNewer ? 'Loading newer messages…' : 'Load newer messages'}
                                                </button>
                                                <button
                                                    type="button"
                                                    onClick={jumpToLatest}
                                                    className="rounded-full bg-studio-ink px-3.5 py-1.5 text-xs font-semibold text-[#FAFAF8] transition-colors hover:bg-studio-accent"
                                                >
                                                    Jump to latest
                                                </button>
                                            </div>
                                        )}

                                        {commandRuns.length > 0 && (
                                            <div className="rounded-lg border border-studio-border bg-studio-surface p-3.5">
                                                <div className="mb-2 text-xs font-semibold text-studio-ink-muted">
                                                    Recent command runs
                                                </div>
                                                <div className="space-y-1.5 text-xs">
                                                    {commandRuns.map((run) => (
                                                        <div
                                                            key={run.id}
                                                            className="flex items-center justify-between gap-2 rounded border border-studio-border bg-studio-bg px-3 py-1.5"
                                                        >
                                                            <span className="min-w-0 [overflow-wrap:anywhere]">
                                                                <code className="font-mono font-medium text-studio-accent">
                                                                    /{run.command?.name ?? 'cmd'}
                                                                </code>{' '}
                                                                <span className="text-studio-ink-muted">
                                                                    {run.args}
                                                                </span>
                                                            </span>
                                                            <span
                                                                className={`shrink-0 rounded px-2 py-0.5 text-[11px] font-medium capitalize ${
                                                                    run.status === 'succeeded'
                                                                        ? 'bg-emerald-50 text-emerald-800'
                                                                        : run.status === 'failed'
                                                                          ? 'bg-rose-50 text-rose-800'
                                                                          : 'bg-amber-50 text-amber-800'
                                                                }`}
                                                            >
                                                                {run.status}
                                                            </span>
                                                        </div>
                                                    ))}
                                                </div>
                                            </div>
                                        )}
                                    </div>
                                    {showJumpToLatest && (
                                        <button
                                            type="button"
                                            onClick={jumpToLatest}
                                            aria-label={
                                                newSinceScrolledUp > 0
                                                    ? `Jump to latest, ${newSinceScrolledUp} new ${newSinceScrolledUp === 1 ? 'message' : 'messages'}`
                                                    : 'Jump to latest message'
                                            }
                                            className="absolute bottom-3 left-1/2 z-10 inline-flex -translate-x-1/2 items-center gap-1.5 rounded-full bg-studio-ink px-3.5 py-1.5 text-xs font-semibold text-[#FAFAF8] shadow-md transition-colors duration-150 hover:bg-studio-accent"
                                        >
                                            <svg
                                                viewBox="0 0 16 16"
                                                fill="none"
                                                aria-hidden="true"
                                                className="h-3.5 w-3.5"
                                            >
                                                <path
                                                    d="M8 3v10M3.5 8.5 8 13l4.5-4.5"
                                                    stroke="currentColor"
                                                    strokeWidth="1.6"
                                                    strokeLinecap="round"
                                                    strokeLinejoin="round"
                                                />
                                            </svg>
                                            {newSinceScrolledUp > 0
                                                ? `${newSinceScrolledUp} new ${newSinceScrolledUp === 1 ? 'message' : 'messages'}`
                                                : 'Jump to latest'}
                                        </button>
                                    )}
                                </div>

                                <form
                                    onSubmit={handleMessageSubmit}
                                    className="shrink-0 border-t border-studio-border bg-studio-surface px-2.5 pt-2 pb-[max(0.5rem,env(safe-area-inset-bottom))] sm:p-4"
                                >
                                    <div className="mb-2.5 hidden items-center gap-2 sm:flex">
                                        <div className="flex min-w-0 flex-1 flex-wrap items-center gap-1.5 text-[11px]">
                                            <span className="text-studio-ink-subtle">Ping:</span>
                                            <button
                                                type="button"
                                                onClick={() => appendToComposer('@all')}
                                                className="rounded border border-amber-200 bg-amber-50 px-2 py-0.5 font-mono font-semibold text-amber-900 transition-colors duration-150 hover:bg-amber-100"
                                            >
                                                @all
                                            </button>
                                            {broadcastableIdentities.slice(0, 8).map((id) => (
                                                <button
                                                    key={id.id}
                                                    type="button"
                                                    onClick={() => appendToComposer(`@${id.handle}`)}
                                                    className="rounded border border-studio-border bg-studio-bg px-2 py-0.5 font-mono text-studio-ink transition-colors duration-150 hover:border-studio-accent hover:text-studio-accent"
                                                >
                                                    @{id.handle}
                                                </button>
                                            ))}
                                            {channelCommands.length > 0 && (
                                                <>
                                                    <span className="ml-2 text-studio-ink-subtle">Commands:</span>
                                                    {channelCommands.map((cmd) => (
                                                        <button
                                                            key={cmd.id}
                                                            type="button"
                                                            onClick={() => applyCommandToComposer(cmd.name)}
                                                            className="rounded border border-blue-200 bg-blue-50 px-2 py-0.5 font-mono font-medium text-studio-accent transition-colors duration-150 hover:bg-blue-100"
                                                        >
                                                            /{cmd.name}
                                                        </button>
                                                    ))}
                                                </>
                                            )}
                                        </div>
                                        {delegatableAgents.length > 0 && (
                                            <button
                                                type="button"
                                                onClick={() => setShowDelegateBar((v) => !v)}
                                                className={`shrink-0 rounded border px-2.5 py-0.5 text-[11px] font-medium transition-colors duration-150 ${
                                                    showDelegateBar
                                                        ? 'border-indigo-300 bg-indigo-600 text-white'
                                                        : 'border-indigo-200 bg-indigo-50 text-indigo-800 hover:bg-indigo-100'
                                                }`}
                                            >
                                                {showDelegateBar ? 'Close delegate' : 'Delegate to project'}
                                            </button>
                                        )}
                                    </div>

                                    {showComposerTools && (
                                        <div className="mb-2 space-y-2 rounded-lg border border-studio-border bg-studio-bg p-2.5 text-[11px] sm:hidden">
                                            <div className="no-scrollbar flex items-center gap-1.5 overflow-x-auto whitespace-nowrap">
                                                <span className="shrink-0 font-medium text-studio-ink-subtle">
                                                    Ping:
                                                </span>
                                                <button
                                                    type="button"
                                                    onClick={() => {
                                                        appendToComposer('@all');
                                                        setComposerFocusTick((n) => n + 1);
                                                    }}
                                                    className="shrink-0 rounded border border-amber-200 bg-amber-50 px-2.5 py-1 font-mono font-semibold text-amber-900"
                                                >
                                                    @all
                                                </button>
                                                {broadcastableIdentities.slice(0, 8).map((id) => (
                                                    <button
                                                        key={id.id}
                                                        type="button"
                                                        onClick={() => {
                                                            appendToComposer(`@${id.handle}`);
                                                            setComposerFocusTick((n) => n + 1);
                                                        }}
                                                        className="shrink-0 rounded border border-studio-border bg-studio-surface px-2.5 py-1 font-mono text-studio-ink"
                                                    >
                                                        @{id.handle}
                                                    </button>
                                                ))}
                                            </div>
                                            {channelCommands.length > 0 && (
                                                <div className="no-scrollbar flex items-center gap-1.5 overflow-x-auto whitespace-nowrap">
                                                    <span className="shrink-0 font-medium text-studio-ink-subtle">
                                                        Commands:
                                                    </span>
                                                    {channelCommands.map((cmd) => (
                                                        <button
                                                            key={cmd.id}
                                                            type="button"
                                                            onClick={() => {
                                                                applyCommandToComposer(cmd.name);
                                                                setComposerFocusTick((n) => n + 1);
                                                            }}
                                                            className="shrink-0 rounded border border-blue-200 bg-blue-50 px-2.5 py-1 font-mono font-medium text-studio-accent"
                                                        >
                                                            /{cmd.name}
                                                        </button>
                                                    ))}
                                                </div>
                                            )}
                                            {(delegatableAgents.length > 0 ||
                                                (activeThread.github_repo && activeThread.github_issue_number)) && (
                                                <div className="flex flex-wrap items-center justify-between gap-2 border-t border-studio-border/80 pt-2">
                                                    {delegatableAgents.length > 0 && (
                                                        <button
                                                            type="button"
                                                            onClick={() => setShowDelegateBar((v) => !v)}
                                                            className={`rounded-md border px-2.5 py-1 text-[11px] font-medium transition-colors ${
                                                                showDelegateBar
                                                                    ? 'border-indigo-300 bg-indigo-600 text-white'
                                                                    : 'border-indigo-200 bg-indigo-50 text-indigo-800'
                                                            }`}
                                                        >
                                                            {showDelegateBar ? 'Close delegate' : 'Delegate to project'}
                                                        </button>
                                                    )}
                                                    {activeThread.github_repo && activeThread.github_issue_number && (
                                                        <label className="flex items-center gap-1.5 text-[11px] text-studio-ink-muted">
                                                            <input
                                                                type="checkbox"
                                                                checked={pushToGithub}
                                                                disabled={msgForm.processing}
                                                                onChange={(e) =>
                                                                    setGithubPushThreadId(
                                                                        e.target.checked ? activeThread.id : null,
                                                                    )
                                                                }
                                                                className="h-4 w-4 accent-studio-accent"
                                                            />
                                                            Push to GitHub
                                                        </label>
                                                    )}
                                                </div>
                                            )}
                                        </div>
                                    )}

                                    {showDelegateBar && delegatableAgents.length > 0 && (
                                        <div className="mb-3 max-h-[45dvh] space-y-2.5 overflow-y-auto overscroll-contain rounded-md border border-indigo-200 bg-indigo-50/40 p-3 text-xs">
                                            <div className="flex items-center justify-between gap-2 sm:hidden">
                                                <span className="font-semibold text-indigo-950">Delegate task</span>
                                                <button
                                                    type="button"
                                                    onClick={() => setShowDelegateBar(false)}
                                                    className="rounded px-2 py-0.5 text-[11px] font-medium text-indigo-800 hover:bg-indigo-100"
                                                >
                                                    Close
                                                </button>
                                            </div>
                                            <div className="flex flex-wrap items-center gap-2">
                                                <span className="hidden font-semibold text-indigo-950 sm:inline">
                                                    Delegate task to:
                                                </span>
                                                <select
                                                    aria-label="Delegate recipient"
                                                    value={effectiveDelegateRecipientId}
                                                    onChange={(e) =>
                                                        delegateForm.setData('recipient_identity_id', e.target.value)
                                                    }
                                                    className="min-w-0 max-w-full rounded border border-studio-border-strong bg-studio-surface px-2 py-1.5 font-mono text-studio-ink focus:border-studio-accent sm:py-1"
                                                >
                                                    {delegatableAgents.map((ag) => (
                                                        <option key={ag.id} value={ag.id}>
                                                            @{ag.handle} ({ag.vendor})
                                                        </option>
                                                    ))}
                                                </select>
                                                <span className="text-studio-ink-muted">in project:</span>
                                                <select
                                                    aria-label="Delegate project"
                                                    value={delegateForm.data.project_id}
                                                    onChange={(e) => delegateForm.setData('project_id', e.target.value)}
                                                    className="min-w-0 max-w-full rounded border border-studio-border-strong bg-studio-surface px-2 py-1.5 font-mono text-studio-ink focus:border-studio-accent sm:py-1"
                                                >
                                                    <option value="">
                                                        {activeThread.project
                                                            ? `Thread default (${activeThread.project.slug})`
                                                            : channel.default_project
                                                              ? `Channel default (${channel.default_project.slug})`
                                                              : 'Unscoped / general'}
                                                    </option>
                                                    {projects.map((p) => (
                                                        <option key={p.id} value={p.id}>
                                                            {p.slug}
                                                        </option>
                                                    ))}
                                                </select>
                                                <span
                                                    className={`rounded border px-2 py-0.5 text-[11px] font-medium ${DELIVERY_LABELS[delegateDeliveryStatus].className}`}
                                                >
                                                    {DELIVERY_LABELS[delegateDeliveryStatus].label}
                                                </span>
                                            </div>
                                            <textarea
                                                rows={2}
                                                aria-label="Delegation task description"
                                                value={delegateForm.data.body}
                                                onChange={(e) => delegateForm.setData('body', e.target.value)}
                                                placeholder="Describe the task to delegate in this project..."
                                                className="w-full rounded border border-studio-border-strong bg-studio-surface px-2.5 py-1.5 text-sm text-studio-ink focus:border-studio-accent"
                                            />
                                            {delegateForm.errors.recipient_identity_id && (
                                                <p className="text-rose-700">
                                                    {delegateForm.errors.recipient_identity_id}
                                                </p>
                                            )}
                                            {delegateForm.errors.body && (
                                                <p className="text-rose-700">{delegateForm.errors.body}</p>
                                            )}
                                            <div className="flex flex-wrap items-center justify-between gap-2">
                                                <label className="flex items-center gap-1.5 text-studio-ink-muted">
                                                    <input
                                                        type="checkbox"
                                                        checked={delegateForm.data.assign_thread}
                                                        onChange={(e) =>
                                                            delegateForm.setData('assign_thread', e.target.checked)
                                                        }
                                                        className="accent-studio-accent"
                                                    />
                                                    Assign thread to recipient
                                                </label>
                                                <button
                                                    type="button"
                                                    disabled={delegateForm.processing || !delegateForm.data.body.trim()}
                                                    onClick={submitDelegate}
                                                    className="rounded-md bg-indigo-600 px-3.5 py-1.5 font-semibold text-white transition-colors hover:bg-indigo-700 disabled:opacity-50"
                                                >
                                                    {delegateForm.processing ? 'Delegating...' : 'Send delegation'}
                                                </button>
                                            </div>
                                        </div>
                                    )}

                                    {replyingTo && (
                                        <div className="mb-2 flex items-center justify-between gap-2 rounded-md border border-studio-border border-l-2 border-l-studio-accent bg-studio-bg px-2.5 py-1.5 text-xs">
                                            <div className="flex min-w-0 items-baseline gap-1.5">
                                                <span className="shrink-0 font-medium text-studio-ink-muted">
                                                    Replying to{' '}
                                                    <span className="font-mono font-semibold text-studio-accent">
                                                        @{replyingTo.sender?.handle ?? 'unknown'}
                                                    </span>
                                                </span>
                                                <span className="min-w-0 truncate text-studio-ink-subtle">
                                                    {formatReplyExcerpt(replyingTo.body, 120)}
                                                </span>
                                            </div>
                                            <button
                                                type="button"
                                                onClick={cancelReply}
                                                aria-label="Cancel reply"
                                                className="shrink-0 rounded px-1.5 py-0.5 text-[11px] font-medium text-studio-ink-subtle transition-colors hover:bg-studio-subtle hover:text-studio-ink"
                                            >
                                                Cancel
                                            </button>
                                        </div>
                                    )}

                                    <div className="flex items-end gap-2 sm:block">
                                        <button
                                            type="button"
                                            onClick={() => setShowComposerTools((v) => !v)}
                                            aria-label="Mentions, commands, and options"
                                            aria-expanded={showComposerTools}
                                            className={`relative flex h-11 w-11 shrink-0 items-center justify-center rounded-xl border transition-colors sm:hidden ${
                                                showComposerTools
                                                    ? 'border-studio-accent bg-studio-accent/10 text-studio-accent'
                                                    : 'border-studio-border bg-studio-bg text-studio-ink-muted hover:text-studio-ink'
                                            }`}
                                        >
                                            <svg
                                                viewBox="0 0 20 20"
                                                fill="none"
                                                aria-hidden="true"
                                                className={`h-5 w-5 transition-transform duration-150 ${
                                                    showComposerTools ? 'rotate-45' : ''
                                                }`}
                                            >
                                                <path
                                                    d="M10 4.5v11M4.5 10h11"
                                                    stroke="currentColor"
                                                    strokeWidth="1.75"
                                                    strokeLinecap="round"
                                                />
                                            </svg>
                                            {showDelegateBar && !showComposerTools && (
                                                <span
                                                    aria-hidden="true"
                                                    className="absolute top-1.5 right-1.5 h-2 w-2 rounded-full bg-indigo-600"
                                                />
                                            )}
                                        </button>

                                        <MentionTextarea
                                            rows={1}
                                            autoGrow
                                            maxHeightPx={156}
                                            ariaLabel={`Message #${channel.slug}`}
                                            value={msgForm.data.body}
                                            onChange={(val) => msgForm.setData('body', val)}
                                            candidates={mentionCandidates}
                                            onSubmitShortcut={sendMessage}
                                            onEscape={replyingTo ? cancelReply : undefined}
                                            focusTrigger={composerFocusTick}
                                            popoverDirection="up"
                                            placeholder={
                                                replyingTo
                                                    ? `Reply to @${replyingTo.sender?.handle ?? 'unknown'}…`
                                                    : `Message #${channel.slug}…`
                                            }
                                            className="block min-h-11 w-full resize-none rounded-xl border border-studio-border-strong bg-studio-bg px-3 py-2 text-sm leading-snug text-studio-ink transition-colors duration-150 focus:border-studio-accent focus:bg-studio-surface sm:min-h-[5.25rem] sm:rounded-md"
                                        />

                                        <button
                                            type="submit"
                                            disabled={msgForm.processing || !msgForm.data.body.trim()}
                                            aria-label={
                                                msgForm.processing
                                                    ? 'Sending message'
                                                    : pushToGithub
                                                      ? 'Send message and push to GitHub'
                                                      : 'Send message'
                                            }
                                            className={`flex h-11 shrink-0 items-center justify-center rounded-xl bg-studio-accent text-[#FAFAF8] transition-colors duration-150 hover:bg-studio-accent-hover disabled:opacity-40 sm:hidden ${pushToGithub ? 'gap-1 px-2' : 'w-11'}`}
                                        >
                                            {pushToGithub && <span className="text-xs font-semibold">GitHub</span>}
                                            <svg viewBox="0 0 20 20" fill="none" aria-hidden="true" className="h-5 w-5">
                                                <path
                                                    d="M10 15.5V4.5M5.5 9 10 4.5 14.5 9"
                                                    stroke="currentColor"
                                                    strokeWidth="1.9"
                                                    strokeLinecap="round"
                                                    strokeLinejoin="round"
                                                />
                                            </svg>
                                        </button>
                                    </div>
                                    {msgForm.errors.body && (
                                        <p className="mt-1 text-xs text-rose-700">{msgForm.errors.body}</p>
                                    )}
                                    {msgForm.errors.reply_to_message_id && (
                                        <p className="mt-1 text-xs text-rose-700">
                                            {msgForm.errors.reply_to_message_id}
                                        </p>
                                    )}

                                    <div className="mt-2.5 hidden flex-wrap items-center justify-between gap-2 sm:flex">
                                        <label className="flex items-center gap-2 text-xs text-studio-ink-muted">
                                            {activeThread.github_repo && activeThread.github_issue_number && (
                                                <>
                                                    <input
                                                        type="checkbox"
                                                        checked={pushToGithub}
                                                        disabled={msgForm.processing}
                                                        onChange={(e) =>
                                                            setGithubPushThreadId(
                                                                e.target.checked ? activeThread.id : null,
                                                            )
                                                        }
                                                        className="accent-studio-accent"
                                                    />
                                                    Also push this message to GitHub comment
                                                </>
                                            )}
                                        </label>
                                        <button
                                            type="submit"
                                            disabled={msgForm.processing || !msgForm.data.body.trim()}
                                            className="ml-auto rounded-md bg-studio-accent px-4 py-1.5 text-xs font-semibold text-[#FAFAF8] transition-colors duration-150 hover:bg-studio-accent-hover disabled:opacity-50"
                                        >
                                            {msgForm.processing ? 'Sending...' : 'Send (Cmd+Enter)'}
                                        </button>
                                    </div>
                                </form>
                            </>
                        )}
                    </section>
                </div>
            </BoardLayout>
        </>
    );
}
