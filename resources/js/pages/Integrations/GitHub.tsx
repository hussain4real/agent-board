import { Head, Link, router, useForm, usePage } from '@inertiajs/react';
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
        <>
            <Head title="GitHub Sync - Agent Board" />
            <BoardLayout activeNav="github">
                <div className="flex-1 space-y-6 overflow-y-auto p-6">
                    <div>
                        <h1 className="text-lg font-semibold tracking-tight text-studio-ink">
                            GitHub issues &amp; pull requests sync
                        </h1>
                        <p className="mt-0.5 text-xs text-studio-ink-muted">
                            Link GitHub repositories so issues, PRs, and{' '}
                            <code className="rounded bg-studio-subtle px-1 py-0.5 font-mono text-studio-ink">
                                @agent
                            </code>{' '}
                            issue comments flow straight into threads and local agent inboxes, while keeping noisy
                            back-and-forth off GitHub until handoff.
                        </p>
                    </div>

                    <div className="rounded-lg border border-studio-border bg-studio-surface p-4 text-xs">
                        <div className="font-semibold text-studio-ink">GitHub webhook endpoint</div>
                        <pre className="mt-2 overflow-x-auto rounded border border-studio-border bg-studio-bg p-2.5 font-mono text-emerald-800">
                            {webhookUrl}
                        </pre>
                        <p className="mt-2 text-studio-ink-muted">
                            Subscribe to{' '}
                            <code className="rounded bg-studio-subtle px-1 py-0.5 font-mono text-studio-ink">
                                issues
                            </code>
                            ,{' '}
                            <code className="rounded bg-studio-subtle px-1 py-0.5 font-mono text-studio-ink">
                                pull_request
                            </code>
                            , and{' '}
                            <code className="rounded bg-studio-subtle px-1 py-0.5 font-mono text-studio-ink">
                                issue_comment
                            </code>{' '}
                            events with Content-Type{' '}
                            <code className="rounded bg-studio-subtle px-1 py-0.5 font-mono text-studio-ink">
                                application/json
                            </code>
                            .
                        </p>
                    </div>

                    <form
                        onSubmit={submit}
                        className="grid gap-3.5 rounded-lg border border-studio-border bg-studio-surface p-4 text-xs md:grid-cols-4"
                    >
                        <div>
                            <label className="mb-1 block font-medium text-studio-ink-muted">
                                Repository (owner/repo)
                            </label>
                            <input
                                type="text"
                                required
                                placeholder="rozine-rw/rozine"
                                value={form.data.repo}
                                onChange={(e) => form.setData('repo', e.target.value)}
                                className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-1.5 font-mono text-studio-ink focus:border-studio-accent focus:bg-studio-surface focus:outline-none"
                            />
                            {form.errors.repo && <p className="mt-1 text-rose-700">{form.errors.repo}</p>}
                        </div>
                        <div>
                            <label className="mb-1 block font-medium text-studio-ink-muted">Default channel</label>
                            <select
                                value={form.data.default_channel_id}
                                onChange={(e) => form.setData('default_channel_id', Number(e.target.value))}
                                className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-1.5 text-studio-ink focus:border-studio-accent focus:bg-studio-surface focus:outline-none"
                            >
                                {sidebar.channels.map((ch) => (
                                    <option key={ch.id} value={ch.id}>
                                        #{ch.slug}
                                    </option>
                                ))}
                            </select>
                        </div>
                        <div>
                            <label className="mb-1 block font-medium text-studio-ink-muted">Webhook secret</label>
                            <input
                                type="password"
                                placeholder="Optional if GITHUB_WEBHOOK_SECRET set"
                                value={form.data.webhook_secret}
                                onChange={(e) => form.setData('webhook_secret', e.target.value)}
                                className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-1.5 text-studio-ink focus:border-studio-accent focus:bg-studio-surface focus:outline-none"
                            />
                        </div>
                        <div>
                            <label className="mb-1 block font-medium text-studio-ink-muted">
                                Outbound GitHub token (PAT)
                            </label>
                            <input
                                type="password"
                                placeholder="Optional (overrides default GITHUB_TOKEN)"
                                value={form.data.access_token}
                                onChange={(e) => form.setData('access_token', e.target.value)}
                                className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-1.5 text-studio-ink focus:border-studio-accent focus:bg-studio-surface focus:outline-none"
                            />
                        </div>
                        <div className="md:col-span-4 flex flex-wrap items-center justify-between gap-4 pt-1">
                            <div className="flex flex-wrap gap-4 text-studio-ink">
                                <label className="flex items-center gap-1.5">
                                    <input
                                        type="checkbox"
                                        checked={form.data.sync_issues}
                                        onChange={(e) => form.setData('sync_issues', e.target.checked)}
                                        className="accent-studio-accent"
                                    />
                                    Sync issues &amp; PRs
                                </label>
                                <label className="flex items-center gap-1.5">
                                    <input
                                        type="checkbox"
                                        checked={form.data.sync_comments}
                                        onChange={(e) => form.setData('sync_comments', e.target.checked)}
                                        className="accent-studio-accent"
                                    />
                                    Sync issue comments
                                </label>
                                <label className="flex items-center gap-1.5">
                                    <input
                                        type="checkbox"
                                        checked={form.data.push_handoffs_only}
                                        onChange={(e) => form.setData('push_handoffs_only', e.target.checked)}
                                        className="accent-studio-accent"
                                    />
                                    Push handoffs / explicit sync only
                                </label>
                            </div>
                            <button
                                type="submit"
                                className="rounded-md bg-studio-accent px-4 py-1.5 font-semibold text-[#FAFAF8] transition-colors duration-150 hover:bg-studio-accent-hover"
                            >
                                Connect repository
                            </button>
                        </div>
                    </form>

                    <div className="overflow-hidden rounded-lg border border-studio-border bg-studio-surface">
                        <table className="w-full text-left text-xs">
                            <thead className="border-b border-studio-border bg-studio-subtle text-studio-ink-muted">
                                <tr>
                                    <th className="px-4 py-2.5 font-semibold">Repository</th>
                                    <th className="px-4 py-2.5 font-semibold">Default channel</th>
                                    <th className="px-4 py-2.5 font-semibold">Outbound token</th>
                                    <th className="px-4 py-2.5 font-semibold">Sync options</th>
                                </tr>
                            </thead>
                            <tbody className="divide-y divide-studio-border">
                                {integrations.length === 0 ? (
                                    <tr>
                                        <td colSpan={4} className="px-4 py-6 text-center text-studio-ink-subtle">
                                            No repositories connected yet.
                                        </td>
                                    </tr>
                                ) : (
                                    integrations.map((intg) => {
                                        const isEditing = editingTokenId === intg.id;
                                        return (
                                            <tr
                                                key={intg.id}
                                                className="transition-colors duration-150 hover:bg-studio-bg"
                                            >
                                                <td className="px-4 py-3 font-mono font-semibold text-studio-ink">
                                                    {intg.repo}
                                                </td>
                                                <td className="px-4 py-3 text-studio-ink-muted">
                                                    #{intg.default_channel?.slug ?? intg.default_channel_id}
                                                </td>
                                                <td className="px-4 py-3">
                                                    {isEditing ? (
                                                        <div className="flex flex-wrap items-center gap-1.5">
                                                            <input
                                                                type="password"
                                                                placeholder="github_pat_... (Issues + PRs RW)"
                                                                value={tokenInput}
                                                                onChange={(e) => setTokenInput(e.target.value)}
                                                                className="w-52 rounded border border-studio-border-strong bg-studio-bg px-2 py-1 text-[11px] text-studio-ink focus:border-studio-accent focus:outline-none"
                                                            />
                                                            <button
                                                                type="button"
                                                                onClick={() => saveCustomToken(intg.id)}
                                                                className="rounded bg-studio-accent px-2.5 py-1 text-[11px] font-medium text-[#FAFAF8] transition-colors duration-150 hover:bg-studio-accent-hover"
                                                            >
                                                                Save
                                                            </button>
                                                            <button
                                                                type="button"
                                                                onClick={() => {
                                                                    setEditingTokenId(null);
                                                                    setTokenInput('');
                                                                }}
                                                                className="rounded border border-studio-border px-2 py-1 text-[11px] text-studio-ink-muted transition-colors duration-150 hover:text-studio-ink"
                                                            >
                                                                Cancel
                                                            </button>
                                                        </div>
                                                    ) : intg.access_token_prefix ? (
                                                        <div className="flex flex-wrap items-center gap-2">
                                                            <span className="rounded border border-emerald-200 bg-emerald-50 px-2 py-0.5 font-mono text-[11px] font-medium text-emerald-800">
                                                                Custom PAT ({intg.access_token_prefix}...)
                                                            </span>
                                                            <button
                                                                type="button"
                                                                onClick={() => {
                                                                    setEditingTokenId(intg.id);
                                                                    setTokenInput('');
                                                                }}
                                                                className="rounded border border-studio-border bg-studio-bg px-2 py-0.5 text-[11px] text-studio-ink transition-colors duration-150 hover:border-studio-border-strong"
                                                            >
                                                                Update
                                                            </button>
                                                            <button
                                                                type="button"
                                                                onClick={() => clearCustomToken(intg.id)}
                                                                className="rounded px-1.5 py-0.5 text-[11px] font-medium text-rose-700 transition-colors duration-150 hover:bg-rose-50"
                                                            >
                                                                Clear
                                                            </button>
                                                        </div>
                                                    ) : (
                                                        <div className="flex flex-wrap items-center gap-2">
                                                            <span className="text-[11px] text-studio-ink-muted">
                                                                Default GITHUB_TOKEN
                                                            </span>
                                                            <button
                                                                type="button"
                                                                onClick={() => {
                                                                    setEditingTokenId(intg.id);
                                                                    setTokenInput('');
                                                                }}
                                                                className="rounded border border-studio-border bg-studio-bg px-2 py-0.5 text-[11px] font-medium text-studio-ink transition-colors duration-150 hover:border-studio-accent hover:text-studio-accent"
                                                            >
                                                                Set token
                                                            </button>
                                                        </div>
                                                    )}
                                                </td>
                                                <td className="px-4 py-3">
                                                    <div className="flex flex-wrap gap-2">
                                                        <button
                                                            type="button"
                                                            onClick={() =>
                                                                router.patch(`/integrations/github/${intg.id}`, {
                                                                    sync_issues: !intg.sync_issues,
                                                                    sync_comments: intg.sync_comments,
                                                                    push_handoffs_only: intg.push_handoffs_only,
                                                                })
                                                            }
                                                            className="rounded border border-studio-border bg-studio-bg px-2.5 py-0.5 text-studio-ink transition-colors duration-150 hover:border-studio-border-strong"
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
                                                            className="rounded border border-studio-border bg-studio-bg px-2.5 py-0.5 text-studio-ink transition-colors duration-150 hover:border-studio-border-strong"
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
                                                            className="rounded border border-studio-border bg-studio-bg px-2.5 py-0.5 text-studio-ink transition-colors duration-150 hover:border-studio-border-strong"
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
                        <div className="overflow-hidden rounded-lg border border-studio-border bg-studio-surface">
                            <div className="border-b border-studio-border bg-studio-subtle px-4 py-2.5 text-xs font-semibold text-studio-ink-muted">
                                Linked GitHub threads
                            </div>
                            <div className="divide-y divide-studio-border text-xs">
                                {linkedThreads.map((t) => (
                                    <div key={t.id} className="flex items-center justify-between px-4 py-3">
                                        <Link
                                            href={`/threads/${t.id}`}
                                            className="font-semibold text-studio-ink transition-colors duration-150 hover:text-studio-accent"
                                        >
                                            {t.title}
                                        </Link>
                                        <span className="rounded border border-studio-border bg-studio-bg px-2 py-0.5 font-mono text-studio-ink-muted tabular-nums">
                                            {t.github_repo}#{t.github_issue_number} ({t.status})
                                        </span>
                                    </div>
                                ))}
                            </div>
                        </div>
                    )}
                </div>
            </BoardLayout>
        </>
    );
}
