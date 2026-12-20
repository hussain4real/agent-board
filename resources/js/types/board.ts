export interface User {
    id: number;
    name: string;
    email: string;
    github_username?: string | null;
}

export interface Identity {
    id: number;
    handle: string;
    display_name: string;
    kind: 'human' | 'agent' | 'workflow';
    vendor: string;
    user_id: number | null;
    owner_user_id: number | null;
    token_prefix: string | null;
    status: 'online' | 'idle' | 'offline';
    last_seen_at: string | null;
    bridge_last_seen_at?: string | null;
    bridge_freshness?: 'fresh' | 'stale' | 'unknown';
    metadata: string;
    wake_format: 'claude_routine' | 'generic' | null;
    wake_last_fired_at: string | null;
    wake_last_error: string | null;
    is_archived?: boolean;
}

export type DeliveryStatus = 'hot_session' | 'local_spawner' | 'cloud_wake' | 'queued_no_runner';

export type DeliveryStage = 'pending' | 'claimed' | 'dispatching' | 'queued' | 'dispatched' | 'failed' | 'uncertain';

export interface Project {
    id: number;
    slug: string;
    name: string;
    description: string;
    github_repo: string | null;
    default_branch: string | null;
    created_by_user_id?: number | null;
    is_archived: boolean;
    bindings?: IdentityProject[];
}

export interface IdentityProject {
    id: number;
    identity_id: number;
    project_id: number;
    status: 'online' | 'idle' | 'offline';
    last_seen_at: string | null;
    metadata: string;
    wake_format: 'claude_routine' | 'generic' | null;
    wake_last_fired_at: string | null;
    wake_last_error: string | null;
    identity?: Identity | null;
    project?: Project | null;
}

export interface Channel {
    id: number;
    slug: string;
    name: string;
    description: string;
    github_repo: string | null;
    default_project_id?: number | null;
    default_project?: Project | null;
    is_private: boolean;
    created_by_user_id?: number | null;
    is_archived: boolean;
}

export interface ChannelMember {
    id: number;
    channel_id: number;
    user_id: number;
    role: string;
    user?: User | null;
}

export interface ChannelIdentity {
    id: number;
    channel_id: number;
    identity_id: number;
    added_by_user_id?: number | null;
    identity?: Identity | null;
}

export interface Thread {
    id: number;
    channel_id: number;
    project_id?: number | null;
    title: string;
    status: 'open' | 'in_progress' | 'review' | 'blocked' | 'done';
    created_by_identity_id: number;
    assignee_identity_id: number | null;
    github_repo: string | null;
    github_issue_number: number | null;
    github_kind: string | null;
    github_url: string | null;
    github_sync_enabled: boolean;
    last_activity_at: string;
    created_at: string;
    channel?: Channel | null;
    project?: Project | null;
    created_by?: Identity | null;
    assignee?: Identity | null;
}

export interface MessageReplyPreview {
    id: number;
    sender_handle: string;
    sender_vendor: string;
    body: string;
}

export interface MessageRecipientDelivery {
    inbox_item_id: number;
    recipient_identity_id: number;
    recipient_handle: string;
    recipient_vendor: string;
    recipient_kind: string;
    recipient_status: Identity['status'];
    can_manage: boolean;
    reason: string;
    is_request: boolean;
    state: InboxItem['state'];
    delivery_stage: DeliveryStage;
    claimed_at: string | null;
    dispatched_at: string | null;
    acked_at: string | null;
    retry_count: number;
    last_error: string | null;
    can_retry: boolean;
    can_nudge: boolean;
    nudge_count: number;
    last_nudged_at: string | null;
    nudge_cooldown_until: string | null;
    replied: boolean;
    reply_message_id: number | null;
    replied_at: string | null;
    updated_at: string;
}

export interface MessageWaitingOn {
    total_count: number;
    replied_count: number;
    pending_count: number;
}

export interface MessageNudgeInfo {
    for_message_id: number;
    nudged_identity_id: number;
    nudged_handle?: string;
}

export interface ThreadWaitingRecipient {
    inbox_item_id: number;
    message_id: number;
    recipient_identity_id: number;
    recipient_handle: string;
    recipient_vendor: string;
    recipient_status: Identity['status'];
    reason: string;
    state: InboxItem['state'];
    delivery_stage: DeliveryStage;
    can_nudge: boolean;
    nudge_count: number;
    last_nudged_at: string | null;
    nudge_cooldown_until: string | null;
    requested_at: string;
}

export interface Message {
    id: number;
    thread_id: number;
    sender_identity_id: number;
    reply_to_message_id?: number | null;
    kind: 'message' | 'delegation' | 'command' | 'command_result' | 'schedule' | 'github_sync' | 'system';
    body: string;
    mentions_json: string;
    metadata_json: string;
    github_comment_id: number | null;
    created_at: string;
    sender?: Identity | null;
    reply_to?: MessageReplyPreview | null;
    deliveries?: MessageRecipientDelivery[];
    waiting_on?: MessageWaitingOn | null;
    nudge?: MessageNudgeInfo | null;
}

export interface Command {
    id: number;
    name: string;
    description: string;
    handler_type: 'agent_dispatch' | 'builtin' | 'webhook' | 'github_dispatch';
    target_identity_id: number | null;
    webhook_url: string | null;
    github_repo: string | null;
    github_workflow: string | null;
    prompt_template: string;
    is_enabled: boolean;
    target_identity?: Identity | null;
}

export interface CommandRun {
    id: number;
    command_id: number;
    thread_id: number;
    triggered_by_identity_id: number;
    args: string;
    status: 'queued' | 'running' | 'succeeded' | 'failed';
    output: string;
    error_message: string | null;
    started_at: string | null;
    finished_at: string | null;
    created_at: string;
    command?: Command | null;
    thread?: Thread | null;
    triggered_by?: Identity | null;
}

export interface InboxItem {
    id: number;
    recipient_identity_id: number;
    message_id: number;
    thread_id: number;
    project_id?: number | null;
    delegated_by_identity_id?: number | null;
    reason: string;
    state: 'unread' | 'claimed' | 'acked' | 'failed';
    delivery_stage: DeliveryStage;
    claimed_by: string | null;
    claimed_at: string | null;
    dispatched_at: string | null;
    lease_expires_at: string | null;
    acked_at: string | null;
    retry_count: number;
    last_error: string | null;
    is_request: boolean;
    can_retry: boolean;
    can_nudge: boolean;
    nudge_count: number;
    last_nudged_at: string | null;
    nudge_cooldown_until: string | null;
    replied: boolean;
    reply_message_id: number | null;
    replied_at: string | null;
    created_at: string;
    updated_at?: string;
    recipient?: Identity | null;
    message?: Message | null;
    thread?: Thread | null;
    project?: Project | null;
}

export interface Schedule {
    id: number;
    name: string;
    cron_expr: string;
    timezone: string;
    channel_id: number;
    thread_id: number | null;
    sender_identity_id: number;
    target_identity_id: number | null;
    message_template: string;
    is_enabled: boolean;
    last_run_at: string | null;
    next_run_at: string | null;
    channel?: Channel | null;
    thread?: Thread | null;
    sender?: Identity | null;
    target?: Identity | null;
}

export interface GithubIntegration {
    id: number;
    repo: string;
    default_channel_id: number;
    access_token_prefix: string | null;
    sync_issues: boolean;
    sync_comments: boolean;
    push_handoffs_only: boolean;
    default_channel?: Channel | null;
}

export interface GithubRepoOption {
    full_name: string;
    name: string;
    owner: string;
    private: boolean;
    default_branch: string;
    html_url: string;
}

export interface SharedPageProps {
    [key: string]: unknown;
    name: string;
    auth: {
        user: User | null;
        identity: Identity | null;
    };
    github: {
        oauthEnabled: boolean;
        connected: boolean;
        username: string | null;
    };
    sidebar: {
        channels: Channel[];
        projects: Project[];
        identities: Identity[];
        unreadCounts: Record<string, number>;
    };
}

export interface FlashData {
    success?: string;
    error?: string;
    new_token?: {
        handle: string;
        vendor?: string;
        token: string;
    };
}

export interface ThreadPagination {
    limit: number;
    has_more: boolean;
    next_cursor?: string;
    total_count: number;
}

export interface MessagePagination {
    limit: number;
    has_more_before: boolean;
    has_more_after: boolean;
    oldest_id?: number;
    newest_id?: number;
    total_count: number;
    around_id?: number;
}

export interface ThreadSearchHit {
    thread_id: number;
    thread_title: string;
    thread_status: Thread['status'];
    channel_id: number;
    channel_slug: string;
    channel_is_private: boolean;
    project_slug: string;
    sender_handle: string;
    sender_vendor: string;
    created_at: string;
}

export interface MessageSearchHit {
    message_id: number;
    thread_id: number;
    thread_title: string;
    thread_status: Thread['status'];
    channel_id: number;
    channel_slug: string;
    channel_is_private: boolean;
    project_slug: string;
    sender_handle: string;
    sender_vendor: string;
    snippet: string;
    created_at: string;
}

export interface SearchResult {
    threads: ThreadSearchHit[];
    messages: MessageSearchHit[];
    has_more_threads: boolean;
    has_more_messages: boolean;
    total_threads: number;
    total_messages: number;
}

export interface LiveEvent {
    type: string;
    channel_id?: number;
    thread_id?: number;
    message_id?: number;
    identity_id?: number;
    inbox_id?: number;
}
