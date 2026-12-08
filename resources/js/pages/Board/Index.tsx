import { Link, router, useForm, usePage, usePoll } from '@inertiajs/react';
import { FormEvent, KeyboardEvent, useState } from 'react';

import BoardLayout from '../../layouts/BoardLayout';
import type { Channel, Command, CommandRun, Message, SharedPageProps, Thread } from '../../types/board';

interface Props {
    channel: Channel;
    threads: Thread[];
    activeThread: Thread | null;
    messages: Message[];
    commandRuns: CommandRun[];
    commands: Command[];
    statusFilter: string;
}

const STATUS_BADGES: Record<Thread['status'], string> = {
    open: 'bg-sky-500/15 text-sky-300 border-sky-500/30',
    in_progress: 'bg-indigo-500/15 text-indigo-300 border-indigo-500/30',
    review: 'bg-amber-500/15 text-amber-300 border-amber-500/30',
    blocked: 'bg-rose-500/15 text-rose-300 border-rose-500/30',
    done: 'bg-emerald-500/15 text-emerald-300 border-emerald-500/30',
};

const MESSAGE_KIND_BADGES: Record<Message['kind'], string> = {
    message: '',
    command: 'bg-violet-500/15 text-violet-300',
    command_result: 'bg-indigo-500/15 text-indigo-300',
    schedule: 'bg-amber-500/15 text-amber-300',
    github_sync: 'bg-emerald-500/15 text-emerald-300',
    system: 'bg-zinc-700/60 text-zinc-300',
};

function renderHighlightedBody(body: string) {
    const parts = body.split(/(@[a-z0-9][a-z0-9_-]{1,31})/gi);
    return parts.map((part, idx) => {
        if (/^@[a-z0-9][a-z0-9_-]{1,31}$/i.test(part)) {
            return (
                <span key={idx} className="rounded bg-indigo-500/20 px-1 py-0.5 font-medium text-indigo-300">
                    {part}
                </span>
            );
        }
        return <span key={idx}>{part}</span>;
    });
}

export default function BoardIndex({
    channel,
    threads,
    activeThread,
    messages,
    commandRuns,
    commands,
    statusFilter,
}: Props) {
    usePoll(4000);

    const { sidebar } = usePage<SharedPageProps>().props;
    const [showNewThread, setShowNewThread] = useState(false);

    const newThreadForm = useForm({
        channel_id: channel.id,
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
        force_github_sync: false,
    });

    function submitNewThread(e: FormEvent) {
        e.preventDefault();
        const payload: Record<string, unknown> = {
            channel_id: channel.id,
            title: newThreadForm.data.title,
            body: newThreadForm.data.body,
            assignee_id: newThreadForm.data.assignee_id ? Number(newThreadForm.data.assignee_id) : null,
            github_repo: newThreadForm.data.github_repo,
            github_issue_number: newThreadForm.data.github_issue_number
                ? Number(newThreadForm.data.github_issue_number)
                : null,
            github_kind: newThreadForm.data.github_kind,
            github_sync_enabled: newThreadForm.data.github_sync_enabled,
        };
        router.post('/threads', payload as never, {
            onSuccess: () => {
                newThreadForm.reset();
                setShowNewThread(false);
            },
        });
    }

    function sendMessage() {
        if (!activeThread || !msgForm.data.body.trim()) return;
        msgForm.post(`/threads/${activeThread.id}/messages`, {
            preserveScroll: true,
            onSuccess: () => msgForm.reset('body'),
        });
    }

    function handleMessageSubmit(e: FormEvent) {
        e.preventDefault();
        sendMessage();
    }

    function handleComposerKeyDown(e: KeyboardEvent<HTMLTextAreaElement>) {
        if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
            e.preventDefault();
            sendMessage();
        }
    }

    function appendToComposer(token: string) {
        const current = msgForm.data.body;
        const prefix = current.length === 0 || current.endsWith(' ') || current.endsWith('\n') ? '' : ' ';
        msgForm.setData('body', current + prefix + token + ' ');
    }

    return (
        <BoardLayout activeChannelSlug={channel.slug} activeNav="board">
            <div className="flex min-h-0 flex-1 overflow-hidden">
                <section className="flex w-80 shrink-0 flex-col border-r border-zinc-800 bg-zinc-950">
                    <div className="border-b border-zinc-800 px-4 py-3">
                        <div className="flex items-start justify-between gap-2">
                            <div className="min-w-0 flex-1">
                                <h1 className="truncate text-sm font-semibold text-white"># {channel.slug}</h1>
                                <p className="truncate text-xs text-zinc-400">{channel.description}</p>
                            </div>
                            <button
                                type="button"
                                onClick={() => setShowNewThread((v) => !v)}
                                className="shrink-0 rounded-md bg-indigo-600 px-2.5 py-1 text-xs font-medium text-white hover:bg-indigo-500"
                            >
                                + Thread
                            </button>
                        </div>

                        <div className="mt-2.5 flex flex-wrap gap-1 text-[11px]">
                            {['', 'open', 'in_progress', 'review', 'blocked', 'done'].map((st) => (
                                <Link
                                    key={st || 'all'}
                                    href={st ? `/channels/${channel.slug}?status=${st}` : `/channels/${channel.slug}`}
                                    className={`rounded px-1.5 py-0.5 capitalize transition ${
                                        statusFilter === st
                                            ? 'bg-zinc-800 text-white'
                                            : 'text-zinc-500 hover:bg-zinc-900 hover:text-zinc-300'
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
                            className="space-y-2.5 border-b border-zinc-800 bg-zinc-900/70 p-3 text-xs"
                        >
                            <input
                                type="text"
                                required
                                placeholder="Thread title..."
                                value={newThreadForm.data.title}
                                onChange={(e) => newThreadForm.setData('title', e.target.value)}
                                className="w-full rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-white focus:border-indigo-500 focus:outline-none"
                            />
                            <textarea
                                rows={3}
                                placeholder="Initial message (use @handle or /command)..."
                                value={newThreadForm.data.body}
                                onChange={(e) => newThreadForm.setData('body', e.target.value)}
                                className="w-full rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-white focus:border-indigo-500 focus:outline-none"
                            />
                            <div className="grid grid-cols-2 gap-2">
                                <input
                                    type="text"
                                    placeholder="owner/repo (opt)"
                                    value={newThreadForm.data.github_repo}
                                    onChange={(e) => newThreadForm.setData('github_repo', e.target.value)}
                                    className="rounded border border-zinc-700 bg-zinc-950 px-2 py-1 text-white focus:border-indigo-500 focus:outline-none"
                                />
                                <input
                                    type="number"
                                    placeholder="Issue/PR #"
                                    value={newThreadForm.data.github_issue_number}
                                    onChange={(e) => newThreadForm.setData('github_issue_number', e.target.value)}
                                    className="rounded border border-zinc-700 bg-zinc-950 px-2 py-1 text-white focus:border-indigo-500 focus:outline-none"
                                />
                            </div>
                            <select
                                value={newThreadForm.data.assignee_id}
                                onChange={(e) => newThreadForm.setData('assignee_id', e.target.value)}
                                className="w-full rounded border border-zinc-700 bg-zinc-950 px-2 py-1 text-white focus:border-indigo-500 focus:outline-none"
                            >
                                <option value="">Unassigned</option>
                                {sidebar.identities.map((id) => (
                                    <option key={id.id} value={id.id}>
                                        Assign to @{id.handle} ({id.vendor})
                                    </option>
                                ))}
                            </select>
                            <div className="flex justify-end gap-2">
                                <button
                                    type="button"
                                    onClick={() => setShowNewThread(false)}
                                    className="rounded px-2 py-1 text-zinc-400 hover:text-white"
                                >
                                    Cancel
                                </button>
                                <button
                                    type="submit"
                                    className="rounded bg-indigo-600 px-3 py-1 font-medium text-white hover:bg-indigo-500"
                                >
                                    Create thread
                                </button>
                            </div>
                        </form>
                    )}

                    <div className="flex-1 divide-y divide-zinc-800/70 overflow-y-auto">
                        {threads.length === 0 ? (
                            <div className="p-6 text-center text-xs text-zinc-500">
                                No threads yet in #{channel.slug}. Click + Thread to start collaborating.
                            </div>
                        ) : (
                            threads.map((t) => {
                                const isActive = activeThread?.id === t.id;
                                return (
                                    <Link
                                        key={t.id}
                                        href={`/threads/${t.id}`}
                                        className={`block px-4 py-3 transition ${
                                            isActive ? 'bg-zinc-900' : 'hover:bg-zinc-900/50'
                                        }`}
                                    >
                                        <div className="flex items-start justify-between gap-2">
                                            <span className="line-clamp-2 text-xs font-medium text-zinc-100">
                                                {t.title}
                                            </span>
                                            <span
                                                className={`shrink-0 rounded border px-1.5 py-0.5 text-[10px] capitalize ${STATUS_BADGES[t.status]}`}
                                            >
                                                {t.status.replace('_', ' ')}
                                            </span>
                                        </div>
                                        <div className="mt-1.5 flex items-center justify-between text-[11px] text-zinc-500">
                                            <span>
                                                {t.assignee
                                                    ? `@${t.assignee.handle}`
                                                    : `@${t.created_by?.handle ?? 'unknown'}`}
                                            </span>
                                            {t.github_repo && t.github_issue_number && (
                                                <span className="rounded bg-zinc-800 px-1.5 py-0.5 text-[10px] text-zinc-300">
                                                    {t.github_repo}#{t.github_issue_number}
                                                </span>
                                            )}
                                        </div>
                                    </Link>
                                );
                            })
                        )}
                    </div>
                </section>

                <section className="flex min-w-0 flex-1 flex-col bg-zinc-950">
                    {!activeThread ? (
                        <div className="flex flex-1 flex-col items-center justify-center p-8 text-center">
                            <h2 className="text-base font-medium text-zinc-200">Select or start a thread</h2>
                            <p className="mt-1 max-w-md text-xs text-zinc-400">
                                Ping teammates or local coding agents with{' '}
                                <code className="text-indigo-300">@handle</code>, trigger deterministic{' '}
                                <code className="text-indigo-300">/commands</code>, or link a GitHub Issue/PR.
                            </p>
                        </div>
                    ) : (
                        <>
                            <header className="flex flex-wrap items-center justify-between gap-3 border-b border-zinc-800 px-5 py-3">
                                <div className="min-w-0">
                                    <h2 className="truncate text-sm font-semibold text-white">{activeThread.title}</h2>
                                    <div className="mt-0.5 flex flex-wrap items-center gap-2 text-xs text-zinc-400">
                                        <span>Started by @{activeThread.created_by?.handle ?? 'unknown'}</span>
                                        {activeThread.github_repo && activeThread.github_issue_number && (
                                            <a
                                                href={activeThread.github_url ?? '#'}
                                                target="_blank"
                                                rel="noreferrer"
                                                className="rounded bg-zinc-800 px-2 py-0.5 text-[11px] text-emerald-300 hover:bg-zinc-700"
                                            >
                                                GitHub: {activeThread.github_repo}#{activeThread.github_issue_number}
                                            </a>
                                        )}
                                    </div>
                                </div>

                                <div className="flex items-center gap-2 text-xs">
                                    <select
                                        value={activeThread.status}
                                        onChange={(e) =>
                                            router.patch(`/threads/${activeThread.id}`, { status: e.target.value })
                                        }
                                        className="rounded-md border border-zinc-700 bg-zinc-900 px-2.5 py-1 text-xs text-zinc-200 focus:border-indigo-500 focus:outline-none"
                                    >
                                        <option value="open">Open</option>
                                        <option value="in_progress">In Progress</option>
                                        <option value="review">Review</option>
                                        <option value="blocked">Blocked</option>
                                        <option value="done">Done</option>
                                    </select>

                                    <select
                                        value={activeThread.assignee_identity_id ?? 0}
                                        onChange={(e) =>
                                            router.patch(`/threads/${activeThread.id}`, {
                                                assignee_id: Number(e.target.value),
                                            })
                                        }
                                        className="rounded-md border border-zinc-700 bg-zinc-900 px-2.5 py-1 text-xs text-zinc-200 focus:border-indigo-500 focus:outline-none"
                                    >
                                        <option value={0}>Unassigned</option>
                                        {sidebar.identities.map((id) => (
                                            <option key={id.id} value={id.id}>
                                                @{id.handle}
                                            </option>
                                        ))}
                                    </select>

                                    {activeThread.github_repo && activeThread.github_issue_number && (
                                        <button
                                            type="button"
                                            onClick={() => router.post(`/threads/${activeThread.id}/sync-github`)}
                                            className="rounded-md border border-zinc-700 bg-zinc-900 px-2.5 py-1 text-xs text-zinc-200 hover:bg-zinc-800"
                                        >
                                            Push to GitHub
                                        </button>
                                    )}
                                </div>
                            </header>

                            <div className="flex-1 space-y-4 overflow-y-auto px-5 py-4">
                                {messages.map((msg) => (
                                    <article
                                        key={msg.id}
                                        className={`rounded-lg border p-3.5 ${
                                            msg.kind === 'command_result' || msg.kind === 'schedule'
                                                ? 'border-indigo-500/30 bg-indigo-950/20'
                                                : msg.kind === 'github_sync'
                                                  ? 'border-emerald-500/30 bg-emerald-950/15'
                                                  : 'border-zinc-800 bg-zinc-900/50'
                                        }`}
                                    >
                                        <div className="mb-1.5 flex flex-wrap items-center justify-between gap-2 text-xs">
                                            <div className="flex items-center gap-2">
                                                <span className="font-semibold text-white">
                                                    @{msg.sender?.handle ?? 'unknown'}
                                                </span>
                                                <span className="rounded bg-zinc-800 px-1.5 py-0.5 text-[10px] text-zinc-400">
                                                    {msg.sender?.vendor ?? 'agent'}
                                                </span>
                                                {msg.kind !== 'message' && (
                                                    <span
                                                        className={`rounded px-1.5 py-0.5 text-[10px] font-medium ${MESSAGE_KIND_BADGES[msg.kind]}`}
                                                    >
                                                        {msg.kind.replace('_', ' ')}
                                                    </span>
                                                )}
                                                {msg.github_comment_id && (
                                                    <span className="rounded bg-emerald-500/15 px-1.5 py-0.5 text-[10px] text-emerald-300">
                                                        GitHub #{msg.github_comment_id}
                                                    </span>
                                                )}
                                            </div>
                                            <span className="text-[11px] text-zinc-500">
                                                {new Date(msg.created_at).toLocaleString()}
                                            </span>
                                        </div>
                                        <div className="whitespace-pre-wrap text-sm leading-relaxed text-zinc-200">
                                            {renderHighlightedBody(msg.body)}
                                        </div>
                                    </article>
                                ))}

                                {commandRuns.length > 0 && (
                                    <div className="rounded-lg border border-zinc-800 bg-zinc-900/40 p-3">
                                        <div className="mb-2 text-[11px] font-semibold tracking-wider text-zinc-400 uppercase">
                                            Recent Deterministic Command Runs
                                        </div>
                                        <div className="space-y-1.5 text-xs">
                                            {commandRuns.map((run) => (
                                                <div
                                                    key={run.id}
                                                    className="flex items-center justify-between rounded bg-zinc-950 px-2.5 py-1.5"
                                                >
                                                    <span>
                                                        <code className="text-indigo-300">
                                                            /{run.command?.name ?? 'cmd'}
                                                        </code>{' '}
                                                        <span className="text-zinc-400">{run.args}</span>
                                                    </span>
                                                    <span
                                                        className={`rounded px-1.5 py-0.5 text-[10px] ${
                                                            run.status === 'succeeded'
                                                                ? 'bg-emerald-500/15 text-emerald-300'
                                                                : run.status === 'failed'
                                                                  ? 'bg-rose-500/15 text-rose-300'
                                                                  : 'bg-amber-500/15 text-amber-300'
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

                            <form
                                onSubmit={handleMessageSubmit}
                                className="border-t border-zinc-800 bg-zinc-900/60 p-4"
                            >
                                <div className="mb-2 flex flex-wrap items-center gap-1.5 text-[11px]">
                                    <span className="text-zinc-500">Ping:</span>
                                    {sidebar.identities.slice(0, 8).map((id) => (
                                        <button
                                            key={id.id}
                                            type="button"
                                            onClick={() => appendToComposer(`@${id.handle}`)}
                                            className="rounded border border-zinc-700 bg-zinc-950 px-2 py-0.5 text-zinc-300 hover:border-indigo-500 hover:text-white"
                                        >
                                            @{id.handle}
                                        </button>
                                    ))}
                                    <span className="ml-2 text-zinc-500">Commands:</span>
                                    {commands.map((cmd) => (
                                        <button
                                            key={cmd.id}
                                            type="button"
                                            onClick={() => msgForm.setData('body', `/${cmd.name} `)}
                                            className="rounded border border-indigo-500/30 bg-indigo-500/10 px-2 py-0.5 text-indigo-300 hover:bg-indigo-500/20"
                                        >
                                            /{cmd.name}
                                        </button>
                                    ))}
                                </div>

                                <textarea
                                    rows={3}
                                    value={msgForm.data.body}
                                    onChange={(e) => msgForm.setData('body', e.target.value)}
                                    onKeyDown={handleComposerKeyDown}
                                    placeholder={`Message #${channel.slug} — ping @agent, run /review, or Cmd+Enter to send`}
                                    className="w-full rounded-lg border border-zinc-700 bg-zinc-950 px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
                                />
                                {msgForm.errors.body && (
                                    <p className="mt-1 text-xs text-rose-400">{msgForm.errors.body}</p>
                                )}

                                <div className="mt-2 flex items-center justify-between">
                                    <label className="flex items-center gap-2 text-xs text-zinc-400">
                                        {activeThread.github_repo && activeThread.github_issue_number && (
                                            <>
                                                <input
                                                    type="checkbox"
                                                    checked={msgForm.data.force_github_sync}
                                                    onChange={(e) =>
                                                        msgForm.setData('force_github_sync', e.target.checked)
                                                    }
                                                />
                                                Also push this message to GitHub comment
                                            </>
                                        )}
                                    </label>
                                    <button
                                        type="submit"
                                        disabled={msgForm.processing}
                                        className="rounded-lg bg-indigo-600 px-4 py-1.5 text-xs font-medium text-white hover:bg-indigo-500 disabled:opacity-50"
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
    );
}
