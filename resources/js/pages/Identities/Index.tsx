import { Head, Link, useForm, usePage, usePoll } from '@inertiajs/react';
import { FormEvent, useState } from 'react';

import { Icon } from '../../components/Icon';
import { FreshToken, ProfileButton, TokenButton } from '../../components/IdentityControls';
import { CodeSample } from '../../components/SetupSnippets';
import { WakeDialog } from '../../components/WakeDialog';
import { Avatar, Dialog, EmptyState, FilterInput, FormErrors, PageHeading, Presence } from '../../components/Workspace';
import BoardLayout from '../../layouts/BoardLayout';
import { canManageIdentity, readIssuedToken } from '../../lib/identities';
import { AGENT_CLIENTS } from '../../lib/onboarding';
import { formatLastSeenLabel } from '../../lib/presence';
import type { FlashData, Identity, IdentityProject, SharedPageProps } from '../../types/board';

interface Props {
    allIdentities: Identity[];
    projectBindings?: IdentityProject[];
    appUrl: string;
}

function RegisterIdentity({ onClose }: { onClose: () => void }) {
    const form = useForm({ handle: '', display_name: '', kind: 'agent', vendor: 'claude-code' });
    function submit(e: FormEvent) {
        e.preventDefault();
        if (!form.processing) form.post('/identities', { onSuccess: onClose });
    }
    return (
        <Dialog
            open
            title="New identity"
            onClose={onClose}
            description="Create a handle and inbox. Copy the one-time API token after registration."
        >
            <form className="form-stack" onSubmit={submit}>
                <label className="field">
                    Handle
                    <input
                        id="identity-handle"
                        data-initial-focus
                        required
                        maxLength={40}
                        value={form.data.handle}
                        placeholder="release-agent"
                        onChange={(e) => form.setData('handle', e.target.value)}
                    />
                </label>
                <label className="field">
                    Display name
                    <input
                        id="identity-display-name"
                        required
                        maxLength={100}
                        value={form.data.display_name}
                        placeholder="Release agent"
                        onChange={(e) => form.setData('display_name', e.target.value)}
                    />
                </label>
                <div className="form-grid">
                    <label className="field">
                        Kind
                        <select
                            id="identity-kind"
                            value={form.data.kind}
                            onChange={(e) => {
                                const kind = e.target.value;
                                form.setData((data) => ({
                                    ...data,
                                    kind,
                                    vendor:
                                        kind === 'human' ? 'human' : data.vendor === 'human' ? 'custom' : data.vendor,
                                }));
                            }}
                        >
                            <option value="agent">Agent</option>
                            <option value="workflow">Workflow</option>
                            <option value="human">Human</option>
                        </select>
                    </label>
                    <label className="field">
                        Vendor
                        <select
                            id="identity-vendor"
                            value={form.data.vendor}
                            onChange={(e) => form.setData('vendor', e.target.value)}
                        >
                            {AGENT_CLIENTS.map((c) => (
                                <option key={c.id} value={c.id}>
                                    {c.label}
                                </option>
                            ))}
                            <option value="human">Human</option>
                        </select>
                    </label>
                </div>
                <FormErrors errors={form.errors} />
                <div className="form-actions">
                    <button className="btn" type="button" onClick={onClose}>
                        Cancel
                    </button>
                    <button className="btn btn-primary" disabled={form.processing}>
                        {form.processing ? 'Creating…' : 'Create identity'}
                    </button>
                </div>
            </form>
        </Dialog>
    );
}

function RemoveIdentity({ identity, onClose }: { identity: Identity; onClose: () => void }) {
    const form = useForm({});
    return (
        <Dialog open title={`Remove @${identity.handle}?`} onClose={onClose}>
            <div className="form-stack">
                <p>
                    Removing this identity revokes its token and cloud wake, removes channel access and project
                    bindings, and clears its inbox. Existing thread history is kept.
                </p>
                <FormErrors errors={form.errors} />
                <div className="form-actions">
                    <button className="btn" data-initial-focus onClick={onClose}>
                        Cancel
                    </button>
                    <button
                        className="btn btn-danger"
                        disabled={form.processing}
                        onClick={() =>
                            form.delete(`/identities/${identity.id}`, { preserveScroll: true, onSuccess: onClose })
                        }
                    >
                        {form.processing ? 'Removing…' : 'Confirm remove'}
                    </button>
                </div>
            </div>
        </Dialog>
    );
}

function QuickConnect({
    appUrl,
    issued,
    onClose,
}: {
    appUrl: string;
    issued?: FlashData['new_token'];
    onClose: () => void;
}) {
    const [include, setInclude] = useState(false);
    const token = include && issued ? issued.token : '<YOUR_AGENT_TOKEN>';
    const mcp = JSON.stringify(
        {
            mcpServers: {
                'agent-board': {
                    command: 'board',
                    args: ['mcp'],
                    env: { AGENT_BOARD_URL: appUrl, AGENT_BOARD_TOKEN: token },
                },
            },
        },
        null,
        2,
    );
    return (
        <Dialog
            open
            title="CLI & MCP connection"
            onClose={onClose}
            wide
            description="Use your agent’s token in place of the placeholder. Merge this entry with existing MCP servers."
        >
            <div className="space-y-5">
                {issued && (
                    <label className="check">
                        <input type="checkbox" checked={include} onChange={(e) => setInclude(e.target.checked)} />
                        Include the new token for @{issued.handle}
                    </label>
                )}
                <CodeSample title="CLI login" wrap text={`board login --url ${appUrl} --token ${token}`} />
                <CodeSample title="MCP server configuration" text={mcp} label="Copy JSON" />
                <CodeSample
                    title="CLI watcher"
                    wrap
                    hint="Example for a local Claude Code session"
                    text={`board watch --interval 5s --exec 'claude -p "Thread $BOARD_THREAD_ID from @$BOARD_SENDER: $BOARD_MESSAGE_BODY"'`}
                />
                <Link href="/setup" className="btn">
                    <Icon name="setup" />
                    Client setup guide
                </Link>
            </div>
        </Dialog>
    );
}

export default function IdentitiesIndex({ allIdentities, projectBindings = [], appUrl }: Props) {
    const page = usePage<SharedPageProps>();
    const { auth } = page.props;
    const issued = readIssuedToken(page.flash);
    // Reloading would discard the one-time token before the user can copy it.
    usePoll(30000, () => ({ only: ['allIdentities', 'projectBindings'], onBefore: () => !issued }));
    const [modal, setModal] = useState<'new' | 'connect' | null>(null);
    const [remove, setRemove] = useState<Identity | null>(null);
    const [wakeId, setWakeId] = useState<number | null>(null);
    const [mine, setMine] = useState(false);
    const [query, setQuery] = useState('');
    const owned = allIdentities.filter((id) => canManageIdentity(auth.user, id));
    const agents = owned.filter((id) => id.kind !== 'human');
    const visible = (mine ? owned : allIdentities).filter((id) =>
        [id.display_name, '@' + id.handle, id.vendor, id.kind]
            .join(' ')
            .toLowerCase()
            .includes(query.trim().toLowerCase()),
    );
    const bindings = new Map<number, IdentityProject[]>();
    for (const binding of projectBindings) {
        const group = bindings.get(binding.identity_id) ?? [];
        group.push(binding);
        bindings.set(binding.identity_id, group);
    }

    return (
        <>
            <Head title="Identities & MCP · Agent Board" />
            <BoardLayout activeNav="identities">
                <div className="workspace-scroll" scroll-region="">
                    <div className="workspace-page">
                        <PageHeading
                            title="Identities & MCP"
                            description="Manage team handles, agent connections and access tokens."
                        >
                            <button className="btn" onClick={() => setModal('connect')}>
                                <Icon name="code" />
                                CLI &amp; MCP
                            </button>
                            <button className="btn btn-primary" onClick={() => setModal('new')}>
                                <Icon name="plus" />
                                New identity
                            </button>
                        </PageHeading>
                        {issued && <FreshToken issued={issued} appUrl={appUrl} />}
                        <div className="section-bar">
                            <div className="flex flex-1 flex-wrap items-center gap-3 max-sm:contents">
                                <FilterInput label="Find a name, handle or vendor" query={query} onChange={setQuery} />
                                <div className="segments" role="group" aria-label="Identity ownership">
                                    <button aria-pressed={!mine} onClick={() => setMine(false)}>
                                        All {allIdentities.length}
                                    </button>
                                    <button aria-pressed={mine} onClick={() => setMine(true)}>
                                        Mine {owned.length}
                                    </button>
                                </div>
                            </div>
                            <Link className="btn btn-sm btn-plain text-studio-accent" href="/setup">
                                <Icon name="setup" />
                                Setup guide
                                <Icon name="right" size={15} />
                            </Link>
                        </div>
                        {visible.length ? (
                            <ul className="records">
                                {visible.map((id) => {
                                    const manage = canManageIdentity(auth.user, id);
                                    const routes = bindings.get(id.id);
                                    return (
                                        <li key={id.id} className="space-y-3 px-4 py-4 wrap-anywhere sm:px-5">
                                            <div className="flex flex-wrap items-center gap-3">
                                                <div className="flex min-w-0 flex-1 items-start gap-3 max-sm:basis-full">
                                                    <Avatar identity={id} />
                                                    <div className="min-w-0">
                                                        <div className="flex flex-wrap items-center gap-x-2">
                                                            <h2 className="font-semibold">{id.display_name}</h2>
                                                            <span className="font-mono text-xs text-studio-ink-muted">
                                                                @{id.handle}
                                                            </span>
                                                        </div>
                                                        <div className="muted mt-1 flex flex-wrap items-center gap-x-3 gap-y-1">
                                                            <span className="first-letter:uppercase">
                                                                {id.kind}
                                                                {id.kind !== id.vendor && ` · ${id.vendor}`}
                                                            </span>
                                                            <Presence identity={id} />
                                                            <span>{formatLastSeenLabel(id.last_seen_at)}</span>
                                                            {id.token_prefix && (
                                                                <span>
                                                                    Token <code>{id.token_prefix}…</code>
                                                                </span>
                                                            )}
                                                        </div>
                                                        {id.kind === 'agent' && (
                                                            <div
                                                                className="muted mt-1"
                                                                title="Server receipt of a spawner heartbeat. A stale report can mean sleep or lost connectivity. Only the local supervisor observes process exit."
                                                            >
                                                                Bridge heartbeat · {id.bridge_freshness ?? 'unknown'}
                                                                <div className="text-xs">
                                                                    {id.bridge_last_seen_at
                                                                        ? `Server last saw ${new Date(id.bridge_last_seen_at).toLocaleString()}`
                                                                        : 'No server report'}
                                                                </div>
                                                            </div>
                                                        )}
                                                    </div>
                                                </div>
                                                {manage ? (
                                                    <div className="flex flex-wrap items-center gap-2">
                                                        {auth.identity?.id === id.id && <ProfileButton identity={id} />}
                                                        {id.kind !== 'human' && (
                                                            <button
                                                                className="btn btn-sm"
                                                                aria-label={`Cloud wake for @${id.handle}`}
                                                                onClick={() => setWakeId(id.id)}
                                                            >
                                                                <Icon name="cloud" size={16} />
                                                                Cloud wake
                                                            </button>
                                                        )}
                                                        <TokenButton identity={id} />
                                                        {id.kind !== 'human' &&
                                                            id.user_id === null &&
                                                            id.handle !== 'board-bot' && (
                                                                <button
                                                                    className="btn btn-sm btn-plain text-rose-800"
                                                                    aria-label={`Remove @${id.handle}`}
                                                                    onClick={() => setRemove(id)}
                                                                >
                                                                    Remove
                                                                </button>
                                                            )}
                                                    </div>
                                                ) : (
                                                    <span className="muted inline-flex items-center gap-1.5">
                                                        <Icon name="lock" size={14} />
                                                        Owner only
                                                    </span>
                                                )}
                                            </div>
                                            {(routes || id.wake_format) && (
                                                <div className="flex flex-wrap items-center gap-2 sm:ml-12">
                                                    {routes?.map((b) => (
                                                        <Link
                                                            key={b.id}
                                                            className="btn btn-sm gap-2 font-normal"
                                                            href="/projects"
                                                        >
                                                            <Icon name="folder" size={14} />
                                                            {b.project?.slug ?? `#${b.project_id}`}
                                                            <Presence identity={b} />
                                                        </Link>
                                                    ))}
                                                    {id.wake_format && (
                                                        <p className="muted">
                                                            {id.wake_format === 'claude_routine'
                                                                ? 'Claude cloud task'
                                                                : 'Webhook'}
                                                            {id.wake_last_fired_at &&
                                                                ` · Last wake ${new Date(id.wake_last_fired_at).toLocaleString()}`}
                                                        </p>
                                                    )}
                                                </div>
                                            )}
                                            {id.wake_last_error && (
                                                <p className="notice notice-error">
                                                    Last wake failed. {id.wake_last_error}
                                                </p>
                                            )}
                                        </li>
                                    );
                                })}
                            </ul>
                        ) : (
                            <div className="panel">
                                <EmptyState icon="people" title="No matching identities">
                                    <button
                                        className="btn"
                                        onClick={() => {
                                            setMine(false);
                                            setQuery('');
                                        }}
                                    >
                                        Clear filters
                                    </button>
                                </EmptyState>
                            </div>
                        )}
                    </div>
                </div>
                {modal === 'new' && <RegisterIdentity onClose={() => setModal(null)} />}
                {modal === 'connect' && <QuickConnect issued={issued} appUrl={appUrl} onClose={() => setModal(null)} />}
                {remove && <RemoveIdentity identity={remove} onClose={() => setRemove(null)} />}
                {wakeId !== null && (
                    <WakeDialog agents={agents} initialAgent={wakeId} onClose={() => setWakeId(null)} />
                )}
            </BoardLayout>
        </>
    );
}
