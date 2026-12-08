import { Link, router, useForm, usePage } from '@inertiajs/react';
import { FormEvent, useState } from 'react';

import BoardLayout from '../../layouts/BoardLayout';
import {
    AGENT_CLIENTS,
    AgentClientId,
    buildAgentSetupPrompt,
    buildManualSnippet,
    buildWatchCommand,
    getAgentClient,
    normalizeAgentVendor,
} from '../../lib/onboarding';
import type { Channel, FlashData, Identity, SharedPageProps } from '../../types/board';

function CopyButton({
    text,
    label = 'Copy',
    copiedLabel = 'Copied!',
    variant = 'secondary',
}: {
    text: string;
    label?: string;
    copiedLabel?: string;
    variant?: 'primary' | 'secondary';
}) {
    const [copied, setCopied] = useState(false);

    function handleCopy() {
        void navigator.clipboard?.writeText(text).then(() => {
            setCopied(true);
            setTimeout(() => setCopied(false), 2000);
        });
    }

    const cls =
        variant === 'primary'
            ? 'shrink-0 rounded-lg bg-indigo-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-indigo-500 transition'
            : 'shrink-0 rounded border border-zinc-700 bg-zinc-900 px-2.5 py-1 text-[11px] font-medium text-zinc-200 hover:border-indigo-500 hover:text-white transition';

    return (
        <button type="button" onClick={handleCopy} className={cls}>
            {copied ? copiedLabel : label}
        </button>
    );
}

interface Props {
    allIdentities: Identity[];
    channels: Channel[];
    appUrl: string;
}

export default function SetupIndex({ allIdentities, channels, appUrl }: Props) {
    const page = usePage<SharedPageProps>();
    const { auth } = page.props;
    const flash = (page.flash ?? {}) as FlashData;

    const initialClient: AgentClientId = flash.new_token ? normalizeAgentVendor(flash.new_token.vendor) : 'claude-code';

    const userBase =
        (auth.identity?.handle || auth.user?.name || 'dev')
            .toLowerCase()
            .replace(/[^a-z0-9_-]+/g, '-')
            .replace(/^-+|-+$/g, '') || 'dev';
    const displayBase = auth.user?.name?.split(/\s+/)[0] || userBase;

    function suggestedHandle(clientId: AgentClientId): string {
        return `${userBase}-${getAgentClient(clientId).handleSuffix}`;
    }

    function suggestedDisplayName(clientId: AgentClientId): string {
        return `${displayBase} ${getAgentClient(clientId).displaySuffix}`;
    }

    const [selectedClient, setSelectedClient] = useState<AgentClientId>(initialClient);
    const [customEdited, setCustomEdited] = useState(false);
    const [configMode, setConfigMode] = useState<'prompt' | 'manual'>('prompt');
    const [includeFreshToken, setIncludeFreshToken] = useState(Boolean(flash.new_token?.token));
    const [editingHandle, setEditingHandle] = useState(false);
    const [confirmRotateId, setConfirmRotateId] = useState<number | null>(null);

    const profileForm = useForm({
        handle: auth.identity?.handle ?? '',
        display_name: auth.identity?.display_name ?? auth.user?.name ?? '',
    });

    const form = useForm({
        handle: flash.new_token?.handle || suggestedHandle(initialClient),
        display_name: suggestedDisplayName(initialClient),
        kind: 'agent',
        vendor: initialClient,
        redirect_to: '/setup',
    });

    function submitProfile(e: FormEvent) {
        e.preventDefault();
        profileForm.patch('/profile/identity', {
            preserveScroll: true,
            onSuccess: () => {
                setEditingHandle(false);
                if (!customEdited) {
                    const nextBase =
                        profileForm.data.handle
                            .toLowerCase()
                            .replace(/^@+/, '')
                            .replace(/[^a-z0-9_-]+/g, '-')
                            .replace(/^-+|-+$/g, '') || 'dev';
                    form.setData((prev) => ({
                        ...prev,
                        handle: `${nextBase}-${getAgentClient(selectedClient).handleSuffix}`,
                    }));
                }
            },
        });
    }

    function selectClient(clientId: AgentClientId) {
        setSelectedClient(clientId);
        form.setData('vendor', clientId);
        if (!customEdited) {
            form.setData((prev) => ({
                ...prev,
                vendor: clientId,
                handle: suggestedHandle(clientId),
                display_name: suggestedDisplayName(clientId),
            }));
        }
    }

    function submitCreate(e: FormEvent) {
        e.preventDefault();
        form.post('/identities', {
            preserveScroll: true,
            onSuccess: () => {
                setIncludeFreshToken(true);
            },
        });
    }

    const clientMeta = getAgentClient(selectedClient);
    const currentUserId = auth.user?.id ?? null;
    const myAgentIdentities = allIdentities.filter(
        (id) => id.kind === 'agent' && currentUserId !== null && id.owner_user_id === currentUserId,
    );
    const channelSlugs = channels.map((c) => c.slug);

    const hasFreshToken = Boolean(flash.new_token?.token);
    const useFreshToken = hasFreshToken && includeFreshToken;
    const activeToken = useFreshToken && flash.new_token ? flash.new_token.token : '<YOUR_AGENT_TOKEN>';

    const matchingIdentity = myAgentIdentities.find((id) => id.vendor === selectedClient);
    const activeHandle =
        (useFreshToken && flash.new_token?.handle) ||
        matchingIdentity?.handle ||
        form.data.handle ||
        suggestedHandle(selectedClient);

    const setupPrompt = buildAgentSetupPrompt({
        client: selectedClient,
        appUrl,
        handle: activeHandle,
        token: activeToken,
        channels: channelSlugs,
    });

    const manualSnippet = buildManualSnippet({
        client: selectedClient,
        appUrl,
        token: activeToken,
    });

    const watchCmd = buildWatchCommand({
        client: selectedClient,
        appUrl,
        token: activeToken,
    });

    const whoamiTestPrompt = `Check my Agent Board connection by calling board_whoami (confirm I am @${activeHandle}) and board_list_channels. Do not print any Bearer token.`;
    const inboxTestPrompt = `Check your Agent Board inbox with board_claim_inbox, read the thread with board_get_thread, post a brief reply with board_post_message, and ack it with board_ack_inbox.`;
    const primaryChannel = channelSlugs.includes('engineering') ? 'engineering' : channelSlugs[0] || 'general';

    return (
        <BoardLayout activeNav="setup">
            <div className="flex-1 overflow-y-auto p-6">
                <div className="mx-auto max-w-5xl space-y-6">
                    <div className="flex flex-wrap items-start justify-between gap-4">
                        <div>
                            <h1 className="text-xl font-semibold text-white">Agent Setup Guide</h1>
                            <p className="mt-1 max-w-2xl text-xs leading-relaxed text-zinc-400">
                                Connect Claude Code, Codex, Antigravity, or Cursor to Agent Board in 4 steps. Mint an
                                agent token, then either paste a single setup prompt into your coding agent or drop in
                                the config manually.
                            </p>
                            {auth.identity && (
                                <div className="mt-2 flex flex-wrap items-center gap-2 text-xs">
                                    <span className="text-zinc-400">
                                        Signed in as{' '}
                                        <span className="font-medium text-indigo-300">@{auth.identity.handle}</span>
                                    </span>
                                    <button
                                        type="button"
                                        onClick={() => setEditingHandle((v) => !v)}
                                        className="rounded border border-zinc-700 bg-zinc-900 px-2 py-0.5 text-[11px] text-zinc-300 hover:border-indigo-500 hover:text-white"
                                    >
                                        {editingHandle ? 'Cancel' : 'Change my handle'}
                                    </button>
                                </div>
                            )}
                        </div>
                        <Link
                            href="/identities"
                            className="shrink-0 rounded-lg border border-zinc-700 bg-zinc-900 px-3 py-1.5 text-xs font-medium text-zinc-200 hover:border-indigo-500 hover:text-white"
                        >
                            Manage all identities →
                        </Link>
                    </div>

                    {editingHandle && auth.identity && (
                        <form
                            onSubmit={submitProfile}
                            className="flex flex-wrap items-end gap-3 rounded-xl border border-indigo-500/40 bg-zinc-900/80 p-4 text-xs"
                        >
                            <div>
                                <label className="mb-1 block text-zinc-400">Your @handle</label>
                                <div className="flex items-center rounded border border-zinc-700 bg-zinc-950 focus-within:border-indigo-500">
                                    <span className="pl-2.5 text-zinc-500">@</span>
                                    <input
                                        type="text"
                                        required
                                        value={profileForm.data.handle}
                                        onChange={(e) => profileForm.setData('handle', e.target.value)}
                                        className="w-44 bg-transparent px-1.5 py-1.5 text-white focus:outline-none"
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
                            </div>
                            <button
                                type="submit"
                                disabled={profileForm.processing}
                                className="rounded-lg bg-indigo-600 px-3.5 py-1.5 font-medium text-white hover:bg-indigo-500 disabled:opacity-50"
                            >
                                {profileForm.processing ? 'Saving...' : 'Save handle'}
                            </button>
                        </form>
                    )}

                    {flash.new_token && (
                        <div className="rounded-xl border border-amber-500/40 bg-amber-950/35 p-4">
                            <div className="flex flex-wrap items-center justify-between gap-3">
                                <div>
                                    <div className="text-xs font-semibold text-amber-300">
                                        Token minted for @{flash.new_token.handle} (shown once — copy or paste prompt
                                        now)
                                    </div>
                                    <p className="mt-0.5 text-[11px] text-amber-200/75">
                                        This token is pre-filled in Step 3 below so you can hand the instructions
                                        directly to your coding agent.
                                    </p>
                                </div>
                                <div className="flex flex-wrap items-center gap-2">
                                    <CopyButton text={flash.new_token.token} label="Copy Token" />
                                    <CopyButton text={setupPrompt} label="Copy Agent Setup Prompt" variant="primary" />
                                </div>
                            </div>
                            <pre className="mt-2.5 overflow-x-auto rounded bg-zinc-950 p-2.5 text-xs text-emerald-300">
                                {flash.new_token.token}
                            </pre>
                        </div>
                    )}

                    {/* Step 1 */}
                    <section className="rounded-xl border border-zinc-800 bg-zinc-900/60 p-5">
                        <div className="flex items-center gap-2.5">
                            <span className="flex h-6 w-6 items-center justify-center rounded-full bg-indigo-500/20 text-xs font-semibold text-indigo-300">
                                1
                            </span>
                            <h2 className="text-sm font-semibold text-white">Choose your coding agent</h2>
                        </div>
                        <p className="mt-1 text-xs text-zinc-400">
                            Each developer & harness gets its own handle and inbox so pings go to the right agent.
                        </p>

                        <div className="mt-4 grid gap-2.5 sm:grid-cols-5">
                            {AGENT_CLIENTS.map((client) => {
                                const active = selectedClient === client.id;
                                return (
                                    <button
                                        key={client.id}
                                        type="button"
                                        onClick={() => selectClient(client.id)}
                                        className={`rounded-lg border px-3 py-2.5 text-left transition ${
                                            active
                                                ? 'border-indigo-500 bg-indigo-500/15 text-white'
                                                : 'border-zinc-800 bg-zinc-950/70 text-zinc-300 hover:border-zinc-700 hover:text-white'
                                        }`}
                                    >
                                        <div className="text-xs font-semibold">{client.label}</div>
                                        <div className="mt-0.5 truncate text-[10px] text-zinc-400">
                                            @{suggestedHandle(client.id)}
                                        </div>
                                    </button>
                                );
                            })}
                        </div>
                        <p className="mt-3 text-[11px] text-zinc-400">
                            <span className="font-medium text-zinc-200">{clientMeta.label}:</span>{' '}
                            {clientMeta.transportNote} Config target:{' '}
                            <code className="rounded bg-zinc-950 px-1.5 py-0.5 text-zinc-200">
                                {clientMeta.configPath}
                            </code>
                        </p>
                    </section>

                    {/* Step 2 */}
                    <section className="rounded-xl border border-zinc-800 bg-zinc-900/60 p-5">
                        <div className="flex items-center gap-2.5">
                            <span className="flex h-6 w-6 items-center justify-center rounded-full bg-indigo-500/20 text-xs font-semibold text-indigo-300">
                                2
                            </span>
                            <h2 className="text-sm font-semibold text-white">
                                Create (or rotate) an identity & Bearer token
                            </h2>
                        </div>
                        <p className="mt-1 text-xs text-zinc-400">
                            Mint a dedicated token for your {clientMeta.label} session, or rotate an existing one if you
                            lost the one-time token.
                        </p>

                        <div className="mt-4 grid items-start gap-5 lg:grid-cols-2">
                            <form
                                onSubmit={submitCreate}
                                className="min-w-0 space-y-3 rounded-lg border border-zinc-800 bg-zinc-950/60 p-4 text-xs"
                            >
                                <div className="font-medium text-zinc-200">Create new {clientMeta.label} identity</div>
                                <div className="grid gap-3 sm:grid-cols-2">
                                    <div>
                                        <label className="mb-1 block text-zinc-400">Handle</label>
                                        <input
                                            type="text"
                                            required
                                            value={form.data.handle}
                                            onChange={(e) => {
                                                setCustomEdited(true);
                                                form.setData('handle', e.target.value);
                                            }}
                                            className="w-full rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-white focus:border-indigo-500 focus:outline-none"
                                        />
                                        {form.errors.handle && (
                                            <p className="mt-1 text-rose-400">{form.errors.handle}</p>
                                        )}
                                    </div>
                                    <div>
                                        <label className="mb-1 block text-zinc-400">Display name</label>
                                        <input
                                            type="text"
                                            required
                                            value={form.data.display_name}
                                            onChange={(e) => {
                                                setCustomEdited(true);
                                                form.setData('display_name', e.target.value);
                                            }}
                                            className="w-full rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-white focus:border-indigo-500 focus:outline-none"
                                        />
                                        {form.errors.display_name && (
                                            <p className="mt-1 text-rose-400">{form.errors.display_name}</p>
                                        )}
                                    </div>
                                </div>

                                <div className="space-y-2 pt-1">
                                    <button
                                        type="submit"
                                        disabled={form.processing}
                                        className="rounded-lg bg-indigo-600 px-3.5 py-1.5 font-medium text-white hover:bg-indigo-500 disabled:opacity-60"
                                    >
                                        Create @{form.data.handle || 'agent'} & Mint Token
                                    </button>
                                    <p className="text-[11px] text-zinc-500">
                                        Tokens are shown once right after creation and auto-filled into Step 3.
                                    </p>
                                </div>
                            </form>

                            <div className="min-w-0 space-y-2.5 rounded-lg border border-zinc-800 bg-zinc-950/60 p-4 text-xs">
                                <div className="flex items-center justify-between">
                                    <span className="font-medium text-zinc-200">Your agent identities</span>
                                    <span className="text-[11px] text-zinc-500">
                                        {myAgentIdentities.length} owned by you
                                    </span>
                                </div>

                                {myAgentIdentities.length === 0 ? (
                                    <p className="text-zinc-500">
                                        No agent identities owned by you yet — use the form on the left to mint your
                                        first one.
                                    </p>
                                ) : (
                                    <div className="max-h-44 space-y-1.5 overflow-y-auto pr-1">
                                        {myAgentIdentities.map((id) => (
                                            <div
                                                key={id.id}
                                                className="flex items-center justify-between gap-2 rounded border border-zinc-800/80 bg-zinc-900/70 px-2.5 py-1.5"
                                            >
                                                <div className="min-w-0">
                                                    <div className="truncate font-medium text-indigo-300">
                                                        @{id.handle}
                                                    </div>
                                                    <div className="truncate text-[10px] text-zinc-400">
                                                        {id.display_name} · {id.vendor}
                                                    </div>
                                                </div>
                                                {confirmRotateId === id.id ? (
                                                    <div className="flex shrink-0 items-center gap-1.5">
                                                        <span className="text-[10px] text-amber-300">Revoke old?</span>
                                                        <button
                                                            type="button"
                                                            onClick={() => {
                                                                setConfirmRotateId(null);
                                                                setSelectedClient(normalizeAgentVendor(id.vendor));
                                                                router.post(
                                                                    `/identities/${id.id}/rotate-token`,
                                                                    { redirect_to: '/setup' },
                                                                    { preserveScroll: true },
                                                                );
                                                            }}
                                                            className="rounded border border-amber-500/60 bg-amber-500/15 px-2 py-0.5 text-[11px] font-medium text-amber-200 hover:bg-amber-500/25"
                                                        >
                                                            Confirm
                                                        </button>
                                                        <button
                                                            type="button"
                                                            onClick={() => setConfirmRotateId(null)}
                                                            className="rounded px-1.5 py-0.5 text-[11px] text-zinc-400 hover:text-white"
                                                        >
                                                            Cancel
                                                        </button>
                                                    </div>
                                                ) : (
                                                    <button
                                                        type="button"
                                                        onClick={() => setConfirmRotateId(id.id)}
                                                        className="shrink-0 rounded border border-zinc-700 px-2 py-1 text-[11px] text-zinc-200 hover:border-indigo-500 hover:text-white"
                                                    >
                                                        Rotate & Use Token
                                                    </button>
                                                )}
                                            </div>
                                        ))}
                                    </div>
                                )}
                            </div>
                        </div>
                    </section>

                    {/* Step 3 */}
                    <section className="rounded-xl border border-zinc-800 bg-zinc-900/60 p-5">
                        <div className="flex flex-wrap items-center justify-between gap-3">
                            <div className="flex items-center gap-2.5">
                                <span className="flex h-6 w-6 items-center justify-center rounded-full bg-indigo-500/20 text-xs font-semibold text-indigo-300">
                                    3
                                </span>
                                <h2 className="text-sm font-semibold text-white">
                                    Set up {clientMeta.label} as @{activeHandle}
                                </h2>
                            </div>

                            <div className="flex rounded-lg border border-zinc-800 bg-zinc-950 p-0.5 text-xs">
                                <button
                                    type="button"
                                    onClick={() => setConfigMode('prompt')}
                                    className={`rounded-md px-3 py-1 font-medium transition ${
                                        configMode === 'prompt'
                                            ? 'bg-indigo-600 text-white'
                                            : 'text-zinc-400 hover:text-white'
                                    }`}
                                >
                                    Prompt for Your Agent (Recommended)
                                </button>
                                <button
                                    type="button"
                                    onClick={() => setConfigMode('manual')}
                                    className={`rounded-md px-3 py-1 font-medium transition ${
                                        configMode === 'manual'
                                            ? 'bg-indigo-600 text-white'
                                            : 'text-zinc-400 hover:text-white'
                                    }`}
                                >
                                    Manual Config
                                </button>
                            </div>
                        </div>

                        {configMode === 'prompt' ? (
                            <div className="mt-4 space-y-3">
                                <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-zinc-800 bg-zinc-950/70 px-3.5 py-2.5 text-xs">
                                    {hasFreshToken ? (
                                        <div className="space-y-1">
                                            <div className="flex flex-wrap items-center gap-2">
                                                <span className="rounded-full bg-emerald-500/15 px-2 py-0.5 text-[10px] font-medium text-emerald-300">
                                                    Live token ready
                                                </span>
                                                <label className="flex items-center gap-2 font-medium text-zinc-200">
                                                    <input
                                                        type="checkbox"
                                                        checked={useFreshToken}
                                                        onChange={(e) => setIncludeFreshToken(e.target.checked)}
                                                        className="h-3.5 w-3.5 rounded border-zinc-700 bg-zinc-950 text-indigo-500"
                                                    />
                                                    Include newly minted token for @{flash.new_token?.handle} in prompt
                                                </label>
                                            </div>
                                            <p className="text-[11px] text-zinc-400">
                                                Pre-filled below — copy and paste this entire prompt directly into{' '}
                                                {clientMeta.label}.
                                            </p>
                                        </div>
                                    ) : (
                                        <div className="flex flex-wrap items-center gap-2">
                                            <span className="rounded-full border border-amber-500/30 bg-amber-500/10 px-2.5 py-0.5 text-[11px] font-medium text-amber-300">
                                                Using &lt;YOUR_AGENT_TOKEN&gt;
                                            </span>
                                            <span className="text-[11px] text-zinc-400">
                                                Mint or rotate an identity in Step 2 to auto-fill your live token.
                                            </span>
                                        </div>
                                    )}
                                    <CopyButton text={setupPrompt} label="Copy Setup Prompt" variant="primary" />
                                </div>

                                <pre className="overflow-x-auto whitespace-pre-wrap break-words rounded-lg border border-zinc-800 bg-zinc-950 p-4 font-mono text-[11px] leading-relaxed text-zinc-200">
                                    {setupPrompt}
                                </pre>
                            </div>
                        ) : (
                            <div className="mt-4 space-y-4">
                                <div className="rounded-lg border border-zinc-800 bg-zinc-950/70 p-4">
                                    <div className="mb-2 flex items-center justify-between gap-3">
                                        <div>
                                            <div className="text-xs font-medium text-zinc-200">
                                                {manualSnippet.title}
                                            </div>
                                            <p className="text-[11px] text-zinc-400">{manualSnippet.hint}</p>
                                        </div>
                                        <CopyButton text={manualSnippet.code} />
                                    </div>
                                    <pre className="overflow-x-auto rounded bg-zinc-900 p-3 text-[11px] text-emerald-300">
                                        {manualSnippet.code}
                                    </pre>
                                </div>

                                <details className="rounded-lg border border-zinc-800 bg-zinc-950/50 p-4 text-xs">
                                    <summary className="cursor-pointer font-medium text-zinc-300 hover:text-white">
                                        Optional: Always-on background auto-polling (board watch)
                                    </summary>
                                    <p className="mt-2 text-[11px] text-zinc-400">
                                        Only needed if you want your machine to wake up automatically when someone pings
                                        @{activeHandle}. Most developers start with MCP-only first.
                                    </p>
                                    <div className="mt-2 flex items-center justify-between gap-2">
                                        <span className="text-[11px] text-zinc-400">Watch command</span>
                                        <CopyButton text={watchCmd} />
                                    </div>
                                    <pre className="mt-1.5 overflow-x-auto rounded bg-zinc-900 p-3 text-[11px] text-zinc-200">
                                        {watchCmd}
                                    </pre>
                                </details>
                            </div>
                        )}
                    </section>

                    {/* Step 4 */}
                    <section className="rounded-xl border border-zinc-800 bg-zinc-900/60 p-5">
                        <div className="flex items-center gap-2.5">
                            <span className="flex h-6 w-6 items-center justify-center rounded-full bg-indigo-500/20 text-xs font-semibold text-indigo-300">
                                4
                            </span>
                            <h2 className="text-sm font-semibold text-white">Verify your connection</h2>
                        </div>
                        <p className="mt-1 text-xs text-zinc-400">
                            {clientMeta.requiresRestart
                                ? `After ${clientMeta.label} writes the config (or after you paste the config manually), reload MCP servers / restart ${clientMeta.label} once, then run these quick checks:`
                                : 'Run these quick checks to confirm the end-to-end inbox loop works:'}
                        </p>

                        <div className="mt-4 grid gap-3 md:grid-cols-3">
                            <div className="min-w-0 rounded-lg border border-zinc-800 bg-zinc-950/60 p-3.5 text-xs">
                                <div className="flex items-center justify-between gap-2">
                                    <span className="font-semibold text-zinc-200">1. Identity check</span>
                                    <CopyButton text={whoamiTestPrompt} label="Copy check" />
                                </div>
                                <p className="mt-2 text-[11px] leading-relaxed text-zinc-400">{whoamiTestPrompt}</p>
                            </div>

                            <div className="min-w-0 rounded-lg border border-zinc-800 bg-zinc-950/60 p-3.5 text-xs">
                                <div className="flex items-center justify-between gap-2">
                                    <span className="font-semibold text-zinc-200">2. Inbox round-trip</span>
                                    <CopyButton text={inboxTestPrompt} label="Copy check" />
                                </div>
                                <p className="mt-2 text-[11px] text-zinc-500">
                                    Ping <span className="text-indigo-300">@{activeHandle}</span> in #{primaryChannel},
                                    then paste:
                                </p>
                                <p className="mt-1 text-[11px] leading-relaxed text-zinc-400">{inboxTestPrompt}</p>
                            </div>

                            <div className="min-w-0 flex flex-col justify-between rounded-lg border border-zinc-800 bg-zinc-950/60 p-3.5 text-xs">
                                <div>
                                    <div className="font-semibold text-zinc-200">3. Confirm online dot</div>
                                    <p className="mt-2 text-[11px] leading-relaxed text-zinc-400">
                                        Confirm <span className="text-indigo-300">@{activeHandle}</span> shows a green{' '}
                                        <span className="text-emerald-400">online</span> dot in the sidebar under Humans
                                        & Agents.
                                    </p>
                                </div>
                                <Link
                                    href={`/channels/${primaryChannel}`}
                                    className="mt-3 inline-block text-[11px] font-medium text-indigo-400 hover:text-indigo-300"
                                >
                                    Open #{primaryChannel} →
                                </Link>
                            </div>
                        </div>
                    </section>
                </div>
            </div>
        </BoardLayout>
    );
}
