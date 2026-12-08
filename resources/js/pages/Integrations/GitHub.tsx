import { Link, router, useForm, usePage } from '@inertiajs/react';
import { FormEvent, useState } from 'react';

import BoardLayout from '../../layouts/BoardLayout';
import type { GithubIntegration, SharedPageProps, Thread } from '../../types/board';

interface Props {
    integrations: GithubIntegration[];
    linkedThreads: Thread[];
    webhookUrl: string;
}

export default function GithubIntegrations({ integrations, linkedThreads, webhookUrl }: Props) {
    const { sidebar } = usePage<SharedPageProps>().props;

    const form = useForm({
        repo: '',
        default_channel_id: sidebar.channels[0]?.id ?? 1,
        webhook_secret: '',
        access_token: '',
        sync_issues: true,
        sync_comments: true,
        push_handoffs_only: true,
    });

    const [editingTokenId, setEditingTokenId] = useState<number | null>(null);
    const [tokenInput, setTokenInput] = useState('');

    function submit(e: FormEvent) {
        e.preventDefault();
        form.post('/integrations/github', {
            onSuccess: () => form.reset('repo', 'webhook_secret', 'access_token'),
        });
    }

    function saveCustomToken(id: number) {
        if (!tokenInput.trim()) {
            return;
        }
        router.patch(
            `/integrations/github/${id}`,
            { access_token: tokenInput.trim() },
            {
                preserveScroll: true,
                onSuccess: () => {
                    setEditingTokenId(null);
                    setTokenInput('');
                },
            },
        );
    }

    function clearCustomToken(id: number) {
        router.patch(
            `/integrations/github/${id}`,
            { clear_access_token: true },
            {
                preserveScroll: true,
                onSuccess: () => {
                    if (editingTokenId === id) {
                        setEditingTokenId(null);
                        setTokenInput('');
                    }
                },
            },
        );
    }

    return (
        <BoardLayout activeNav="github">
            <div className="flex-1 space-y-6 overflow-y-auto p-6">
                <div>
                    <h1 className="text-lg font-semibold text-white">GitHub Issues & Pull Requests Sync</h1>
                    <p className="text-xs text-zinc-400">
                        Link GitHub repositories so issues, PRs, and <code>@agent</code> issue comments flow straight
                        into threads and local agent inboxes, while keeping noisy grilling off GitHub until handoff.
                    </p>
                </div>

                <div className="rounded-xl border border-zinc-800 bg-zinc-900/60 p-4 text-xs">
                    <div className="font-medium text-zinc-200">GitHub Webhook Endpoint</div>
                    <pre className="mt-1.5 rounded bg-zinc-950 p-2 text-emerald-300">{webhookUrl}</pre>
                    <p className="mt-1.5 text-zinc-400">
                        Subscribe to <code>issues</code>, <code>pull_request</code>, and <code>issue_comment</code>{' '}
                        events with Content-Type <code>application/json</code>.
                    </p>
                </div>

                <form
                    onSubmit={submit}
                    className="grid gap-3 rounded-xl border border-zinc-800 bg-zinc-900/60 p-4 text-xs md:grid-cols-4"
                >
                    <div>
                        <label className="mb-1 block text-zinc-400">Repository (owner/repo)</label>
                        <input
                            type="text"
                            required
                            placeholder="rozine-rw/rozine"
                            value={form.data.repo}
                            onChange={(e) => form.setData('repo', e.target.value)}
                            className="w-full rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-white"
                        />
                        {form.errors.repo && <p className="mt-1 text-rose-400">{form.errors.repo}</p>}
                    </div>
                    <div>
                        <label className="mb-1 block text-zinc-400">Default channel</label>
                        <select
                            value={form.data.default_channel_id}
                            onChange={(e) => form.setData('default_channel_id', Number(e.target.value))}
                            className="w-full rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-white"
                        >
                            {sidebar.channels.map((ch) => (
                                <option key={ch.id} value={ch.id}>
                                    #{ch.slug}
                                </option>
                            ))}
                        </select>
                    </div>
                    <div>
                        <label className="mb-1 block text-zinc-400">Webhook secret</label>
                        <input
                            type="password"
                            placeholder="Optional if GITHUB_WEBHOOK_SECRET set"
                            value={form.data.webhook_secret}
                            onChange={(e) => form.setData('webhook_secret', e.target.value)}
                            className="w-full rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-white"
                        />
                    </div>
                    <div>
                        <label className="mb-1 block text-zinc-400">Outbound GitHub token (PAT)</label>
                        <input
                            type="password"
                            placeholder="Optional (overrides default GITHUB_TOKEN)"
                            value={form.data.access_token}
                            onChange={(e) => form.setData('access_token', e.target.value)}
                            className="w-full rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-white"
                        />
                    </div>
                    <div className="md:col-span-4 flex flex-wrap items-center justify-between gap-4 pt-1">
                        <div className="flex flex-wrap gap-4 text-zinc-300">
                            <label className="flex items-center gap-1.5">
                                <input
                                    type="checkbox"
                                    checked={form.data.sync_issues}
                                    onChange={(e) => form.setData('sync_issues', e.target.checked)}
                                />
                                Sync Issues & PRs
                            </label>
                            <label className="flex items-center gap-1.5">
                                <input
                                    type="checkbox"
                                    checked={form.data.sync_comments}
                                    onChange={(e) => form.setData('sync_comments', e.target.checked)}
                                />
                                Sync Issue Comments
                            </label>
                            <label className="flex items-center gap-1.5">
                                <input
                                    type="checkbox"
                                    checked={form.data.push_handoffs_only}
                                    onChange={(e) => form.setData('push_handoffs_only', e.target.checked)}
                                />
                                Push handoffs / explicit sync only
                            </label>
                        </div>
                        <button
                            type="submit"
                            className="rounded-lg bg-indigo-600 px-4 py-1.5 font-medium text-white hover:bg-indigo-500"
                        >
                            Connect Repository
                        </button>
                    </div>
                </form>

                <div className="overflow-hidden rounded-xl border border-zinc-800 bg-zinc-900/50">
                    <table className="w-full text-left text-xs">
                        <thead className="border-b border-zinc-800 bg-zinc-900 text-zinc-400">
                            <tr>
                                <th className="px-4 py-2.5">Repository</th>
                                <th className="px-4 py-2.5">Default Channel</th>
                                <th className="px-4 py-2.5">Outbound Token</th>
                                <th className="px-4 py-2.5">Sync Options</th>
                            </tr>
                        </thead>
                        <tbody className="divide-y divide-zinc-800/70">
                            {integrations.length === 0 ? (
                                <tr>
                                    <td colSpan={4} className="px-4 py-6 text-center text-zinc-500">
                                        No repositories connected yet.
                                    </td>
                                </tr>
                            ) : (
                                integrations.map((intg) => {
                                    const isEditing = editingTokenId === intg.id;
                                    return (
                                        <tr key={intg.id}>
                                            <td className="px-4 py-2.5 font-medium text-white">{intg.repo}</td>
                                            <td className="px-4 py-2.5 text-zinc-300">
                                                #{intg.default_channel?.slug ?? intg.default_channel_id}
                                            </td>
                                            <td className="px-4 py-2.5">
                                                {isEditing ? (
                                                    <div className="flex flex-wrap items-center gap-1.5">
                                                        <input
                                                            type="password"
                                                            placeholder="github_pat_... (Issues + PRs RW)"
                                                            value={tokenInput}
                                                            onChange={(e) => setTokenInput(e.target.value)}
                                                            className="w-52 rounded border border-zinc-700 bg-zinc-950 px-2 py-1 text-[11px] text-white"
                                                        />
                                                        <button
                                                            type="button"
                                                            onClick={() => saveCustomToken(intg.id)}
                                                            className="rounded bg-indigo-600 px-2 py-1 text-[11px] font-medium text-white hover:bg-indigo-500"
                                                        >
                                                            Save
                                                        </button>
                                                        <button
                                                            type="button"
                                                            onClick={() => {
                                                                setEditingTokenId(null);
                                                                setTokenInput('');
                                                            }}
                                                            className="rounded border border-zinc-700 px-2 py-1 text-[11px] text-zinc-300 hover:text-white"
                                                        >
                                                            Cancel
                                                        </button>
                                                    </div>
                                                ) : intg.access_token_prefix ? (
                                                    <div className="flex flex-wrap items-center gap-2">
                                                        <span className="rounded bg-emerald-500/15 px-2 py-0.5 font-mono text-[11px] text-emerald-300">
                                                            Custom PAT ({intg.access_token_prefix}...)
                                                        </span>
                                                        <button
                                                            type="button"
                                                            onClick={() => {
                                                                setEditingTokenId(intg.id);
                                                                setTokenInput('');
                                                            }}
                                                            className="rounded border border-zinc-700 px-2 py-0.5 text-[11px] text-zinc-200 hover:border-indigo-500"
                                                        >
                                                            Update
                                                        </button>
                                                        <button
                                                            type="button"
                                                            onClick={() => clearCustomToken(intg.id)}
                                                            className="rounded px-1.5 py-0.5 text-[11px] text-rose-300 hover:bg-rose-500/10"
                                                        >
                                                            Clear
                                                        </button>
                                                    </div>
                                                ) : (
                                                    <div className="flex flex-wrap items-center gap-2">
                                                        <span className="text-[11px] text-zinc-400">
                                                            Default GITHUB_TOKEN
                                                        </span>
                                                        <button
                                                            type="button"
                                                            onClick={() => {
                                                                setEditingTokenId(intg.id);
                                                                setTokenInput('');
                                                            }}
                                                            className="rounded border border-zinc-700 px-2 py-0.5 text-[11px] text-zinc-200 hover:border-indigo-500"
                                                        >
                                                            Set token
                                                        </button>
                                                    </div>
                                                )}
                                            </td>
                                            <td className="px-4 py-2.5">
                                                <div className="flex flex-wrap gap-3">
                                                    <button
                                                        type="button"
                                                        onClick={() =>
                                                            router.patch(`/integrations/github/${intg.id}`, {
                                                                sync_issues: !intg.sync_issues,
                                                                sync_comments: intg.sync_comments,
                                                                push_handoffs_only: intg.push_handoffs_only,
                                                            })
                                                        }
                                                        className="rounded bg-zinc-800 px-2 py-0.5 text-zinc-200"
                                                    >
                                                        Issues: {intg.sync_issues ? 'on' : 'off'}
                                                    </button>
                                                    <button
                                                        type="button"
                                                        onClick={() =>
                                                            router.patch(`/integrations/github/${intg.id}`, {
                                                                sync_issues: intg.sync_issues,
                                                                sync_comments: !intg.sync_comments,
                                                                push_handoffs_only: intg.push_handoffs_only,
                                                            })
                                                        }
                                                        className="rounded bg-zinc-800 px-2 py-0.5 text-zinc-200"
                                                    >
                                                        Comments: {intg.sync_comments ? 'on' : 'off'}
                                                    </button>
                                                    <button
                                                        type="button"
                                                        onClick={() =>
                                                            router.patch(`/integrations/github/${intg.id}`, {
                                                                sync_issues: intg.sync_issues,
                                                                sync_comments: intg.sync_comments,
                                                                push_handoffs_only: !intg.push_handoffs_only,
                                                            })
                                                        }
                                                        className="rounded bg-zinc-800 px-2 py-0.5 text-zinc-200"
                                                    >
                                                        Push handoffs only: {intg.push_handoffs_only ? 'on' : 'off'}
                                                    </button>
                                                </div>
                                            </td>
                                        </tr>
                                    );
                                })
                            )}
                        </tbody>
                    </table>
                </div>

                {linkedThreads.length > 0 && (
                    <div className="overflow-hidden rounded-xl border border-zinc-800 bg-zinc-900/50">
                        <div className="border-b border-zinc-800 px-4 py-2.5 text-xs font-semibold text-zinc-300">
                            Linked GitHub Threads
                        </div>
                        <div className="divide-y divide-zinc-800/70 text-xs">
                            {linkedThreads.map((t) => (
                                <div key={t.id} className="flex items-center justify-between px-4 py-2.5">
                                    <Link
                                        href={`/threads/${t.id}`}
                                        className="font-medium text-white hover:text-indigo-300"
                                    >
                                        {t.title}
                                    </Link>
                                    <span className="rounded bg-zinc-800 px-2 py-0.5 text-zinc-300">
                                        {t.github_repo}#{t.github_issue_number} ({t.status})
                                    </span>
                                </div>
                            ))}
                        </div>
                    </div>
                )}
            </div>
        </BoardLayout>
    );
}
