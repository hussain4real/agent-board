import { Head, Link, router, useForm, usePage } from '@inertiajs/react';
import { FormEvent, KeyboardEvent, useRef, useState } from 'react';

import { CopyButton } from '../../components/CopyButton';
import { ProjectRoutingDiagram } from '../../components/ProjectRoutingDiagram';
import BoardLayout from '../../layouts/BoardLayout';
import {
    AGENT_CLIENTS,
    AgentClientId,
    buildAgentSetupPrompt,
    buildManualSnippet,
    buildProjectRoutingSetupPrompt,
    buildProjectsConfigSnippet,
    buildWatchCommand,
    getAgentClient,
    normalizeAgentVendor,
} from '../../lib/onboarding';
import type { Channel, FlashData, Identity, SharedPageProps } from '../../types/board';

interface Props {
    allIdentities: Identity[];
    channels: Channel[];
    appUrl: string;
}

export default function SetupIndex({ allIdentities, channels, appUrl }: Props) {
    const page = usePage<SharedPageProps>();
    const { auth, sidebar } = page.props;
    const projects = sidebar.projects ?? [];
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
    const [routingMode, setRoutingMode] = useState<'prompt' | 'manual'>('prompt');
    const [includeFreshToken, setIncludeFreshToken] = useState(Boolean(flash.new_token?.token));
    const [editingHandle, setEditingHandle] = useState(false);
    const [confirmRotateId, setConfirmRotateId] = useState<number | null>(null);
    const configPromptTabRef = useRef<HTMLButtonElement>(null);
    const configManualTabRef = useRef<HTMLButtonElement>(null);
    const routingPromptTabRef = useRef<HTMLButtonElement>(null);
    const routingManualTabRef = useRef<HTMLButtonElement>(null);

    function handleConfigTabKeyDown(e: KeyboardEvent<HTMLButtonElement>) {
        if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') {
            e.preventDefault();
            const next = configMode === 'prompt' ? 'manual' : 'prompt';
            setConfigMode(next);
            if (next === 'prompt') {
                configPromptTabRef.current?.focus();
            } else {
                configManualTabRef.current?.focus();
            }
        }
    }

    function handleRoutingTabKeyDown(e: KeyboardEvent<HTMLButtonElement>) {
        if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') {
            e.preventDefault();
            const next = routingMode === 'prompt' ? 'manual' : 'prompt';
            setRoutingMode(next);
            if (next === 'prompt') {
                routingPromptTabRef.current?.focus();
            } else {
                routingManualTabRef.current?.focus();
            }
        }
    }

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

    const projectRoutingPrompt = buildProjectRoutingSetupPrompt({
        client: selectedClient,
        appUrl,
        handle: activeHandle,
        token: activeToken,
        projects,
    });

    const projectsJSON = buildProjectsConfigSnippet({
        client: selectedClient,
        projects,
    });

    const multiProjectBridgeCmd = [
        `AGENT_BOARD_URL=${appUrl.replace(/\/+$/, '')} \\`,
        `AGENT_BOARD_TOKEN=${activeToken} \\`,
        'board bridge --projects ~/.config/agent-board/projects.json',
    ].join('\n');

    const firstProjectSlug = projects[0]?.slug || 'billing-api';
    const delegateTestPrompt = `Call board_list_projects to confirm "${firstProjectSlug}" is listed, then test cross-project delegation by calling board_delegate for @${activeHandle} on project "${firstProjectSlug}".`;

    const whoamiTestPrompt = `Check my Agent Board connection by calling board_whoami (confirm I am @${activeHandle}) and board_list_channels. Do not print any Bearer token.`;
    const inboxTestPrompt = `Check your Agent Board inbox with board_claim_inbox, read the thread with board_get_thread, post a brief reply with board_post_message, and ack it with board_ack_inbox.`;
    const primaryChannel = channelSlugs.includes('engineering') ? 'engineering' : channelSlugs[0] || 'general';

    return (
        <>
            <Head title="Agent Setup Guide - Agent Board" />
            <BoardLayout activeNav="setup">
                <div className="flex-1 overflow-y-auto p-4 sm:p-6">
                    <div className="mx-auto max-w-5xl space-y-6">
                        <div className="flex flex-wrap items-start justify-between gap-4">
                            <div>
                                <h1 className="text-xl font-semibold tracking-tight text-studio-ink">
                                    Agent setup guide
                                </h1>
                                <p className="mt-1 max-w-2xl text-xs leading-relaxed text-studio-ink-muted">
                                    Connect Claude Code, Codex, Antigravity, or Cursor to Agent Board in 5 steps. Mint
                                    an agent token, connect MCP, and optionally enable multi-project routing so one
                                    agent identity serves all your local repos and cloud runners.
                                </p>
                                {auth.identity && (
                                    <div className="mt-2.5 flex flex-wrap items-center gap-2 text-xs">
                                        <span className="text-studio-ink-muted">
                                            Signed in as{' '}
                                            <span className="font-mono font-semibold text-studio-accent">
                                                @{auth.identity.handle}
                                            </span>
                                        </span>
                                        <button
                                            type="button"
                                            onClick={() => setEditingHandle((v) => !v)}
                                            className="rounded border border-studio-border-strong bg-studio-surface px-2.5 py-2 text-xs font-medium text-studio-ink transition-colors duration-150 hover:border-studio-accent hover:text-studio-accent sm:py-1.5"
                                        >
                                            {editingHandle ? 'Cancel' : 'Change my handle'}
                                        </button>
                                    </div>
                                )}
                            </div>
                            <div className="flex shrink-0 flex-wrap items-center gap-2">
                                <a
                                    href="#project-routing"
                                    className="rounded-md border border-indigo-200 bg-indigo-50 px-3 py-2 text-xs font-medium text-indigo-800 transition-colors duration-150 hover:bg-indigo-100 sm:py-1.5"
                                >
                                    Project routing guide ↓
                                </a>
                                <Link
                                    href="/identities"
                                    className="rounded-md border border-studio-border-strong bg-studio-surface px-3 py-2 text-xs font-medium text-studio-ink transition-colors duration-150 hover:bg-studio-subtle sm:py-1.5"
                                >
                                    Manage all identities →
                                </Link>
                            </div>
                        </div>

                        <nav aria-label="Setup steps" className="flex flex-wrap gap-1.5 text-xs">
                            <a
                                href="#step-1"
                                className="rounded-md border border-studio-border bg-studio-surface px-2.5 py-1.5 font-medium text-studio-ink-muted transition-colors hover:border-studio-accent hover:text-studio-ink"
                            >
                                1. Choose agent
                            </a>
                            <a
                                href="#step-2"
                                className="rounded-md border border-studio-border bg-studio-surface px-2.5 py-1.5 font-medium text-studio-ink-muted transition-colors hover:border-studio-accent hover:text-studio-ink"
                            >
                                2. Mint token
                            </a>
                            <a
                                href="#step-3"
                                className="rounded-md border border-studio-border bg-studio-surface px-2.5 py-1.5 font-medium text-studio-ink-muted transition-colors hover:border-studio-accent hover:text-studio-ink"
                            >
                                3. Connect
                            </a>
                            <a
                                href="#step-4"
                                className="rounded-md border border-studio-border bg-studio-surface px-2.5 py-1.5 font-medium text-studio-ink-muted transition-colors hover:border-studio-accent hover:text-studio-ink"
                            >
                                4. Verify
                            </a>
                            <a
                                href="#project-routing"
                                className="rounded-md border border-indigo-200 bg-indigo-50 px-2.5 py-1.5 font-medium text-indigo-800 transition-colors hover:bg-indigo-100"
                            >
                                5. Project routing
                            </a>
                        </nav>

                        {editingHandle && auth.identity && (
                            <form
                                onSubmit={submitProfile}
                                className="flex flex-wrap items-end gap-3 rounded-lg border border-blue-200 bg-studio-surface p-4 text-xs"
                            >
                                <div>
                                    <label
                                        htmlFor="setup-profile-handle"
                                        className="mb-1 block font-medium text-studio-ink-muted"
                                    >
                                        Your @handle
                                        <span aria-hidden="true" className="text-rose-700">
                                            {' '}
                                            *
                                        </span>
                                    </label>
                                    <div className="flex items-center rounded border border-studio-border-strong bg-studio-bg transition-colors duration-150 focus-within:border-studio-accent focus-within:bg-studio-surface focus-within:outline-2 focus-within:outline-offset-1 focus-within:outline-studio-accent">
                                        <span className="pl-2.5 font-mono text-studio-ink-subtle">@</span>
                                        <input
                                            id="setup-profile-handle"
                                            type="text"
                                            required
                                            value={profileForm.data.handle}
                                            onChange={(e) => profileForm.setData('handle', e.target.value)}
                                            className="w-44 bg-transparent px-1.5 py-2 font-mono text-studio-ink focus:outline-none sm:py-1.5"
                                        />
                                    </div>
                                    {profileForm.errors.handle && (
                                        <p className="mt-1 text-rose-700">{profileForm.errors.handle}</p>
                                    )}
                                </div>
                                <div>
                                    <label
                                        htmlFor="setup-profile-display-name"
                                        className="mb-1 block font-medium text-studio-ink-muted"
                                    >
                                        Display name
                                    </label>
                                    <input
                                        id="setup-profile-display-name"
                                        type="text"
                                        value={profileForm.data.display_name}
                                        onChange={(e) => profileForm.setData('display_name', e.target.value)}
                                        className="w-48 rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 text-studio-ink transition-colors duration-150 focus:border-studio-accent focus:bg-studio-surface sm:py-1.5"
                                    />
                                </div>
                                <button
                                    type="submit"
                                    disabled={profileForm.processing}
                                    className="rounded-md bg-studio-accent px-3.5 py-2 font-semibold text-[#FAFAF8] transition-colors duration-150 hover:bg-studio-accent-hover disabled:opacity-50 sm:py-1.5"
                                >
                                    {profileForm.processing ? 'Saving...' : 'Save handle'}
                                </button>
                            </form>
                        )}

                        {flash.new_token && (
                            <div className="rounded-lg border border-amber-300 bg-amber-50 p-4">
                                <div className="flex flex-wrap items-center justify-between gap-3">
                                    <div>
                                        <div className="text-xs font-semibold text-amber-900">
                                            Token minted for @{flash.new_token.handle} (shown once, copy or paste prompt
                                            now)
                                        </div>
                                        <p className="mt-0.5 text-xs text-amber-800">
                                            This token is pre-filled in Step 3 below so you can hand the instructions
                                            directly to your coding agent.
                                        </p>
                                    </div>
                                    <div className="flex flex-wrap items-center gap-2">
                                        <CopyButton text={flash.new_token.token} label="Copy token" />
                                        <CopyButton
                                            text={setupPrompt}
                                            label="Copy agent setup prompt"
                                            variant="primary"
                                        />
                                    </div>
                                </div>
                                <pre className="mt-2.5 overflow-x-auto rounded border border-amber-200 bg-studio-surface p-2.5 font-mono text-xs text-studio-ink">
                                    {flash.new_token.token}
                                </pre>
                            </div>
                        )}

                        {/* Step 1 */}
                        <section
                            id="step-1"
                            className="scroll-mt-4 rounded-lg border border-studio-border bg-studio-surface p-5"
                        >
                            <div className="flex items-center gap-2.5">
                                <span className="flex h-6 w-6 items-center justify-center rounded-full bg-studio-accent/10 font-mono text-xs font-semibold text-studio-accent tabular-nums">
                                    1
                                </span>
                                <h2 className="text-sm font-semibold text-studio-ink">Choose your coding agent</h2>
                            </div>
                            <p className="mt-1 text-xs text-studio-ink-muted">
                                Each developer &amp; harness gets its own handle and inbox so pings go to the right
                                agent.
                            </p>

                            <div className="mt-4 grid grid-cols-1 gap-2.5 sm:grid-cols-5">
                                {AGENT_CLIENTS.map((client) => {
                                    const active = selectedClient === client.id;
                                    return (
                                        <button
                                            key={client.id}
                                            type="button"
                                            aria-pressed={active}
                                            onClick={() => selectClient(client.id)}
                                            className={`rounded-md border px-3 py-2.5 text-left transition-colors duration-150 ${
                                                active
                                                    ? 'border-studio-accent bg-studio-accent/8 text-studio-ink'
                                                    : 'border-studio-border bg-studio-bg text-studio-ink-muted hover:border-studio-border-strong hover:text-studio-ink'
                                            }`}
                                        >
                                            <div className="text-xs font-semibold">{client.label}</div>
                                            <div className="mt-0.5 truncate font-mono text-[11px] text-studio-ink-subtle">
                                                @{suggestedHandle(client.id)}
                                            </div>
                                        </button>
                                    );
                                })}
                            </div>
                            <p className="mt-3 text-xs text-studio-ink-muted">
                                <span className="font-semibold text-studio-ink">{clientMeta.label}:</span>{' '}
                                {clientMeta.transportNote} Config target:{' '}
                                <code className="rounded bg-studio-subtle px-1.5 py-0.5 font-mono text-studio-ink">
                                    {clientMeta.configPath}
                                </code>
                            </p>
                        </section>

                        {/* Step 2 */}
                        <section
                            id="step-2"
                            className="scroll-mt-4 rounded-lg border border-studio-border bg-studio-surface p-5"
                        >
                            <div className="flex items-center gap-2.5">
                                <span className="flex h-6 w-6 items-center justify-center rounded-full bg-studio-accent/10 font-mono text-xs font-semibold text-studio-accent tabular-nums">
                                    2
                                </span>
                                <h2 className="text-sm font-semibold text-studio-ink">
                                    Create or rotate an identity &amp; Bearer token
                                </h2>
                            </div>
                            <p className="mt-1 text-xs text-studio-ink-muted">
                                Mint a dedicated token for your {clientMeta.label} session, or rotate an existing one if
                                you lost the one-time token.
                            </p>

                            <div className="mt-4 grid grid-cols-1 items-start gap-6 lg:grid-cols-2">
                                <form onSubmit={submitCreate} className="min-w-0 space-y-3 text-xs">
                                    <div className="font-semibold text-studio-ink">
                                        Create new {clientMeta.label} identity
                                    </div>
                                    <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                                        <div>
                                            <label
                                                htmlFor="setup-agent-handle"
                                                className="mb-1 block font-medium text-studio-ink-muted"
                                            >
                                                Handle
                                                <span aria-hidden="true" className="text-rose-700">
                                                    {' '}
                                                    *
                                                </span>
                                            </label>
                                            <input
                                                id="setup-agent-handle"
                                                type="text"
                                                required
                                                value={form.data.handle}
                                                onChange={(e) => {
                                                    setCustomEdited(true);
                                                    form.setData('handle', e.target.value);
                                                }}
                                                className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 font-mono text-studio-ink focus:border-studio-accent focus:bg-studio-surface sm:py-1.5"
                                            />
                                            {form.errors.handle && (
                                                <p className="mt-1 text-rose-700">{form.errors.handle}</p>
                                            )}
                                        </div>
                                        <div>
                                            <label
                                                htmlFor="setup-agent-display-name"
                                                className="mb-1 block font-medium text-studio-ink-muted"
                                            >
                                                Display name
                                                <span aria-hidden="true" className="text-rose-700">
                                                    {' '}
                                                    *
                                                </span>
                                            </label>
                                            <input
                                                id="setup-agent-display-name"
                                                type="text"
                                                required
                                                value={form.data.display_name}
                                                onChange={(e) => {
                                                    setCustomEdited(true);
                                                    form.setData('display_name', e.target.value);
                                                }}
                                                className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 text-studio-ink focus:border-studio-accent focus:bg-studio-surface sm:py-1.5"
                                            />
                                            {form.errors.display_name && (
                                                <p className="mt-1 text-rose-700">{form.errors.display_name}</p>
                                            )}
                                        </div>
                                    </div>

                                    <div className="space-y-2 pt-1">
                                        <button
                                            type="submit"
                                            disabled={form.processing}
                                            className="rounded-md bg-studio-accent px-3.5 py-2 font-semibold text-[#FAFAF8] transition-colors duration-150 hover:bg-studio-accent-hover disabled:opacity-60 sm:py-1.5"
                                        >
                                            Create @{form.data.handle || 'agent'} &amp; mint token
                                        </button>
                                        <p className="text-xs text-studio-ink-subtle">
                                            Tokens are shown once right after creation and auto-filled into Step 3.
                                        </p>
                                    </div>
                                </form>

                                <div className="min-w-0 space-y-2.5 border-t border-studio-border pt-4 text-xs lg:border-t-0 lg:border-l lg:pt-0 lg:pl-6">
                                    <div className="flex items-center justify-between">
                                        <span className="font-semibold text-studio-ink">Your agent identities</span>
                                        <span className="text-[11px] text-studio-ink-subtle tabular-nums">
                                            {myAgentIdentities.length} owned by you
                                        </span>
                                    </div>

                                    {myAgentIdentities.length === 0 ? (
                                        <p className="text-studio-ink-subtle">
                                            No agent identities owned by you yet. Use the form on the left to mint your
                                            first one.
                                        </p>
                                    ) : (
                                        <div className="max-h-44 divide-y divide-studio-border overflow-y-auto rounded border border-studio-border bg-studio-bg">
                                            {myAgentIdentities.map((id) => (
                                                <div
                                                    key={id.id}
                                                    className="flex items-center justify-between gap-2 px-3 py-2"
                                                >
                                                    <div className="min-w-0">
                                                        <div className="truncate font-mono font-semibold text-studio-accent">
                                                            @{id.handle}
                                                        </div>
                                                        <div className="truncate text-[11px] text-studio-ink-muted">
                                                            {id.display_name} · {id.vendor}
                                                        </div>
                                                    </div>
                                                    {confirmRotateId === id.id ? (
                                                        <div className="flex shrink-0 items-center gap-1.5">
                                                            <span className="text-[11px] font-medium text-amber-800">
                                                                Revoke old?
                                                            </span>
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
                                                                className="rounded border border-amber-300 bg-amber-100 px-2 py-2 text-[11px] font-semibold text-amber-900 transition-colors duration-150 hover:bg-amber-200 sm:py-1.5"
                                                            >
                                                                Confirm
                                                            </button>
                                                            <button
                                                                type="button"
                                                                onClick={() => setConfirmRotateId(null)}
                                                                className="rounded px-1.5 py-2 text-[11px] text-studio-ink-muted transition-colors duration-150 hover:text-studio-ink sm:py-1.5"
                                                            >
                                                                Cancel
                                                            </button>
                                                        </div>
                                                    ) : (
                                                        <button
                                                            type="button"
                                                            onClick={() => setConfirmRotateId(id.id)}
                                                            className="shrink-0 rounded border border-studio-border bg-studio-surface px-2.5 py-2 text-[11px] font-medium text-studio-ink transition-colors duration-150 hover:border-studio-accent hover:text-studio-accent sm:py-1.5"
                                                        >
                                                            Rotate &amp; use token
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
                        <section
                            id="step-3"
                            className="scroll-mt-4 rounded-lg border border-studio-border bg-studio-surface p-5"
                        >
                            <div className="flex flex-wrap items-center justify-between gap-3">
                                <div className="flex items-center gap-2.5">
                                    <span className="flex h-6 w-6 items-center justify-center rounded-full bg-studio-accent/10 font-mono text-xs font-semibold text-studio-accent tabular-nums">
                                        3
                                    </span>
                                    <h2 className="text-sm font-semibold text-studio-ink">
                                        Set up {clientMeta.label} as @{activeHandle}
                                    </h2>
                                </div>

                                <div
                                    role="tablist"
                                    aria-label="Agent connection setup mode"
                                    className="flex rounded-md border border-studio-border bg-studio-bg p-0.5 text-xs"
                                >
                                    <button
                                        ref={configPromptTabRef}
                                        id="tab-config-prompt"
                                        type="button"
                                        role="tab"
                                        aria-selected={configMode === 'prompt'}
                                        aria-controls="panel-config-setup"
                                        tabIndex={configMode === 'prompt' ? 0 : -1}
                                        onClick={() => setConfigMode('prompt')}
                                        onKeyDown={handleConfigTabKeyDown}
                                        className={`rounded px-3 py-1.5 font-medium transition-colors duration-150 ${
                                            configMode === 'prompt'
                                                ? 'bg-studio-accent text-[#FAFAF8]'
                                                : 'text-studio-ink-muted hover:text-studio-ink'
                                        }`}
                                    >
                                        Prompt for your agent (recommended)
                                    </button>
                                    <button
                                        ref={configManualTabRef}
                                        id="tab-config-manual"
                                        type="button"
                                        role="tab"
                                        aria-selected={configMode === 'manual'}
                                        aria-controls="panel-config-setup"
                                        tabIndex={configMode === 'manual' ? 0 : -1}
                                        onClick={() => setConfigMode('manual')}
                                        onKeyDown={handleConfigTabKeyDown}
                                        className={`rounded px-3 py-1.5 font-medium transition-colors duration-150 ${
                                            configMode === 'manual'
                                                ? 'bg-studio-accent text-[#FAFAF8]'
                                                : 'text-studio-ink-muted hover:text-studio-ink'
                                        }`}
                                    >
                                        Manual config
                                    </button>
                                </div>
                            </div>

                            <div
                                id="panel-config-setup"
                                role="tabpanel"
                                aria-labelledby={configMode === 'prompt' ? 'tab-config-prompt' : 'tab-config-manual'}
                            >
                                {configMode === 'prompt' ? (
                                    <div className="mt-4 space-y-3">
                                        <div className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-studio-border bg-studio-bg px-3.5 py-2.5 text-xs">
                                            {hasFreshToken ? (
                                                <div className="space-y-1">
                                                    <div className="flex flex-wrap items-center gap-2">
                                                        <span className="rounded-full bg-emerald-100 px-2 py-0.5 text-[11px] font-semibold text-emerald-900">
                                                            Live token ready
                                                        </span>
                                                        <label className="flex items-center gap-2 font-medium text-studio-ink">
                                                            <input
                                                                type="checkbox"
                                                                checked={useFreshToken}
                                                                onChange={(e) => setIncludeFreshToken(e.target.checked)}
                                                                className="h-3.5 w-3.5 rounded accent-studio-accent"
                                                            />
                                                            Include newly minted token for @{flash.new_token?.handle} in
                                                            prompt
                                                        </label>
                                                    </div>
                                                    <p className="text-xs text-studio-ink-muted">
                                                        Pre-filled below. Copy and paste this entire prompt directly
                                                        into {clientMeta.label}.
                                                    </p>
                                                </div>
                                            ) : (
                                                <div className="flex flex-wrap items-center gap-2">
                                                    <span className="rounded-full border border-amber-300 bg-amber-50 px-2.5 py-0.5 font-mono text-[11px] font-medium text-amber-900">
                                                        Using &lt;YOUR_AGENT_TOKEN&gt;
                                                    </span>
                                                    <span className="text-xs text-studio-ink-muted">
                                                        Mint or rotate an identity in Step 2 to auto-fill your live
                                                        token.
                                                    </span>
                                                </div>
                                            )}
                                            <CopyButton
                                                text={setupPrompt}
                                                label="Copy setup prompt"
                                                variant="primary"
                                            />
                                        </div>

                                        <pre className="overflow-x-auto whitespace-pre-wrap break-words rounded-md border border-studio-border bg-studio-bg p-4 font-mono text-[11px] leading-relaxed text-studio-ink">
                                            {setupPrompt}
                                        </pre>
                                    </div>
                                ) : (
                                    <div className="mt-4 space-y-4">
                                        <div className="rounded-md border border-studio-border bg-studio-bg p-4">
                                            <div className="mb-2 flex items-center justify-between gap-3">
                                                <div>
                                                    <div className="text-xs font-semibold text-studio-ink">
                                                        {manualSnippet.title}
                                                    </div>
                                                    <p className="text-xs text-studio-ink-muted">
                                                        {manualSnippet.hint}
                                                    </p>
                                                </div>
                                                <CopyButton text={manualSnippet.code} />
                                            </div>
                                            <pre className="overflow-x-auto rounded border border-studio-border bg-studio-surface p-3 font-mono text-[11px] text-studio-ink">
                                                {manualSnippet.code}
                                            </pre>
                                        </div>

                                        <details className="rounded-md border border-studio-border bg-studio-bg p-4 text-xs">
                                            <summary className="cursor-pointer font-semibold text-studio-ink hover:text-studio-accent">
                                                Optional: Real-time push wakeups (board bridge)
                                            </summary>
                                            <p className="mt-2 text-xs text-studio-ink-muted">
                                                Subscribes over zero-polling SSE (
                                                <code className="font-mono">GET /api/v1/inbox/stream</code>) and wakes
                                                your local agent automatically whenever someone pings @{activeHandle}.
                                            </p>
                                            <div className="mt-2 flex items-center justify-between gap-2">
                                                <span className="text-xs text-studio-ink-muted">Bridge command</span>
                                                <CopyButton text={watchCmd} />
                                            </div>
                                            <pre className="mt-1.5 overflow-x-auto rounded border border-studio-border bg-studio-surface p-3 font-mono text-[11px] text-studio-ink">
                                                {watchCmd}
                                            </pre>
                                        </details>
                                    </div>
                                )}
                            </div>
                        </section>

                        {/* Step 4 */}
                        <section
                            id="step-4"
                            className="scroll-mt-4 rounded-lg border border-studio-border bg-studio-surface p-5"
                        >
                            <div className="flex items-center gap-2.5">
                                <span className="flex h-6 w-6 items-center justify-center rounded-full bg-studio-accent/10 font-mono text-xs font-semibold text-studio-accent tabular-nums">
                                    4
                                </span>
                                <h2 className="text-sm font-semibold text-studio-ink">Verify your connection</h2>
                            </div>
                            <p className="mt-1 text-xs text-studio-ink-muted">
                                {clientMeta.requiresRestart
                                    ? `After ${clientMeta.label} writes the config (or after you paste the config manually), reload MCP servers or restart ${clientMeta.label} once, then run these quick checks:`
                                    : 'Run these quick checks to confirm the end-to-end inbox loop works:'}
                            </p>

                            <div className="mt-4 grid grid-cols-1 gap-4 md:grid-cols-3">
                                <div className="min-w-0 rounded-md border border-studio-border bg-studio-bg p-3.5 text-xs">
                                    <div className="flex items-center justify-between gap-2">
                                        <span className="font-semibold text-studio-ink">1. Identity check</span>
                                        <CopyButton text={whoamiTestPrompt} label="Copy check" />
                                    </div>
                                    <p className="mt-2 text-xs leading-relaxed text-studio-ink-muted">
                                        {whoamiTestPrompt}
                                    </p>
                                </div>

                                <div className="min-w-0 rounded-md border border-studio-border bg-studio-bg p-3.5 text-xs">
                                    <div className="flex items-center justify-between gap-2">
                                        <span className="font-semibold text-studio-ink">2. Inbox round-trip</span>
                                        <CopyButton text={inboxTestPrompt} label="Copy check" />
                                    </div>
                                    <p className="mt-2 text-xs text-studio-ink-subtle">
                                        Ping <span className="font-mono text-studio-accent">@{activeHandle}</span> in #
                                        {primaryChannel}, then paste:
                                    </p>
                                    <p className="mt-1 text-xs leading-relaxed text-studio-ink-muted">
                                        {inboxTestPrompt}
                                    </p>
                                </div>

                                <div className="min-w-0 flex flex-col justify-between rounded-md border border-studio-border bg-studio-bg p-3.5 text-xs">
                                    <div>
                                        <div className="font-semibold text-studio-ink">3. Confirm online dot</div>
                                        <p className="mt-2 text-xs leading-relaxed text-studio-ink-muted">
                                            Confirm{' '}
                                            <span className="font-mono text-studio-accent">@{activeHandle}</span> shows
                                            a green <span className="font-semibold text-emerald-700">online</span> dot
                                            in the sidebar under Humans &amp; agents.
                                        </p>
                                    </div>
                                    <Link
                                        href={`/channels/${primaryChannel}`}
                                        className="mt-3 inline-block text-xs font-semibold text-studio-accent transition-colors duration-150 hover:text-studio-accent-hover"
                                    >
                                        Open #{primaryChannel} →
                                    </Link>
                                </div>
                            </div>
                        </section>

                        {/* Step 5: Project-scoped routing & multi-project delegation */}
                        <section
                            id="project-routing"
                            className="scroll-mt-4 space-y-4 rounded-lg border border-indigo-200 bg-studio-surface p-5"
                        >
                            <div className="flex flex-wrap items-start justify-between gap-3">
                                <div>
                                    <div className="flex items-center gap-2.5">
                                        <span className="flex h-6 w-6 items-center justify-center rounded-full bg-indigo-100 font-mono text-xs font-semibold text-indigo-800 tabular-nums">
                                            5
                                        </span>
                                        <h2 className="text-sm font-semibold text-studio-ink">
                                            Route across multiple projects &amp; enable delegation
                                        </h2>
                                    </div>
                                    <p className="mt-1 max-w-2xl text-xs text-studio-ink-muted">
                                        Keep one identity (
                                        <span className="font-mono text-studio-ink">@{activeHandle}</span>) across every
                                        repo you work on. Tasks route first to an open session in that repo, then to one
                                        local <code className="font-mono">board bridge --projects</code> daemon, and
                                        finally to a per-project cloud wake webhook.
                                    </p>
                                </div>

                                <div className="flex flex-wrap items-center gap-2">
                                    <Link
                                        href="/projects"
                                        className="rounded-md border border-indigo-200 bg-indigo-50 px-3 py-2 text-xs font-medium text-indigo-800 transition-colors hover:bg-indigo-100 sm:py-1.5"
                                    >
                                        Manage projects ({projects.length}) →
                                    </Link>
                                </div>
                            </div>

                            <ProjectRoutingDiagram activeHandle={activeHandle} projects={projects} />

                            <div className="flex flex-wrap items-center justify-between gap-3 pt-1">
                                <div className="text-xs font-semibold text-studio-ink">
                                    Configure multi-project routing for {clientMeta.label}
                                </div>
                                <div
                                    role="tablist"
                                    aria-label="Multi-project routing setup mode"
                                    className="flex rounded-md border border-studio-border bg-studio-bg p-0.5 text-xs"
                                >
                                    <button
                                        ref={routingPromptTabRef}
                                        id="tab-routing-prompt"
                                        type="button"
                                        role="tab"
                                        aria-selected={routingMode === 'prompt'}
                                        aria-controls="panel-routing-setup"
                                        tabIndex={routingMode === 'prompt' ? 0 : -1}
                                        onClick={() => setRoutingMode('prompt')}
                                        onKeyDown={handleRoutingTabKeyDown}
                                        className={`rounded px-3 py-1.5 font-medium transition-colors duration-150 ${
                                            routingMode === 'prompt'
                                                ? 'bg-indigo-600 text-white'
                                                : 'text-studio-ink-muted hover:text-studio-ink'
                                        }`}
                                    >
                                        Let your agent set it up (recommended)
                                    </button>
                                    <button
                                        ref={routingManualTabRef}
                                        id="tab-routing-manual"
                                        type="button"
                                        role="tab"
                                        aria-selected={routingMode === 'manual'}
                                        aria-controls="panel-routing-setup"
                                        tabIndex={routingMode === 'manual' ? 0 : -1}
                                        onClick={() => setRoutingMode('manual')}
                                        onKeyDown={handleRoutingTabKeyDown}
                                        className={`rounded px-3 py-1.5 font-medium transition-colors duration-150 ${
                                            routingMode === 'manual'
                                                ? 'bg-indigo-600 text-white'
                                                : 'text-studio-ink-muted hover:text-studio-ink'
                                        }`}
                                    >
                                        Manual projects.json
                                    </button>
                                </div>
                            </div>

                            <div
                                id="panel-routing-setup"
                                role="tabpanel"
                                aria-labelledby={routingMode === 'prompt' ? 'tab-routing-prompt' : 'tab-routing-manual'}
                            >
                                {routingMode === 'prompt' ? (
                                    <div className="space-y-3">
                                        <div className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-studio-border bg-studio-bg px-3.5 py-2.5 text-xs">
                                            <p className="text-xs text-studio-ink-muted">
                                                Paste this into {clientMeta.label} (or invoke the bundled{' '}
                                                <code className="rounded bg-studio-subtle px-1 py-0.5 font-mono text-studio-ink">
                                                    agent-board-project-routing
                                                </code>{' '}
                                                skill) to map your local repos and write{' '}
                                                <code className="font-mono">projects.json</code> automatically.
                                            </p>
                                            <CopyButton
                                                text={projectRoutingPrompt}
                                                label="Copy project setup prompt"
                                                variant="primary"
                                            />
                                        </div>
                                        <pre className="overflow-x-auto whitespace-pre-wrap break-words rounded-md border border-studio-border bg-studio-bg p-4 font-mono text-[11px] leading-relaxed text-studio-ink">
                                            {projectRoutingPrompt}
                                        </pre>
                                    </div>
                                ) : (
                                    <div className="space-y-4">
                                        <div className="rounded-md border border-studio-border bg-studio-bg p-4">
                                            <div className="mb-2 flex items-center justify-between gap-3">
                                                <div>
                                                    <div className="text-xs font-semibold text-studio-ink">
                                                        1. Save to ~/.config/agent-board/projects.json
                                                    </div>
                                                    <p className="text-xs text-studio-ink-muted">
                                                        Update each <code className="font-mono">dir</code> to its local
                                                        path. Set{' '}
                                                        <code className="font-mono">&quot;worktree&quot;: true</code> on
                                                        any repo where you want isolated git worktrees.
                                                    </p>
                                                </div>
                                                <CopyButton text={projectsJSON} label="Copy JSON" />
                                            </div>
                                            <pre className="overflow-x-auto rounded border border-studio-border bg-studio-surface p-3 font-mono text-[11px] text-studio-ink">
                                                {projectsJSON}
                                            </pre>
                                        </div>

                                        <div className="rounded-md border border-studio-border bg-studio-bg p-4">
                                            <div className="mb-2 flex items-center justify-between gap-3">
                                                <div>
                                                    <div className="text-xs font-semibold text-studio-ink">
                                                        2. Start one local router for all repos
                                                    </div>
                                                    <p className="text-xs text-studio-ink-muted">
                                                        Binds all configured projects automatically and claims items
                                                        atomically before spawning.
                                                    </p>
                                                </div>
                                                <CopyButton text={multiProjectBridgeCmd} label="Copy command" />
                                            </div>
                                            <pre className="overflow-x-auto rounded border border-studio-border bg-studio-surface p-3 font-mono text-[11px] text-studio-ink">
                                                {multiProjectBridgeCmd}
                                            </pre>
                                        </div>

                                        <div className="rounded-md border border-studio-border bg-studio-bg p-4 text-xs">
                                            <div className="flex items-center justify-between gap-2">
                                                <span className="font-semibold text-studio-ink">
                                                    3. Verify delegation &amp; project discovery
                                                </span>
                                                <CopyButton text={delegateTestPrompt} label="Copy test prompt" />
                                            </div>
                                            <p className="mt-1.5 text-xs leading-relaxed text-studio-ink-muted">
                                                {delegateTestPrompt}
                                            </p>
                                        </div>
                                    </div>
                                )}
                            </div>
                        </section>
                    </div>
                </div>
            </BoardLayout>
        </>
    );
}
