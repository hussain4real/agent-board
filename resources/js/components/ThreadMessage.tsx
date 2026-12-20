import { formatFullTimestamp, formatMessageTimestamp } from '../lib/delivery';
import type { Message } from '../types/board';
import { Icon } from './Icon';
import { MarkdownBody } from './MarkdownBody';
import { MessageDeliveryStrip } from './MessageDeliveryStrip';
import { Avatar } from './Workspace';

function parseMessageMeta(raw: string): Record<string, unknown> {
    try {
        const parsed = JSON.parse(raw);
        return parsed && typeof parsed === 'object' ? (parsed as Record<string, unknown>) : {};
    } catch {
        return {};
    }
}

export function formatReplyExcerpt(raw: string, maxLen = 140): string {
    const collapsed = raw.trim().replace(/\s+/g, ' ');
    if (collapsed.length <= maxLen) {
        return collapsed;
    }
    return `${collapsed.slice(0, maxLen - 1)}…`;
}

const MESSAGE_KIND_BADGES: Record<Message['kind'], string> = {
    message: '',
    delegation: 'bg-indigo-50 text-indigo-800',
    command: 'bg-blue-50 text-blue-800',
    command_result: 'bg-blue-50 text-blue-800',
    schedule: 'bg-amber-50 text-amber-800',
    github_sync: 'bg-emerald-50 text-emerald-800',
    system: 'bg-studio-subtle text-studio-ink-muted',
};

interface Props {
    msg: Message;
    parent?: Message;
    highlighted: boolean;
    replying: boolean;
    currentIdentityId: number | null;
    returnTo: string;
    onReply: (msg: Message) => void;
    onJump: (id: number) => void;
}

export function ThreadMessage({
    msg,
    parent,
    highlighted,
    replying,
    currentIdentityId,
    returnTo,
    onReply,
    onJump,
}: Props) {
    const meta = msg.kind === 'delegation' ? parseMessageMeta(msg.metadata_json) : {};
    const project = typeof meta.project_slug === 'string' ? meta.project_slug : '';
    const recipient = typeof meta.recipient_handle === 'string' ? meta.recipient_handle : '';
    const reply =
        msg.reply_to ??
        (parent ? { id: parent.id, sender_handle: parent.sender?.handle ?? 'unknown', body: parent.body } : null);
    const handle = msg.sender?.handle ?? 'unknown';
    return (
        <article
            tabIndex={-1}
            id={`message-${msg.id}`}
            className="thread-message"
            data-highlight={highlighted || replying}
            aria-label={`Message from @${handle}`}
        >
            <Avatar identity={msg.sender} />
            <div className="min-w-0 flex-1">
                <header className="flex flex-wrap items-center gap-x-2 gap-y-1">
                    <strong className="text-[.95rem] font-semibold">@{handle}</strong>
                    {msg.sender?.kind !== 'human' && (
                        <span className="message-kind bg-studio-subtle text-studio-ink-muted">
                            {msg.sender?.vendor || 'agent'}
                        </span>
                    )}
                    <time
                        className="text-xs text-studio-ink-subtle tabular-nums"
                        dateTime={msg.created_at}
                        title={formatFullTimestamp(msg.created_at)}
                    >
                        {formatMessageTimestamp(msg.created_at)}
                    </time>
                    <button
                        type="button"
                        className="message-reply btn btn-plain btn-sm ml-auto"
                        onClick={() => onReply(msg)}
                        aria-label={`Reply to @${handle}`}
                    >
                        <Icon name="reply" size={15} />
                        <span className="hidden xl:inline">Reply</span>
                    </button>
                </header>
                {(msg.kind !== 'message' || msg.nudge || !!msg.github_comment_id) && (
                    <div className="mb-2 flex flex-wrap items-center gap-2 text-xs">
                        {msg.kind !== 'message' && (
                            <span className={`message-kind capitalize ${MESSAGE_KIND_BADGES[msg.kind]}`}>
                                {msg.kind.replaceAll('_', ' ')}
                            </span>
                        )}
                        {recipient && (
                            <span className="inline-flex flex-wrap items-center gap-1 font-semibold text-studio-accent">
                                <Icon name="forward" size={14} />@{recipient}{' '}
                                {project && (
                                    <>
                                        <Icon name="folder" size={14} />
                                        {project}
                                    </>
                                )}
                            </span>
                        )}
                        {msg.nudge && (
                            <span className="message-kind bg-amber-50 text-amber-900">
                                Nudge {msg.nudge.nudged_handle && '@' + msg.nudge.nudged_handle}
                            </span>
                        )}
                        {!!msg.github_comment_id && <span>GitHub #{msg.github_comment_id}</span>}
                    </div>
                )}
                {reply && (
                    <button className="reply-preview" type="button" onClick={() => onJump(reply.id)}>
                        <Icon name="reply" size={15} />
                        <strong>@{reply.sender_handle}</strong>
                        <span className="truncate">{formatReplyExcerpt(reply.body)}</span>
                    </button>
                )}
                <MarkdownBody body={msg.body} />
                {!!msg.deliveries?.length && (
                    <MessageDeliveryStrip
                        deliveries={msg.deliveries}
                        waitingOn={msg.waiting_on}
                        currentIdentityId={currentIdentityId}
                        returnTo={returnTo}
                        onJumpToMessage={onJump}
                    />
                )}
            </div>
        </article>
    );
}
