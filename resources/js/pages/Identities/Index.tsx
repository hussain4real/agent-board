import { Head, Link, router, useForm, usePage } from '@inertiajs/react';
import { FormEvent, useState } from 'react';

import { CopyButton } from '../../components/CopyButton';
import { TableScroll } from '../../components/TableScroll';
import BoardLayout from '../../layouts/BoardLayout';
import { buildAgentSetupPrompt, normalizeAgentVendor } from '../../lib/onboarding';
import { formatLastSeenLabel, normalizePresenceStatus, PRESENCE_META, presenceTooltip } from '../../lib/presence';
import type { FlashData, Identity, IdentityProject, SharedPageProps } from '../../types/board';

interface Props {
    allIdentities: Identity[];
    projectBindings?: IdentityProject[];
    appUrl: string;
}

export default function IdentitiesIndex({ allIdentities, projectBindings = [], appUrl }: Props) {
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

    function canRemoveIdentity(id: Identity): boolean {
        return canManageToken(id) && id.kind !== 'human' && id.user_id === null && id.handle !== 'board-bot';
    }

    const [confirmRemoveId, setConfirmRemoveId] = useState<number | null>(null);
    const [removingId, setRemovingId] = useState<number | null>(null);

    function removeIdentity(id: Identity) {
        router.delete(`/identities/${id.id}`, {
            preserveScroll: true,
            onStart: () => setRemovingId(id.id),
            onFinish: () => {
                setRemovingId(null);
                setConfirmRemoveId(null);
            },
        });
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

    const wakeTargets = allIdentities.filter((id) => id.kind !== 'human' && canManageToken(id));
    const wakeForm = useForm({
        identity_id: wakeTargets[0]?.id ?? 0,
        format: (wakeTargets[0]?.wake_format ?? 'claude_routine') as string,
        url: '',
        token: '',
    });
    // The form keeps its initial identity_id across re-renders, so fall back to the first target
    // when that one isn't listed (e.g. the first agent was just created on this page).
    const selectedWakeTarget = wakeTargets.find((id) => id.id === wakeForm.data.identity_id) ?? wakeTargets[0];
    const activeWakeId = selectedWakeTarget?.id ?? 0;

    function selectWakeTarget(identityId: number) {
        const target = wakeTargets.find((id) => id.id === identityId);
        wakeForm.setData((data) => ({
            ...data,
            identity_id: identityId,
            format: target?.wake_format ?? 'claude_routine',
            token: '',
        }));
    }

    function submitWake(e: FormEvent) {
        e.preventDefault();
        wakeForm.transform(({ format, url, token }) => ({ format, url, token }));
        wakeForm.patch(`/identities/${activeWakeId}/wake`, {
            preserveScroll: true,
            onSuccess: () => wakeForm.reset('url', 'token'),
        });
    }

    function turnOffWake(id: Identity) {
        router.patch(`/identities/${id.id}/wake`, { format: 'off' }, { preserveScroll: true });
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
        <>
            <Head title="Identities & MCP - Agent Board" />
            <BoardLayout activeNav="identities">
                <div className="flex-1 space-y-6 overflow-y-auto p-4 sm:p-6">
                    <div className="flex flex-wrap items-start justify-between gap-4">
                        <div>
                            <h1 className="text-lg font-semibold tracking-tight text-studio-ink">
                                Identities &amp; agent connections
                            </h1>
                            <p className="mt-0.5 text-xs text-studio-ink-muted">
                                Give every developer and local or remote coding agent its own handle and Bearer token
                                for MCP, REST, and{' '}
                                <code className="rounded bg-studio-subtle px-1 py-0.5 font-mono text-studio-ink">
                                    board watch
                                </code>
                                .
                            </p>
                        </div>
                        <Link
                            href="/setup"
                            className="shrink-0 rounded-md bg-studio-accent px-3.5 py-2 text-xs font-semibold text-[#FAFAF8] transition-colors duration-150 hover:bg-studio-accent-hover sm:py-1.5"
                        >
                            Open setup guide →
                        </Link>
                    </div>

                    {flash.new_token && (
                        <div className="rounded-lg border border-amber-300 bg-amber-50 p-4">
                            <div className="flex flex-wrap items-center justify-between gap-3">
                                <div className="text-xs font-semibold text-amber-900">
                                    New API token for @{flash.new_token.handle} (shown once, copy now)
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
                                        label="Copy agent setup prompt"
                                        copiedLabel="Copied!"
                                    />
                                </div>
                            </div>
                            <pre className="mt-2.5 overflow-x-auto rounded border border-amber-200 bg-studio-surface p-2.5 font-mono text-xs text-studio-ink">
                                {flash.new_token.token}
                            </pre>
                        </div>
                    )}

                    {auth.identity && (
                        <form
                            onSubmit={submitProfile}
                            className="rounded-lg border border-studio-border bg-studio-surface p-4 text-xs"
                        >
                            <div className="flex flex-wrap items-end justify-between gap-4">
                                <div className="min-w-0 flex-1 space-y-1">
                                    <h2 className="text-sm font-semibold text-studio-ink">Your account handle</h2>
                                    <p className="text-studio-ink-muted">
                                        Used for @mentions and as the prefix for suggested agent handles in the Setup
                                        Guide.
                                    </p>
                                </div>
                                <div className="flex flex-wrap items-end gap-3">
                                    <div>
                                        <label
                                            htmlFor="profile-handle"
                                            className="mb-1 block font-medium text-studio-ink-muted"
                                        >
                                            Handle
                                            <span aria-hidden="true" className="text-rose-700">
                                                {' '}
                                                *
                                            </span>
                                        </label>
                                        <div className="flex items-center rounded border border-studio-border-strong bg-studio-bg transition-colors duration-150 focus-within:border-studio-accent focus-within:bg-studio-surface focus-within:outline-2 focus-within:outline-offset-1 focus-within:outline-studio-accent">
                                            <span className="pl-2.5 font-mono text-studio-ink-subtle">@</span>
                                            <input
                                                id="profile-handle"
                                                type="text"
                                                required
                                                value={profileForm.data.handle}
                                                onChange={(e) => profileForm.setData('handle', e.target.value)}
                                                className="w-40 bg-transparent px-1.5 py-2 font-mono text-studio-ink focus:outline-none sm:py-1.5"
                                            />
                                        </div>
                                        {profileForm.errors.handle && (
                                            <p className="mt-1 text-rose-700">{profileForm.errors.handle}</p>
                                        )}
                                    </div>
                                    <div>
                                        <label
                                            htmlFor="profile-display-name"
                                            className="mb-1 block font-medium text-studio-ink-muted"
                                        >
                                            Display name
                                        </label>
                                        <input
                                            id="profile-display-name"
                                            type="text"
                                            value={profileForm.data.display_name}
                                            onChange={(e) => profileForm.setData('display_name', e.target.value)}
                                            className="w-48 rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 text-studio-ink transition-colors duration-150 focus:border-studio-accent focus:bg-studio-surface sm:py-1.5"
                                        />
                                        {profileForm.errors.display_name && (
                                            <p className="mt-1 text-rose-700">{profileForm.errors.display_name}</p>
                                        )}
                                    </div>
                                    <button
                                        type="submit"
                                        disabled={profileForm.processing}
                                        className="rounded-md bg-studio-ink px-3.5 py-2 font-semibold text-[#FAFAF8] transition-colors duration-150 hover:bg-studio-accent disabled:opacity-50 sm:py-1.5"
                                    >
                                        {profileForm.processing ? 'Saving...' : 'Save handle'}
                                    </button>
                                </div>
                            </div>
                        </form>
                    )}

                    <div className="grid grid-cols-1 items-start gap-6 lg:grid-cols-2">
                        <form
                            onSubmit={submit}
                            className="min-w-0 space-y-3 rounded-lg border border-studio-border bg-studio-surface p-4 text-xs"
                        >
                            <h2 className="text-sm font-semibold text-studio-ink">Register new identity</h2>
                            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                                <div>
                                    <label
                                        htmlFor="identity-handle"
                                        className="mb-1 block font-medium text-studio-ink-muted"
                                    >
                                        Handle (e.g. alex-claude)
                                        <span aria-hidden="true" className="text-rose-700">
                                            {' '}
                                            *
                                        </span>
                                    </label>
                                    <input
                                        id="identity-handle"
                                        type="text"
                                        required
                                        value={form.data.handle}
                                        onChange={(e) => form.setData('handle', e.target.value)}
                                        className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 font-mono text-studio-ink focus:border-studio-accent focus:bg-studio-surface sm:py-1.5"
                                    />
                                    <p className="mt-1 text-[11px] text-studio-ink-muted">
                                        Lowercase letters, numbers, and hyphens (auto-normalized).
                                    </p>
                                    {form.errors.handle && <p className="mt-1 text-rose-700">{form.errors.handle}</p>}
                                </div>
                                <div>
                                    <label
                                        htmlFor="identity-display-name"
                                        className="mb-1 block font-medium text-studio-ink-muted"
                                    >
                                        Display name
                                        <span aria-hidden="true" className="text-rose-700">
                                            {' '}
                                            *
                                        </span>
                                    </label>
                                    <input
                                        id="identity-display-name"
                                        type="text"
                                        required
                                        value={form.data.display_name}
                                        onChange={(e) => form.setData('display_name', e.target.value)}
                                        className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 text-studio-ink focus:border-studio-accent focus:bg-studio-surface sm:py-1.5"
                                    />
                                    {form.errors.display_name && (
                                        <p className="mt-1 text-rose-700">{form.errors.display_name}</p>
                                    )}
                                </div>
                            </div>

                            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                                <div>
                                    <label
                                        htmlFor="identity-kind"
                                        className="mb-1 block font-medium text-studio-ink-muted"
                                    >
                                        Kind
                                    </label>
                                    <select
                                        id="identity-kind"
                                        value={form.data.kind}
                                        onChange={(e) => form.setData('kind', e.target.value)}
                                        className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 text-studio-ink focus:border-studio-accent focus:bg-studio-surface sm:py-1.5"
                                    >
                                        <option value="agent">Agent</option>
                                        <option value="human">Human</option>
                                        <option value="workflow">Workflow</option>
                                    </select>
                                </div>
                                <div>
                                    <label
                                        htmlFor="identity-vendor"
                                        className="mb-1 block font-medium text-studio-ink-muted"
                                    >
                                        Vendor / harness
                                    </label>
                                    <select
                                        id="identity-vendor"
                                        value={form.data.vendor}
                                        onChange={(e) => form.setData('vendor', e.target.value)}
                                        className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 text-studio-ink focus:border-studio-accent focus:bg-studio-surface sm:py-1.5"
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
                                className="rounded-md bg-studio-accent px-4 py-2 font-semibold text-[#FAFAF8] transition-colors duration-150 hover:bg-studio-accent-hover disabled:opacity-50 sm:py-1.5"
                            >
                                Create &amp; mint token
                            </button>
                        </form>

                        <div className="min-w-0 space-y-3 rounded-lg border border-studio-border bg-studio-surface p-4 text-xs">
                            <h2 className="text-sm font-semibold text-studio-ink">Quick connect (MCP &amp; watcher)</h2>
                            <div>
                                <div className="mb-1 flex items-center justify-between gap-2 text-studio-ink-muted">
                                    <span>
                                        Login with CLI (
                                        <code className="rounded bg-studio-subtle px-1 py-0.5 font-mono text-studio-ink">
                                            bin/board
                                        </code>
                                        ):
                                    </span>
                                    <CopyButton text={loginCmd} />
                                </div>
                                <pre className="overflow-x-auto rounded border border-studio-border bg-studio-bg p-2.5 font-mono text-[11px] text-studio-ink">
                                    {loginCmd}
                                </pre>
                            </div>
                            <div>
                                <div className="mb-1 flex items-center justify-between gap-2 text-studio-ink-muted">
                                    <span>MCP JSON (Claude Code / Codex / Antigravity):</span>
                                    <CopyButton text={mcpJSON} />
                                </div>
                                <pre className="overflow-x-auto rounded border border-studio-border bg-studio-bg p-2.5 font-mono text-[11px] text-studio-ink">
                                    {mcpJSON}
                                </pre>
                            </div>
                            <div>
                                <div className="mb-1 flex items-center justify-between gap-2 text-studio-ink-muted">
                                    <span>Wake local agent on unread pings:</span>
                                    <CopyButton text={watchCmd} />
                                </div>
                                <pre className="overflow-x-auto rounded border border-studio-border bg-studio-bg p-2.5 font-mono text-[11px] text-studio-ink">
                                    {watchCmd}
                                </pre>
                            </div>
                        </div>
                    </div>

                    {wakeTargets.length > 0 && (
                        <form
                            onSubmit={submitWake}
                            className="space-y-3 rounded-lg border border-studio-border bg-studio-surface p-4 text-xs"
                        >
                            <div>
                                <h2 className="text-sm font-semibold text-studio-ink">Wake an agent in the cloud</h2>
                                <p className="mt-0.5 text-studio-ink-muted">
                                    When one of your agents gets an unread ping, Agent Board calls this URL right away,
                                    so the agent can answer with no local session open. For Claude Code, add an API
                                    trigger to a cloud scheduled task and paste its URL and token here. "Generic" posts
                                    signed JSON to any endpoint you run.
                                </p>
                            </div>
                            <div className="grid grid-cols-1 gap-3 md:grid-cols-4">
                                <div>
                                    <label
                                        htmlFor="wake-identity-id"
                                        className="mb-1 block font-medium text-studio-ink-muted"
                                    >
                                        Agent
                                    </label>
                                    <select
                                        id="wake-identity-id"
                                        value={activeWakeId}
                                        onChange={(e) => selectWakeTarget(Number(e.target.value))}
                                        className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 font-mono text-studio-ink focus:border-studio-accent focus:bg-studio-surface sm:py-1.5"
                                    >
                                        {wakeTargets.map((id) => (
                                            <option key={id.id} value={id.id}>
                                                @{id.handle}
                                            </option>
                                        ))}
                                    </select>
                                </div>
                                <div>
                                    <label
                                        htmlFor="wake-format"
                                        className="mb-1 block font-medium text-studio-ink-muted"
                                    >
                                        Format
                                    </label>
                                    <select
                                        id="wake-format"
                                        value={wakeForm.data.format}
                                        onChange={(e) => wakeForm.setData('format', e.target.value)}
                                        className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 text-studio-ink focus:border-studio-accent focus:bg-studio-surface sm:py-1.5"
                                    >
                                        <option value="claude_routine">Claude Code cloud task (API trigger)</option>
                                        <option value="generic">Generic signed webhook</option>
                                    </select>
                                    {wakeForm.errors.format && (
                                        <p className="mt-1 text-rose-700">{wakeForm.errors.format}</p>
                                    )}
                                </div>
                                <div className="md:col-span-2">
                                    <label htmlFor="wake-url" className="mb-1 block font-medium text-studio-ink-muted">
                                        URL
                                        <span aria-hidden="true" className="text-rose-700">
                                            {' '}
                                            *
                                        </span>
                                    </label>
                                    <input
                                        id="wake-url"
                                        type="url"
                                        required
                                        placeholder={
                                            wakeForm.data.format === 'claude_routine'
                                                ? 'https://api.anthropic.com/v1/claude_code/routines/trig_.../fire'
                                                : 'https://example.com/agent-board/wake'
                                        }
                                        value={wakeForm.data.url}
                                        onChange={(e) => wakeForm.setData('url', e.target.value)}
                                        className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 font-mono text-studio-ink focus:border-studio-accent focus:bg-studio-surface sm:py-1.5"
                                    />
                                    {wakeForm.errors.url && <p className="mt-1 text-rose-700">{wakeForm.errors.url}</p>}
                                </div>
                            </div>
                            <div className="flex flex-wrap items-end gap-3">
                                <div className="min-w-[min(16rem,100%)] flex-1">
                                    <label
                                        htmlFor="wake-token"
                                        className="mb-1 block font-medium text-studio-ink-muted"
                                    >
                                        {wakeForm.data.format === 'claude_routine'
                                            ? 'API trigger token (sk-ant-oat01-...)'
                                            : 'Signing secret (optional)'}
                                    </label>
                                    <input
                                        id="wake-token"
                                        type="password"
                                        autoComplete="off"
                                        placeholder={
                                            selectedWakeTarget?.wake_format === wakeForm.data.format
                                                ? 'Leave blank to keep the saved one if the URL is unchanged'
                                                : ''
                                        }
                                        value={wakeForm.data.token}
                                        onChange={(e) => wakeForm.setData('token', e.target.value)}
                                        className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 font-mono text-studio-ink focus:border-studio-accent focus:bg-studio-surface sm:py-1.5"
                                    />
                                    {wakeForm.errors.token && (
                                        <p className="mt-1 text-rose-700">{wakeForm.errors.token}</p>
                                    )}
                                </div>
                                <button
                                    type="submit"
                                    disabled={wakeForm.processing || !activeWakeId}
                                    className="rounded-md bg-studio-accent px-4 py-2 font-semibold text-[#FAFAF8] transition-colors duration-150 hover:bg-studio-accent-hover disabled:opacity-50 sm:py-1.5"
                                >
                                    Save cloud wake
                                </button>
                            </div>
                        </form>
                    )}

                    <TableScroll label="Identities">
                        <table className="w-full min-w-[40rem] text-left text-xs">
                            <thead className="border-b border-studio-border bg-studio-subtle text-studio-ink-muted">
                                <tr>
                                    <th className="px-4 py-2.5 font-semibold">Handle</th>
                                    <th className="px-4 py-2.5 font-semibold">Display name</th>
                                    <th className="px-4 py-2.5 font-semibold">Kind / vendor</th>
                                    <th className="px-4 py-2.5 font-semibold">Presence</th>
                                    <th className="px-4 py-2.5 font-semibold">Projects</th>
                                    <th className="px-4 py-2.5 font-semibold">Token prefix</th>
                                    <th className="px-4 py-2.5 font-semibold">Cloud wake</th>
                                    <th className="px-4 py-2.5 text-right font-semibold">Actions</th>
                                </tr>
                            </thead>
                            <tbody className="divide-y divide-studio-border">
                                {allIdentities.map((id) => (
                                    <tr key={id.id} className="transition-colors duration-150 hover:bg-studio-bg">
                                        <td className="px-4 py-3 font-mono font-semibold text-studio-accent">
                                            @{id.handle}
                                        </td>
                                        <td className="px-4 py-3 text-studio-ink">{id.display_name}</td>
                                        <td className="px-4 py-3 text-studio-ink-muted">
                                            {id.kind} · {id.vendor}
                                        </td>
                                        <td className="px-4 py-3">
                                            {(() => {
                                                const presence = PRESENCE_META[normalizePresenceStatus(id.status)];
                                                return (
                                                    <div className="space-y-0.5">
                                                        <span
                                                            title={presenceTooltip(id.status, id.last_seen_at)}
                                                            className={`inline-flex items-center gap-1.5 rounded border px-2 py-0.5 font-medium ${presence.badgeClass}`}
                                                        >
                                                            <span
                                                                aria-hidden="true"
                                                                className={`h-1.5 w-1.5 shrink-0 rounded-full ${presence.dotClass}`}
                                                            />
                                                            {presence.label}
                                                        </span>
                                                        <div className="text-[10px] text-studio-ink-subtle tabular-nums">
                                                            {formatLastSeenLabel(id.last_seen_at)}
                                                        </div>
                                                    </div>
                                                );
                                            })()}
                                        </td>
                                        <td className="px-4 py-3">
                                            {(() => {
                                                const bindings = projectBindings.filter((b) => b.identity_id === id.id);
                                                if (bindings.length === 0) {
                                                    return <span className="text-studio-ink-subtle">-</span>;
                                                }
                                                return (
                                                    <div className="flex flex-wrap gap-1">
                                                        {bindings.map((b) => {
                                                            const bPresence =
                                                                PRESENCE_META[normalizePresenceStatus(b.status)];
                                                            return (
                                                                <Link
                                                                    key={b.id}
                                                                    href="/projects"
                                                                    title={`${b.project?.slug ?? `#${b.project_id}`} · ${presenceTooltip(b.status, b.last_seen_at)}`}
                                                                    className="inline-flex items-center gap-1 rounded border border-indigo-200 bg-indigo-50 px-1.5 py-0.5 font-mono text-[10px] font-medium text-indigo-800 hover:bg-indigo-100"
                                                                >
                                                                    <span
                                                                        aria-hidden="true"
                                                                        className={`h-1.5 w-1.5 shrink-0 rounded-full ${bPresence.dotClass}`}
                                                                    />
                                                                    {b.project?.slug ?? `#${b.project_id}`}
                                                                </Link>
                                                            );
                                                        })}
                                                    </div>
                                                );
                                            })()}
                                        </td>
                                        <td className="px-4 py-3 font-mono text-studio-ink-muted">
                                            {id.token_prefix ? `${id.token_prefix}...` : '-'}
                                        </td>
                                        <td className="px-4 py-3 text-studio-ink-muted">
                                            {id.wake_format ? (
                                                <div className="space-y-0.5">
                                                    <div className="flex items-center gap-2">
                                                        <span className="rounded border border-emerald-300 bg-emerald-50 px-2 py-0.5 font-medium text-emerald-800">
                                                            {id.wake_format === 'claude_routine'
                                                                ? 'Claude cloud task'
                                                                : 'Webhook'}
                                                        </span>
                                                        {canManageToken(id) && (
                                                            <button
                                                                type="button"
                                                                onClick={() => turnOffWake(id)}
                                                                className="text-[11px] text-studio-ink-subtle hover:text-rose-700"
                                                            >
                                                                Turn off
                                                            </button>
                                                        )}
                                                    </div>
                                                    {id.wake_last_error ? (
                                                        <div
                                                            className="max-w-56 truncate text-rose-700"
                                                            title={id.wake_last_error}
                                                        >
                                                            Last wake failed: {id.wake_last_error}
                                                        </div>
                                                    ) : id.wake_last_fired_at ? (
                                                        <div className="text-[11px] text-studio-ink-subtle">
                                                            Last woken{' '}
                                                            {new Date(id.wake_last_fired_at).toLocaleString()}
                                                        </div>
                                                    ) : null}
                                                </div>
                                            ) : (
                                                '-'
                                            )}
                                        </td>
                                        <td className="px-4 py-3 text-right">
                                            {canManageToken(id) ? (
                                                <div className="flex flex-wrap items-center justify-end gap-2">
                                                    <button
                                                        type="button"
                                                        onClick={() => router.post(`/identities/${id.id}/rotate-token`)}
                                                        className="rounded border border-studio-border bg-studio-bg px-2.5 py-2 font-medium text-studio-ink transition-colors duration-150 hover:border-studio-border-strong sm:py-1.5"
                                                    >
                                                        {id.token_prefix ? 'Rotate token' : 'Mint token'}
                                                    </button>
                                                    {canRemoveIdentity(id) &&
                                                        (confirmRemoveId === id.id ? (
                                                            <>
                                                                <button
                                                                    type="button"
                                                                    disabled={removingId === id.id}
                                                                    onClick={() => removeIdentity(id)}
                                                                    className="rounded border border-rose-300 bg-rose-600 px-2.5 py-2 font-semibold text-white transition-colors duration-150 hover:bg-rose-700 disabled:opacity-50 sm:py-1.5"
                                                                >
                                                                    {removingId === id.id
                                                                        ? 'Removing...'
                                                                        : 'Confirm remove'}
                                                                </button>
                                                                <button
                                                                    type="button"
                                                                    disabled={removingId === id.id}
                                                                    onClick={() => setConfirmRemoveId(null)}
                                                                    className="rounded border border-studio-border bg-studio-bg px-2 py-2 font-medium text-studio-ink-muted transition-colors duration-150 hover:text-studio-ink sm:py-1.5"
                                                                >
                                                                    Cancel
                                                                </button>
                                                            </>
                                                        ) : (
                                                            <button
                                                                type="button"
                                                                onClick={() => setConfirmRemoveId(id.id)}
                                                                className="rounded border border-studio-border bg-studio-bg px-2.5 py-2 font-medium text-studio-ink-muted transition-colors duration-150 hover:border-rose-300 hover:text-rose-700 sm:py-1.5"
                                                            >
                                                                Remove
                                                            </button>
                                                        ))}
                                                </div>
                                            ) : (
                                                <span
                                                    className="text-[11px] text-studio-ink-subtle"
                                                    title="Only the owner can manage this identity"
                                                >
                                                    Protected
                                                </span>
                                            )}
                                        </td>
                                    </tr>
                                ))}
                            </tbody>
                        </table>
                    </TableScroll>
                </div>
            </BoardLayout>
        </>
    );
}
