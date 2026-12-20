import { useForm } from '@inertiajs/react';
import { FormEvent, useEffect, useLayoutEffect, useRef, useState } from 'react';

import type { Channel, Command, Message, Thread } from '../types/board';
import { Icon } from './Icon';
import { MentionCandidate, MentionTextarea } from './MentionTextarea';
import { formatReplyExcerpt } from './ThreadMessage';
import { FormErrors } from './Workspace';

interface Props {
    channel: Channel;
    activeThread: Thread;
    candidates: MentionCandidate[];
    commands: Command[];
    replyingTo: Message | null;
    focusTrigger: number;
    canDelegate: boolean;
    onDelegate: () => void;
    onCancelReply: () => void;
    onSent: () => void;
}

export function Composer({
    channel,
    activeThread,
    candidates,
    commands,
    replyingTo,
    focusTrigger,
    canDelegate,
    onDelegate,
    onCancelReply,
    onSent,
}: Props) {
    const msgForm = useForm({
        body: '',
        reply_to_message_id: null as number | null,
    });
    const [githubPushThreadId, setGithubPushThreadId] = useState<number | null>(null);
    const linked = Boolean(activeThread.github_repo && activeThread.github_issue_number);
    const pushToGithub = linked && activeThread.github_sync_enabled && githubPushThreadId === activeThread.id;

    const [tools, setTools] = useState(false);
    const [focusTick, setFocusTick] = useState(0);
    const toggleRef = useRef<HTMLButtonElement>(null);
    const commandsRef = useRef<HTMLDivElement>(null);
    const commandButton = useRef<HTMLButtonElement>(null);
    useLayoutEffect(() => {
        if (tools && document.activeElement === commandButton.current) {
            commandsRef.current?.querySelector('button')?.focus();
        }
    }, [tools]);
    const [sent, setSent] = useState(false);

    useEffect(() => {
        if (focusTrigger > 0) {
            setTools(false);
            msgForm.clearErrors('reply_to_message_id');
        }
    }, [focusTrigger]);

    function cancelReply() {
        onCancelReply();
        msgForm.clearErrors('reply_to_message_id');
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
                onSent();
                setSent(true);
                setTools(false);
                msgForm.reset('body');
                setGithubPushThreadId(null);
                onCancelReply();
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
        msgForm.setData('body', current + prefix + token + (token === '@' ? '' : ' '));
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

    function closeTools() {
        setTools(false);
        setFocusTick((n) => n + 1);
    }
    const delegate = (
        <button
            type="button"
            className="btn btn-plain btn-sm text-studio-accent"
            onClick={() => {
                setTools(false);
                onDelegate();
            }}
        >
            <Icon name="branch" size={16} />
            Delegate to project
        </button>
    );
    const pushOption = activeThread.github_sync_enabled ? (
        <label className="check text-[.8rem] text-studio-ink-muted">
            <input
                type="checkbox"
                checked={pushToGithub}
                disabled={msgForm.processing}
                onChange={(e) => setGithubPushThreadId(e.target.checked ? activeThread.id : null)}
            />
            Push to GitHub
        </label>
    ) : (
        <span className="muted">GitHub sync off</span>
    );
    return (
        <form
            aria-label="Message composer"
            className="composer"
            onSubmit={handleMessageSubmit}
            onKeyDown={(e) => {
                if (e.key === 'Escape' && tools && !e.defaultPrevented) {
                    setTools(false);
                    const trigger = commandsRef.current?.contains(e.target as Node) ? commandButton : toggleRef;
                    trigger.current?.focus();
                }
            }}
        >
            <span role="status" className="sr-only">
                {msgForm.processing ? 'Sending message' : sent ? 'Message sent' : ''}
            </span>
            <FormErrors errors={msgForm.errors} />
            {replyingTo && (
                <div className="flex items-center gap-2 px-2 pt-2 text-sm text-studio-ink-muted">
                    <Icon name="reply" />
                    <div className="min-w-0 flex-1">
                        <div>
                            Replying to <strong>@{replyingTo.sender?.handle ?? 'unknown'}</strong>
                        </div>
                        <p className="truncate text-xs">{formatReplyExcerpt(replyingTo.body, 120)}</p>
                    </div>
                    <button type="button" className="icon-button" aria-label="Cancel reply" onClick={cancelReply}>
                        <Icon name="close" />
                    </button>
                </div>
            )}
            <div className="composer-box">
                <div className="composer-draft">
                    <MentionTextarea
                        rows={1}
                        autoGrow
                        maxHeightPx={156}
                        ariaLabel={`Message #${channel.slug}`}
                        value={msgForm.data.body}
                        readOnly={msgForm.processing}
                        onChange={(body) => {
                            msgForm.setData('body', body);
                            setSent(false);
                            if (tools) setTools(false);
                        }}
                        candidates={candidates}
                        commands={commands}
                        onSubmitShortcut={sendMessage}
                        onEscape={replyingTo ? cancelReply : undefined}
                        focusTrigger={focusTrigger + focusTick}
                        popoverDirection="up"
                        placeholder={
                            replyingTo
                                ? `Reply to @${replyingTo.sender?.handle ?? 'unknown'}…`
                                : `Message #${channel.slug}…`
                        }
                        className="block w-full resize-none bg-transparent leading-relaxed focus:outline-none"
                    />
                </div>
                <button
                    type="button"
                    ref={toggleRef}
                    className="composer-toggle icon-button"
                    aria-label="Mentions, commands, and options"
                    aria-expanded={tools}
                    aria-controls="composer-tools"
                    onClick={() => setTools(!tools)}
                >
                    <Icon name={tools ? 'close' : 'plus'} size={21} />
                </button>
                <div id="composer-tools" hidden={!tools} className="composer-tools">
                    <div className="compact-options">
                        {canDelegate && delegate}
                        {linked && pushOption}
                    </div>
                    <fieldset className="mb-2 flex min-w-0 flex-wrap gap-1">
                        <legend className="mb-1.5 font-semibold">Mention</legend>
                        {candidates.map((c) => (
                            <button
                                type="button"
                                key={c.handle}
                                className="btn btn-sm font-mono"
                                title={c.label}
                                onClick={() => {
                                    appendToComposer('@' + c.handle);
                                    closeTools();
                                }}
                            >
                                @{c.handle}
                            </button>
                        ))}
                    </fieldset>
                    {!!commands.length && (
                        <fieldset className="min-w-0">
                            <legend className="mb-1.5 font-semibold">Commands</legend>
                            <div ref={commandsRef} className="flex flex-wrap gap-1">
                                {commands.map((cmd) => (
                                    <button
                                        type="button"
                                        key={cmd.id}
                                        className="btn btn-sm font-mono text-studio-accent"
                                        title={cmd.description}
                                        onClick={() => {
                                            applyCommandToComposer(cmd.name);
                                            closeTools();
                                        }}
                                    >
                                        /{cmd.name}
                                    </button>
                                ))}
                            </div>
                        </fieldset>
                    )}
                </div>
                <div className="composer-options">
                    <button
                        type="button"
                        title="Mention a teammate or agent"
                        aria-label="Mention a teammate or agent"
                        className="icon-button"
                        onClick={() => {
                            appendToComposer('@');
                            closeTools();
                        }}
                    >
                        <Icon name="at" size={18} />
                    </button>
                    {!!commands.length && (
                        <button
                            type="button"
                            aria-label="Choose a command"
                            ref={commandButton}
                            title="Commands"
                            className="icon-button"
                            aria-expanded={tools}
                            aria-controls="composer-tools"
                            onClick={() => setTools(!tools)}
                        >
                            <Icon name="command" size={18} />
                        </button>
                    )}
                    {canDelegate && delegate}
                    {linked && pushOption}
                </div>
                <button
                    type="submit"
                    className="btn btn-primary composer-send"
                    disabled={msgForm.processing || !msgForm.data.body.trim()}
                    aria-label={
                        msgForm.processing
                            ? 'Sending message'
                            : pushToGithub
                              ? 'Send message and push to GitHub'
                              : 'Send message'
                    }
                    title="Send (⌘ / Ctrl + Enter)"
                    aria-keyshortcuts="Meta+Enter Control+Enter"
                >
                    <span className="send-label">{msgForm.processing ? 'Sending…' : 'Send'}</span>
                    {pushToGithub && <span>+ GitHub</span>}
                    <Icon name="send" size={18} />
                </button>
            </div>
        </form>
    );
}
