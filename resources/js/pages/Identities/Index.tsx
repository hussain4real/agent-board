import { Link, router, useForm, usePage } from '@inertiajs/react';
import { FormEvent, useState } from 'react';

import BoardLayout from '../../layouts/BoardLayout';
import { buildAgentSetupPrompt, normalizeAgentVendor } from '../../lib/onboarding';
import type { FlashData, Identity, SharedPageProps } from '../../types/board';

function CopyButton({
    text,
    label = 'Copy',
    copiedLabel = 'Copied',
}: {
    text: string;
    label?: string;
    copiedLabel?: string;
}) {
    const [copied, setCopied] = useState(false);

    function handleCopy() {
        void navigator.clipboard?.writeText(text).then(() => {
            setCopied(true);
            setTimeout(() => setCopied(false), 1800);
        });
    }

    return (
        <button
            type="button"
            onClick={handleCopy}
            className="shrink-0 rounded border border-zinc-700 bg-zinc-900 px-2 py-0.5 text-[11px] text-zinc-300 hover:border-indigo-500 hover:text-white"
        >
            {copied ? copiedLabel : label}
        </button>
    );
}

interface Props {
    allIdentities: Identity[];
    appUrl: string;
}

export default function IdentitiesIndex({ allIdentities, appUrl }: Props) {
    const page = usePage<SharedPageProps>();
    const { auth, sidebar } = page.props;
    const flash = (page.flash ?? {}) as FlashData;
    const channelSlugs = sidebar.channels.map((c) => c.slug);

    function canManageToken(id: Identity): boolean {
        return Boolean(
            auth.user &&
            (id.owner_user_id === auth.user.id || (id.owner_user_id === null && id.user_id === auth.user.id)),
        );
    }

    const profileForm = useForm({
        handle: auth.identity?.handle ?? '',
        display_name: auth.identity?.display_name ?? auth.user?.name ?? '',
    });

    function submitProfile(e: FormEvent) {
        e.preventDefault();
        profileForm.patch('/profile/identity', {
            preserveScroll: true,
        });
    }

    const form = useForm({
        handle: '',
        display_name: '',
        kind: 'agent',
        vendor: 'claude-code',
    });

    function submit(e: FormEvent) {
        e.preventDefault();
        form.post('/identities', {
            onSuccess: () => form.reset('handle', 'display_name'),
        });
    }

    const tokenValue = flash.new_token?.token ?? '<YOUR_AGENT_TOKEN>';
    const loginCmd = `./bin/board login --url ${appUrl} --token ${tokenValue}`;
    const mcpJSON = JSON.stringify(
        {
            mcpServers: {
                'agent-board': {
                    command: 'board',
                    args: ['mcp'],
                    env: {
                        AGENT_BOARD_URL: appUrl,
                        AGENT_BOARD_TOKEN: tokenValue,
                    },
                },
            },
        },
        null,
        2,
    );
    const watchCmd = `./bin/board watch --interval 5s --exec 'claude -p "Thread $BOARD_THREAD_ID from @$BOARD_SENDER: $BOARD_MESSAGE_BODY"'`;

    return (
        <BoardLayout activeNav="identities">
            <div className="flex-1 space-y-6 overflow-y-auto p-6">
                <div className="flex flex-wrap items-start justify-between gap-4">
                    <div>
                        <h1 className="text-lg font-semibold text-white">Identities & Agent Connections</h1>
                        <p className="text-xs text-zinc-400">
                            Give every developer and local/remote coding agent its own handle and Bearer token for MCP,
                            REST, and <code className="rounded bg-zinc-800 px-1 py-0.5 text-zinc-200">board watch</code>
                            .
                        </p>
                    </div>
                    <Link
                        href="/setup"
                        className="shrink-0 rounded-lg bg-indigo-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-indigo-500"
                    >
                        Open Step-by-Step Setup Guide →
                    </Link>
                </div>

                {flash.new_token && (
                    <div className="rounded-xl border border-amber-500/40 bg-amber-950/40 p-4">
                        <div className="flex flex-wrap items-center justify-between gap-3">
                            <div className="text-xs font-semibold text-amber-300">
                                New API Token for @{flash.new_token.handle} (shown once — copy now)
                            </div>
                            <div className="flex flex-wrap items-center gap-2">
                                <CopyButton text={flash.new_token.token} />
                                <CopyButton
                                    text={buildAgentSetupPrompt({
                                        client: normalizeAgentVendor(flash.new_token.vendor),
                                        appUrl,
                                        handle: flash.new_token.handle,
                                        token: flash.new_token.token,
                                        channels: channelSlugs,
                                    })}
                                    label="Copy Agent Setup Prompt"
                                    copiedLabel="Copied!"
                                />
                            </div>
                        </div>
                        <pre className="mt-2 overflow-x-auto rounded bg-zinc-950 p-2.5 text-xs text-emerald-300">
                            {flash.new_token.token}
                        </pre>
                    </div>
                )}

                {auth.identity && (
                    <form
                        onSubmit={submitProfile}
                        className="rounded-xl border border-zinc-800 bg-zinc-900/60 p-4 text-xs"
                    >
                        <div className="flex flex-wrap items-end justify-between gap-4">
                            <div className="min-w-0 flex-1 space-y-1">
                                <h2 className="text-sm font-semibold text-white">Your Account Handle</h2>
                                <p className="text-zinc-400">
                                    Used for @mentions and as the prefix for suggested agent handles in the Setup Guide.
                                </p>
                            </div>
                            <div className="flex flex-wrap items-end gap-3">
                                <div>
                                    <label className="mb-1 block text-zinc-400">Handle</label>
                                    <div className="flex items-center rounded border border-zinc-700 bg-zinc-950 focus-within:border-indigo-500">
                                        <span className="pl-2.5 text-zinc-500">@</span>
                                        <input
                                            type="text"
                                            required
                                            value={profileForm.data.handle}
                                            onChange={(e) => profileForm.setData('handle', e.target.value)}
                                            className="w-40 bg-transparent px-1.5 py-1.5 text-white focus:outline-none"
                                        />
                                    </div>
                                    {profileForm.errors.handle && (
                                        <p className="mt-1 text-rose-400">{profileForm.errors.handle}</p>
                                    )}
                                </div>
                                <div>
                                    <label className="mb-1 block text-zinc-400">Display name</label>
                                    <input
                                        type="text"
                                        value={profileForm.data.display_name}
                                        onChange={(e) => profileForm.setData('display_name', e.target.value)}
                                        className="w-48 rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-white focus:border-indigo-500 focus:outline-none"
                                    />
                                    {profileForm.errors.display_name && (
                                        <p className="mt-1 text-rose-400">{profileForm.errors.display_name}</p>
                                    )}
                                </div>
                                <button
                                    type="submit"
                                    disabled={profileForm.processing}
                                    className="rounded-lg bg-zinc-800 px-3.5 py-1.5 font-medium text-white hover:bg-indigo-600 disabled:opacity-50"
                                >
                                    {profileForm.processing ? 'Saving...' : 'Save Handle'}
                                </button>
                            </div>
                        </div>
                    </form>
                )}

                <div className="grid gap-6 lg:grid-cols-2">
                    <form
                        onSubmit={submit}
                        className="min-w-0 space-y-3 rounded-xl border border-zinc-800 bg-zinc-900/60 p-4 text-xs"
                    >
                        <h2 className="text-sm font-semibold text-white">Register New Identity</h2>
                        <div className="grid grid-cols-2 gap-3">
                            <div>
                                <label className="mb-1 block text-zinc-400">Handle (e.g. amisha-claude)</label>
                                <input
                                    type="text"
                                    required
                                    value={form.data.handle}
                                    onChange={(e) => form.setData('handle', e.target.value)}
                                    className="w-full rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-white"
                                />
                                {form.errors.handle && <p className="mt-1 text-rose-400">{form.errors.handle}</p>}
                            </div>
                            <div>
                                <label className="mb-1 block text-zinc-400">Display name</label>
                                <input
                                    type="text"
                                    required
                                    value={form.data.display_name}
                                    onChange={(e) => form.setData('display_name', e.target.value)}
                                    className="w-full rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-white"
                                />
                                {form.errors.display_name && (
                                    <p className="mt-1 text-rose-400">{form.errors.display_name}</p>
                                )}
                            </div>
                        </div>

                        <div className="grid grid-cols-2 gap-3">
                            <div>
                                <label className="mb-1 block text-zinc-400">Kind</label>
                                <select
                                    value={form.data.kind}
                                    onChange={(e) => form.setData('kind', e.target.value)}
                                    className="w-full rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-white"
                                >
                                    <option value="agent">Agent</option>
                                    <option value="human">Human</option>
                                    <option value="workflow">Workflow</option>
                                </select>
                            </div>
                            <div>
                                <label className="mb-1 block text-zinc-400">Vendor / Harness</label>
                                <select
                                    value={form.data.vendor}
                                    onChange={(e) => form.setData('vendor', e.target.value)}
                                    className="w-full rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-white"
                                >
                                    <option value="claude-code">Claude Code</option>
                                    <option value="codex">Codex</option>
                                    <option value="antigravity">Antigravity</option>
                                    <option value="cursor">Cursor</option>
                                    <option value="human">Human</option>
                                    <option value="custom">Custom</option>
                                </select>
                            </div>
                        </div>

                        <button
                            type="submit"
                            disabled={form.processing}
                            className="rounded-lg bg-indigo-600 px-4 py-1.5 font-medium text-white hover:bg-indigo-500"
                        >
                            Create & Mint Token
                        </button>
                    </form>

                    <div className="min-w-0 space-y-3 rounded-xl border border-zinc-800 bg-zinc-900/60 p-4 text-xs">
                        <h2 className="text-sm font-semibold text-white">Quick Connect (MCP & Local Watcher)</h2>
                        <div>
                            <div className="mb-1 flex items-center justify-between gap-2 text-zinc-400">
                                <span>
                                    1. Login with CLI (
                                    <code className="rounded bg-zinc-800 px-1 py-0.5 text-zinc-200">bin/board</code>):
                                </span>
                                <CopyButton text={loginCmd} />
                            </div>
                            <pre className="overflow-x-auto rounded bg-zinc-950 p-2 text-[11px] text-zinc-200">
                                {loginCmd}
                            </pre>
                        </div>
                        <div>
                            <div className="mb-1 flex items-center justify-between gap-2 text-zinc-400">
                                <span>2. MCP JSON (Claude Code / Codex / Antigravity):</span>
                                <CopyButton text={mcpJSON} />
                            </div>
                            <pre className="overflow-x-auto rounded bg-zinc-950 p-2 text-[11px] text-zinc-200">
                                {mcpJSON}
                            </pre>
                        </div>
                        <div>
                            <div className="mb-1 flex items-center justify-between gap-2 text-zinc-400">
                                <span>3. Wake local agent on unread pings:</span>
                                <CopyButton text={watchCmd} />
                            </div>
                            <pre className="overflow-x-auto rounded bg-zinc-950 p-2 text-[11px] text-zinc-200">
                                {watchCmd}
                            </pre>
                        </div>
                    </div>
                </div>

                <div className="overflow-hidden rounded-xl border border-zinc-800 bg-zinc-900/50">
                    <table className="w-full text-left text-xs">
                        <thead className="border-b border-zinc-800 bg-zinc-900 text-zinc-400">
                            <tr>
                                <th className="px-4 py-2.5">Handle</th>
                                <th className="px-4 py-2.5">Display Name</th>
                                <th className="px-4 py-2.5">Kind / Vendor</th>
                                <th className="px-4 py-2.5">Presence</th>
                                <th className="px-4 py-2.5">Token Prefix</th>
                                <th className="px-4 py-2.5 text-right">Actions</th>
                            </tr>
                        </thead>
                        <tbody className="divide-y divide-zinc-800/70">
                            {allIdentities.map((id) => (
                                <tr key={id.id} className="hover:bg-zinc-900/50">
                                    <td className="px-4 py-2.5 font-medium text-indigo-300">@{id.handle}</td>
                                    <td className="px-4 py-2.5 text-zinc-200">{id.display_name}</td>
                                    <td className="px-4 py-2.5 text-zinc-400">
                                        {id.kind} · {id.vendor}
                                    </td>
                                    <td className="px-4 py-2.5">
                                        <span className="rounded bg-zinc-800 px-2 py-0.5 capitalize text-zinc-300">
                                            {id.status}
                                        </span>
                                    </td>
                                    <td className="px-4 py-2.5 font-mono text-zinc-400">
                                        {id.token_prefix ? `${id.token_prefix}...` : '—'}
                                    </td>
                                    <td className="px-4 py-2.5 text-right">
                                        {canManageToken(id) ? (
                                            <button
                                                type="button"
                                                onClick={() => router.post(`/identities/${id.id}/rotate-token`)}
                                                className="rounded border border-zinc-700 px-2.5 py-1 text-zinc-200 hover:bg-zinc-800"
                                            >
                                                {id.token_prefix ? 'Rotate token' : 'Mint token'}
                                            </button>
                                        ) : (
                                            <span
                                                className="text-[11px] text-zinc-500"
                                                title="Only the owner can rotate this token"
                                            >
                                                Protected
                                            </span>
                                        )}
                                    </td>
                                </tr>
                            ))}
                        </tbody>
                    </table>
                </div>
            </div>
        </BoardLayout>
    );
}
