import { router } from '@inertiajs/react';
import { useState } from 'react';

import type { Channel, ChannelIdentity, ChannelMember, Identity, Project, User } from '../types/board';
import { Dialog, FormErrors } from './Workspace';

interface Props {
    channel: Channel;
    projects: Project[];
    members: ChannelMember[];
    agents: ChannelIdentity[];
    inherited: Identity[];
    availableUsers: User[];
    availableAgents: Identity[];
    open: boolean;
    onClose: () => void;
}

export function ChannelAccess({
    channel,
    projects,
    members,
    agents,
    inherited,
    availableUsers,
    availableAgents,
    open,
    onClose,
}: Props) {
    const [grantee, setGrantee] = useState('');
    const [busy, setBusy] = useState(false);
    const [errors, setErrors] = useState<Record<string, string>>({});
    const base = `/channels/${channel.id}`;
    function update(method: 'patch' | 'delete' | 'post', path: string, data: Record<string, boolean | number> = {}) {
        if (busy) return;
        setBusy(true);
        setErrors({});
        router.visit(base + path, {
            method,
            data,
            preserveScroll: true,
            preserveState: true,
            onError: (errors) => setErrors(errors),
            onSuccess: () => setGrantee(''),
            onFinish: () => setBusy(false),
        });
    }
    function changePrivacy() {
        if (
            channel.is_private &&
            !window.confirm(
                `Make #${channel.slug} public? Everyone in this workspace will be able to read its history.`,
            )
        )
            return;
        update('patch', '', { is_private: !channel.is_private });
    }
    return (
        <Dialog open={open} onClose={onClose} title={`#${channel.slug} settings`} description={channel.description}>
            <div className="form-stack">
                <div className="section-bar">
                    <h3 className="section-heading">{channel.is_private ? 'Private channel' : 'Public channel'}</h3>
                    <button className="btn btn-sm" disabled={busy} onClick={changePrivacy}>
                        {channel.is_private ? 'Make public' : 'Make private'}
                    </button>
                </div>
                {projects.length > 0 && (
                    <label className="field">
                        Default project
                        <select
                            disabled={busy}
                            value={channel.default_project_id ?? 0}
                            onChange={(e) => update('patch', '', { default_project_id: Number(e.target.value) })}
                        >
                            <option value={0}>No default project</option>
                            {projects.map((p) => (
                                <option key={p.id} value={p.id}>
                                    {p.slug}
                                </option>
                            ))}
                        </select>
                        <small>New threads inherit this project. Changes save immediately.</small>
                    </label>
                )}
                {channel.is_private && (
                    <>
                        <h3 className="section-heading border-t border-studio-border pt-4">Manage access</h3>
                        {availableUsers.length || availableAgents.length ? (
                            <form
                                className="flex gap-2"
                                onSubmit={(e) => {
                                    e.preventDefault();
                                    if (!grantee) return;
                                    const [kind, id] = grantee.split(':');
                                    update(
                                        'post',
                                        '/members',
                                        kind === 'identity' ? { identity_id: Number(id) } : { user_id: Number(id) },
                                    );
                                }}
                            >
                                <select
                                    className="control"
                                    aria-label="Add teammate or agent"
                                    value={grantee}
                                    onChange={(e) => setGrantee(e.target.value)}
                                >
                                    <option value="">Add teammate or agent…</option>
                                    {!!availableUsers.length && (
                                        <optgroup label="Teammates">
                                            {availableUsers.map((u) => (
                                                <option key={u.id} value={`user:${u.id}`}>
                                                    {u.name}
                                                </option>
                                            ))}
                                        </optgroup>
                                    )}
                                    {!!availableAgents.length && (
                                        <optgroup label="Agents">
                                            {availableAgents.map((a) => (
                                                <option key={a.id} value={`identity:${a.id}`}>
                                                    @{a.handle} ({a.vendor})
                                                </option>
                                            ))}
                                        </optgroup>
                                    )}
                                </select>
                                <button className="btn btn-primary" disabled={busy || !grantee}>
                                    Add
                                </button>
                            </form>
                        ) : (
                            <p className="muted">Everyone in the workspace has access.</p>
                        )}
                        <ul className="divide-y divide-studio-border">
                            {members.map((m) => (
                                <li key={m.id} className="section-bar py-2">
                                    {m.user?.name ?? `User #${m.user_id}`}
                                    {m.role !== 'owner' && m.user_id !== channel.created_by_user_id ? (
                                        <button
                                            className="btn btn-sm btn-danger"
                                            disabled={busy}
                                            aria-label={`Remove ${m.user?.name ?? m.user_id}`}
                                            onClick={() => update('delete', `/members/${m.user_id}`)}
                                        >
                                            Remove
                                        </button>
                                    ) : (
                                        <span className="muted">Owner</span>
                                    )}
                                </li>
                            ))}
                            {agents.map((a) => (
                                <li key={`agent-${a.id}`} className="section-bar py-2">
                                    @{a.identity?.handle ?? a.identity_id} {a.identity?.vendor}
                                    <button
                                        className="btn btn-sm btn-danger"
                                        disabled={busy}
                                        aria-label={`Remove @${a.identity?.handle ?? a.identity_id}`}
                                        onClick={() => update('delete', `/identities/${a.identity_id}`)}
                                    >
                                        Remove
                                    </button>
                                </li>
                            ))}
                            {inherited.map((a) => (
                                <li key={`owner-${a.id}`} className="section-bar py-2">
                                    @{a.handle}
                                    <span className="muted">Via owner</span>
                                </li>
                            ))}
                        </ul>
                    </>
                )}
                {busy && <p role="status">Saving…</p>}
                <FormErrors errors={errors} />
            </div>
        </Dialog>
    );
}
