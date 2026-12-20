import { Head, Link, router, usePage } from '@inertiajs/react';
import { Fragment, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';

import { ChannelAccess } from '../../components/ChannelAccess';
import { Composer } from '../../components/Composer';
import { DelegateTask } from '../../components/DelegateTask';
import { Icon } from '../../components/Icon';
import { NewThread } from '../../components/NewThread';
import { ThreadHeader } from '../../components/ThreadHeader';
import { ThreadMessage } from '../../components/ThreadMessage';
import { EmptyState, THREAD_STATES, ThreadStatus } from '../../components/Workspace';
import { type MentionCandidate } from '../../components/MentionTextarea';
import { WaitingOn } from '../../components/MessageDeliveryStrip';
import { useLiveEvents } from '../../hooks/useLiveEvents';
import BoardLayout, { BoardMenuButton } from '../../layouts/BoardLayout';
import { formatFullTimestamp, formatMessageTimestamp } from '../../lib/delivery';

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

const NEAR_BOTTOM_PX = 120;
const NO_WAITING_RECIPIENTS: ThreadWaitingRecipient[] = [];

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
    threadWaitingOn = NO_WAITING_RECIPIENTS,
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
    const [threadError, setThreadError] = useState(false);
    const [messageError, setMessageError] = useState<'older' | 'newer' | 'updates' | null>(null);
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
        setMessageError(null);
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
        setThreadError(false);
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
                    if (!next) {
                        setThreadError(true);
                        break;
                    }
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

    useLayoutEffect(() => {
        setMessageList(messages);
        setMsgPage(messagePagination);
        setHasNewTailActivity(false);
    }, [activeThread?.id, aroundMessageId, messages, messagePagination]);

    useLayoutEffect(() => {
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
                if (!res.ok) throw new Error();
                const data = (await res.json()) as ThreadMessagesJSONResponse;
                if (signal.aborted) return;
                setMessageError((current) => (current === 'updates' ? null : current));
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
            if (!signal.aborted) setMessageError((current) => current ?? 'updates');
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
                schedulePartialReload([
                    'threads',
                    'threadPagination',
                    'activeThread',
                    'commandRuns',
                    'deliveryStatuses',
                ]);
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
        schedulePartialReload([
            'threads',
            'threadPagination',
            'activeThread',
            'threadWaitingOn',
            'sidebar',
            'deliveryStatuses',
            'channel',
            'channelMembers',
            'channelIdentities',
            'canManageChannel',
        ]);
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
        setThreadError(false);
        setLoadingMoreThreads(true);
        try {
            const data = await fetchThreadPage(channel.slug, statusFilter, threadPage.next_cursor, signal);
            if (signal.aborted) return;
            threadPageCount.current++;
            setThreadList((prev) => appendThreads(prev, data.threads));
            setThreadPage(data.pagination);
        } catch {
            if (!signal.aborted) setThreadError(true);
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
        setMessageError(null);
        setLoadingOlder(true);
        try {
            const res = await fetch(`/threads/${activeThread.id}/messages?before_id=${oldestId}&limit=50`, {
                headers: { Accept: 'application/json' },
                signal,
            });
            if (signal?.aborted) return;
            if (!res.ok) throw new Error();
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
            if (!signal?.aborted) {
                prependingScrollRef.current = null;
                setMessageError('older');
            }
        } finally {
            if (!signal?.aborted) setLoadingOlder(false);
        }
    }

    async function loadNewerMessages() {
        if (!activeThread || loadingNewer || !msgPage?.has_more_after) return;
        const newestId = messageList[messageList.length - 1]?.id ?? msgPage.newest_id;
        if (!newestId) return;
        const signal = pageScope.current?.signal;
        setMessageError(null);
        setLoadingNewer(true);
        try {
            const res = await fetch(`/threads/${activeThread.id}/messages?after_id=${newestId}&limit=50`, {
                headers: { Accept: 'application/json' },
                signal,
            });
            if (!res.ok) throw new Error();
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
        } catch {
            if (!signal?.aborted) setMessageError('newer');
        } finally {
            if (!signal?.aborted) setLoadingNewer(false);
        }
    }

    const [showNewThread, setShowNewThread] = useState(false);
    const [showChannelAccess, setShowChannelAccess] = useState(false);
    const [showDelegateBar, setShowDelegateBar] = useState(false);
    const [replyingTo, setReplyingTo] = useState<Message | null>(null);
    const [composerFocusTick, setComposerFocusTick] = useState(0);
    const [highlightedMessageId, setHighlightedMessageId] = useState<number | null>(null);
    const highlightTimerRef = useRef<number | null>(null);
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
        prevNewestIdRef.current = messages.at(-1)?.id ?? null;
        initialScrollDoneForRef.current = null;
        justSentRef.current = false;
        setShowJumpToLatest(false);
        setNewSinceScrolledUp(0);

        if (!activeThread || (aroundMessageId && aroundMessageId > 0)) {
            setUnread({ windowKey, firstUnseenId: null });
            return;
        }
        const lastSeen = readSeenMessageId(activeThread.id);
        const firstUnseen = lastSeen === null ? undefined : messages.find((m) => m.id > lastSeen);
        setUnread({ windowKey, firstUnseenId: firstUnseen?.id ?? null });
    }, [windowKey, activeThread?.id, aroundMessageId, messages]);

    // Runs once the divider or ?around= target is rendered.
    useEffect(() => {
        const el = messagesContainerRef.current;
        if (!el || !el.clientHeight || !windowKey || unread.windowKey !== windowKey) return;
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
    }, [unread, windowKey, aroundMessageId, messageList, threadSelected]);

    // New messages appended at the tail: follow if reader is at the bottom (or
    // just sent one); otherwise leave their place alone and count them on the
    // jump button. Prepending older messages never changes latestMessageId.
    useEffect(() => {
        const el = messagesContainerRef.current;
        if (windowKey !== unread.windowKey) return;

        const prevNewest = prevNewestIdRef.current;
        prevNewestIdRef.current = latestMessageId;
        if (!el || !el.clientHeight || latestMessageId === null || msgPage?.has_more_after) return;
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

    function visitContext(threadId: number, around?: number) {
        const params: { status?: string; around?: number } = {};
        if (statusFilter) params.status = statusFilter;
        if (around) params.around = around;
        router.get(`/threads/${threadId}`, params, { preserveState: true, preserveScroll: true });
    }

    function jumpToLatest() {
        if (activeThread && (msgPage?.has_more_after || aroundMessageId > 0)) {
            visitContext(activeThread.id);
            return;
        }
        const el = messagesContainerRef.current;
        if (!el) return;
        const reduceMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
        el.scrollTo({ top: el.scrollHeight, behavior: reduceMotion ? 'auto' : 'smooth' });
        settleAtBottom();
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

    const channelCommands = commands.filter(
        (cmd) =>
            cmd.is_enabled &&
            (!channel.is_private ||
                cmd.target_identity_id == null ||
                channelAccessibleIdentityIds.has(cmd.target_identity_id)),
    );

    const delegatableAgents = useMemo(
        () => channelAccessibleIdentities.filter((id) => id.kind !== 'human' && id.handle !== 'board-bot'),
        [channelAccessibleIdentities],
    );

    useLayoutEffect(() => {
        setReplyingTo(null);
        setHighlightedMessageId(null);
        setShowDelegateBar(false);
        setComposerFocusTick(0);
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

    const messagesById = useMemo(() => new Map(messageList.map((m) => [m.id, m])), [messageList]);

    function startReply(msg: Message) {
        setReplyingTo(msg);
        setShowDelegateBar(false);
        setComposerFocusTick((n) => n + 1);
    }

    function jumpToMessage(messageId: number) {
        const target = document.getElementById(`message-${messageId}`);
        if (!target) {
            if (activeThread) {
                visitContext(activeThread.id, messageId);
            }
            return;
        }
        const reduceMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
        target.focus({ preventScroll: true });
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

    const channelURL = `/channels/${channel.slug}`;
    const statusQuery = statusFilter ? `?status=${encodeURIComponent(statusFilter)}` : '';
    const backUrl = channelURL + statusQuery;
    return (
        <BoardLayout activeChannelSlug={channel.slug} hideMobileHeaderOnPhone={showThreadOnMobile}>
            <Head title={`#${channel.slug} - Agent Board`} />
            <div className="flex min-h-0 flex-1">
                <section
                    aria-label="Channel threads"
                    className={`thread-browser ${showThreadOnMobile ? 'hidden md:flex' : 'flex'}`}
                >
                    <header>
                        <div className="flex items-center gap-2">
                            <div className="short-board-menu">
                                <BoardMenuButton />
                            </div>
                            <h1 className="flex min-w-0 flex-1 items-center gap-1.5" title={channel.slug}>
                                <Icon name={channel.is_private ? 'lock' : 'hash'} size={19} />
                                {channel.is_private && <span className="sr-only">Private channel</span>}
                                <span className="truncate">{channel.slug}</span>
                            </h1>
                            {canManageChannel && (
                                <button
                                    className="icon-button"
                                    title="Channel settings and access"
                                    aria-haspopup="dialog"
                                    aria-label="Channel settings and access"
                                    onClick={() => setShowChannelAccess(true)}
                                >
                                    <Icon name="settings" size={19} />
                                </button>
                            )}
                        </div>
                        {channel.description && (
                            <p className="muted line-clamp-2" title={channel.description}>
                                {channel.description}
                            </p>
                        )}
                        <div className="mt-4 flex items-center gap-2">
                            <div className="relative flex min-w-0 flex-1 items-center">
                                <Icon name="filter" className="pointer-events-none absolute left-2.5" />
                                <select
                                    aria-label="Filter threads by status"
                                    value={statusFilter}
                                    onChange={(e) =>
                                        router.get(channelURL, e.target.value ? { status: e.target.value } : {})
                                    }
                                    className="control min-h-9 appearance-none border-studio-border py-1.5 pr-6 pl-8 text-[.83rem] font-medium"
                                >
                                    <option value="">All threads</option>
                                    {Object.entries(THREAD_STATES).map(([key, label]) => (
                                        <option key={key} value={key}>
                                            {label}
                                        </option>
                                    ))}
                                </select>
                                <Icon name="down" className="pointer-events-none absolute right-2" size={14} />
                            </div>
                            <button
                                className="btn btn-primary shrink-0 px-2.5"
                                onClick={() => setShowNewThread(true)}
                                aria-haspopup="dialog"
                            >
                                <Icon name="plus" size={16} />
                                New thread
                            </button>
                        </div>
                    </header>
                    <div className="thread-list" role="region" aria-label="Threads" tabIndex={0}>
                        {!threadList.length ? (
                            <EmptyState icon="thread" title={statusFilter ? 'No matching threads' : 'No threads yet'}>
                                {statusFilter ? (
                                    <Link className="btn" href={channelURL}>
                                        Show all threads
                                    </Link>
                                ) : (
                                    <p>Start a thread to share a task with your team.</p>
                                )}
                            </EmptyState>
                        ) : (
                            threadList.map((t) => (
                                <Link
                                    key={t.id}
                                    id={`thread-row-${t.id}`}
                                    href={`/threads/${t.id}${statusQuery}`}
                                    preserveState
                                    preserveScroll
                                    className="thread-row"
                                    aria-current={
                                        activeThread?.id === t.id ? (threadSelected ? 'page' : 'true') : undefined
                                    }
                                >
                                    <div className="flex items-center justify-between gap-2">
                                        <ThreadStatus status={t.status} />
                                        {t.last_activity_at && (
                                            <time
                                                dateTime={t.last_activity_at}
                                                title={formatFullTimestamp(t.last_activity_at)}
                                            >
                                                {formatMessageTimestamp(t.last_activity_at)}
                                            </time>
                                        )}
                                    </div>
                                    <h2 className="line-clamp-2" title={t.title}>
                                        {t.title}
                                    </h2>
                                    <div className="thread-row-meta">
                                        <span className="truncate" title={t.assignee ? 'Assignee' : 'Started by'}>
                                            {t.assignee
                                                ? `@${t.assignee.handle}`
                                                : `@${t.created_by?.handle ?? 'unknown'}`}
                                        </span>
                                        {t.project && (
                                            <span className="inline-flex min-w-0 items-center gap-1">
                                                <Icon name="folder" size={13} />
                                                <span className="truncate">{t.project.slug}</span>
                                            </span>
                                        )}
                                        {t.github_repo && t.github_issue_number && (
                                            <span
                                                className="ml-auto flex shrink-0 items-center gap-1"
                                                title={t.github_repo}
                                            >
                                                <Icon name="branch" size={13} />#{t.github_issue_number}
                                            </span>
                                        )}
                                    </div>
                                </Link>
                            ))
                        )}
                        {threadError && (
                            <p role="alert" className="notice notice-error">
                                Couldn’t load more threads. Try again.
                            </p>
                        )}
                        {threadPage?.has_more && threadPage.next_cursor && (
                            <button
                                className="btn my-3 w-full"
                                disabled={loadingMoreThreads}
                                onClick={() => void loadMoreThreads()}
                            >
                                {loadingMoreThreads
                                    ? 'Loading more threads…'
                                    : `Load more threads (${threadList.length} of ${threadPage.total_count})`}
                            </button>
                        )}
                    </div>
                </section>
                <NewThread
                    key={channel.id}
                    channel={channel}
                    projects={projects}
                    identities={channelAccessibleIdentities}
                    candidates={mentionCandidates}
                    commands={channelCommands}
                    open={showNewThread}
                    onClose={() => setShowNewThread(false)}
                />
                {canManageChannel && (
                    <ChannelAccess
                        key={channel.id}
                        channel={channel}
                        projects={projects}
                        members={channelMembers}
                        agents={channelIdentities}
                        inherited={inheritedAgents}
                        availableUsers={availableUsers}
                        availableAgents={availableAgents}
                        open={showChannelAccess}
                        onClose={() => setShowChannelAccess(false)}
                    />
                )}
                <section
                    className={`reader ${showThreadOnMobile ? 'flex' : 'hidden md:flex'}`}
                    aria-label="Conversation"
                >
                    {!activeThread ? (
                        <div className="m-auto">
                            <EmptyState
                                icon="thread"
                                title={statusFilter ? 'No thread selected' : `Start a conversation in #${channel.slug}`}
                            >
                                <p>Describe a change, mention an agent or link a pull request.</p>
                                <button className="btn btn-primary" onClick={() => setShowNewThread(true)}>
                                    <Icon name="plus" />
                                    Start a thread
                                </button>
                            </EmptyState>
                        </div>
                    ) : (
                        <>
                            <div className="reader-header">
                                <ThreadHeader
                                    key={activeThread.id}
                                    thread={activeThread}
                                    channel={channel}
                                    identities={channelAccessibleIdentities}
                                    projects={projects}
                                    live={liveStatus}
                                    backUrl={backUrl}
                                    hasMessages={messageList.length > 0}
                                />
                                <WaitingOn
                                    entries={waitingOnList}
                                    currentIdentityId={currentIdentityId}
                                    returnTo={returnTo}
                                    onJumpToMessage={jumpToMessage}
                                />
                                {isViewingOlderWindow && (
                                    <div className="context-notice" role="status">
                                        {hasNewTailActivity
                                            ? 'New messages available'
                                            : `Older context (${messageList.length} of ${msgPage?.total_count ?? messageList.length})`}
                                        <button className="btn btn-sm" onClick={jumpToLatest}>
                                            Jump to latest
                                        </button>
                                    </div>
                                )}
                                {messageError && (
                                    <div className="context-notice text-rose-800" role="alert">
                                        {messageError === 'updates'
                                            ? 'Couldn’t refresh messages.'
                                            : `Couldn’t load ${messageError} messages.`}
                                        <button
                                            className="btn btn-sm"
                                            onClick={() =>
                                                void (messageError === 'updates'
                                                    ? fetchNewTailMessages()
                                                    : messageError === 'older'
                                                      ? loadOlderMessages()
                                                      : loadNewerMessages())
                                            }
                                        >
                                            Try again
                                        </button>
                                    </div>
                                )}
                            </div>
                            <div className="relative min-h-[min(24%,5rem)] flex-1">
                                <div
                                    ref={messagesContainerRef}
                                    role="region"
                                    aria-label="Messages"
                                    tabIndex={0}
                                    className="messages"
                                    onScroll={handleMessagesScroll}
                                >
                                    {msgPage?.has_more_before && (
                                        <div className="my-3 text-center">
                                            <button
                                                className="btn btn-sm"
                                                disabled={loadingOlder}
                                                onClick={() => void loadOlderMessages()}
                                            >
                                                {loadingOlder
                                                    ? 'Loading older messages…'
                                                    : `Load older messages (${messageList.length} of ${msgPage.total_count})`}
                                            </button>
                                        </div>
                                    )}
                                    {!messageList.length && (
                                        <EmptyState title="Start the discussion" icon="thread">
                                            <p>Write a message, use @ to mention a teammate or choose a command.</p>
                                        </EmptyState>
                                    )}
                                    {messageList.map((msg, i) => {
                                        const date = new Date(msg.created_at);
                                        const day = date.toDateString();
                                        return (
                                            <Fragment key={msg.id}>
                                                {(!i ||
                                                    new Date(messageList[i - 1].created_at).toDateString() !== day) && (
                                                    <div className="message-divider">
                                                        <time dateTime={msg.created_at}>
                                                            {date.toLocaleDateString(undefined, {
                                                                weekday: 'short',
                                                                month: 'short',
                                                                day: 'numeric',
                                                                year: 'numeric',
                                                            })}
                                                        </time>
                                                    </div>
                                                )}
                                                {msg.id === firstUnseenId && (
                                                    <div
                                                        ref={newDividerRef}
                                                        className="message-divider text-studio-accent"
                                                        role="separator"
                                                        aria-label="New messages since your last visit"
                                                    >
                                                        New
                                                    </div>
                                                )}
                                                <ThreadMessage
                                                    msg={msg}
                                                    parent={
                                                        msg.reply_to_message_id
                                                            ? messagesById.get(msg.reply_to_message_id)
                                                            : undefined
                                                    }
                                                    highlighted={highlightedMessageId === msg.id}
                                                    replying={replyingTo?.id === msg.id}
                                                    currentIdentityId={currentIdentityId}
                                                    returnTo={returnTo}
                                                    onReply={startReply}
                                                    onJump={jumpToMessage}
                                                />
                                            </Fragment>
                                        );
                                    })}
                                    {msgPage?.has_more_after && (
                                        <div className="my-3 text-center">
                                            <button
                                                className="btn"
                                                disabled={loadingNewer}
                                                onClick={() => void loadNewerMessages()}
                                            >
                                                {loadingNewer ? 'Loading newer messages…' : 'Load newer messages'}
                                            </button>
                                        </div>
                                    )}
                                    {commandRuns.length > 0 && (
                                        <details className="mx-auto mb-3 max-w-[58rem] rounded-lg bg-studio-bg p-3 text-sm">
                                            <summary className="font-semibold">
                                                Recent command runs ({commandRuns.length})
                                            </summary>
                                            {commandRuns.map((run) => (
                                                <div className="section-bar mt-2" key={run.id}>
                                                    <span>
                                                        <code>/{run.command?.name ?? 'cmd'}</code> {run.args}
                                                    </span>
                                                    <span
                                                        className={`font-semibold capitalize ${run.status === 'succeeded' ? 'text-emerald-800' : run.status === 'failed' ? 'text-rose-800' : 'text-amber-800'}`}
                                                    >
                                                        {run.status}
                                                    </span>
                                                </div>
                                            ))}
                                        </details>
                                    )}
                                </div>
                                {showJumpToLatest && !isViewingOlderWindow && (
                                    <button
                                        className="btn jump-latest"
                                        onClick={jumpToLatest}
                                        aria-label={
                                            newSinceScrolledUp
                                                ? `Jump to latest, ${newSinceScrolledUp} new messages`
                                                : 'Jump to latest message'
                                        }
                                    >
                                        <Icon name="down" />
                                        {newSinceScrolledUp
                                            ? `${newSinceScrolledUp} new ${newSinceScrolledUp === 1 ? 'message' : 'messages'}`
                                            : 'Jump to latest'}
                                    </button>
                                )}
                            </div>
                            <Composer
                                key={'composer-' + activeThread.id}
                                channel={channel}
                                activeThread={activeThread}
                                candidates={mentionCandidates}
                                commands={channelCommands}
                                replyingTo={replyingTo}
                                focusTrigger={composerFocusTick}
                                canDelegate={delegatableAgents.length > 0}
                                onDelegate={() => setShowDelegateBar(true)}
                                onCancelReply={() => setReplyingTo(null)}
                                onSent={() => {
                                    justSentRef.current = true;
                                }}
                            />
                            {showDelegateBar && (
                                <DelegateTask
                                    key={`delegate-${activeThread.id}`}
                                    channel={channel}
                                    activeThread={activeThread}
                                    projects={projects}
                                    delegatableAgents={delegatableAgents}
                                    deliveryStatuses={deliveryStatuses}
                                    onClose={() => setShowDelegateBar(false)}
                                />
                            )}
                        </>
                    )}
                </section>
            </div>
        </BoardLayout>
    );
}
