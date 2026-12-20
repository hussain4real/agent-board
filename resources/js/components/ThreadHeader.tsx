import { Link, router } from '@inertiajs/react';
import { useState } from 'react';

import type { LiveConnectionState } from '../hooks/useLiveEvents';
import { BoardMenuButton } from '../layouts/BoardLayout';
import type { Channel, Identity, Project, Thread } from '../types/board';
import { Icon } from './Icon';
import { Dialog, FormErrors, LiveStatus, ThreadStatus, THREAD_STATES } from './Workspace';

interface Props {
    thread: Thread;
    channel: Channel;
    projects: Project[];
    identities: Identity[];
    live: LiveConnectionState;
    backUrl: string;
    hasMessages: boolean;
}

export function ThreadHeader({ thread, channel, projects, identities, live, backUrl, hasMessages }: Props) {
    const [open, setOpen] = useState(false);
    const [saving, setSaving] = useState(false);
    const [saved, setSaved] = useState(false);
    const [errors, setErrors] = useState<Record<string, string>>({});
    const linked = Boolean(thread.github_repo && thread.github_issue_number);
    const githubLabel = `${thread.github_repo}#${thread.github_issue_number}`;
    function change(data: { assignee_id?: number; status?: string; project_id?: number }) {
        if (saving) return;
        setSaving(true);
        setSaved(false);
        setErrors({});
        router.patch(`/threads/${thread.id}`, data, {
            preserveScroll: true,
            onSuccess: () => setSaved(true),
            onError: (errors) => setErrors(errors),
            onFinish: () => setSaving(false),
        });
    }
    function push() {
        if (saving || !window.confirm(`Post the latest message in this thread to ${githubLabel} on GitHub?`)) return;
        setSaving(true);
        router.post(
            `/threads/${thread.id}/sync-github`,
            {},
            {
                preserveScroll: true,
                onSuccess: () => setOpen(false),
                onFinish: () => setSaving(false),
            },
        );
    }

    return (
        <header className="thread-heading">
            <Link
                href={backUrl}
                preserveState
                preserveScroll
                onSuccess={() => {
                    requestAnimationFrame(() => document.getElementById(`thread-row-${thread.id}`)?.focus());
                }}
                aria-label={`Back to #${channel.slug} threads`}
                className="icon-button md:hidden"
            >
                <Icon name="back" size={21} />
            </Link>
            <div className="min-w-0 flex-1">
                <h1 className="md:hidden" title={thread.title}>
                    {thread.title}
                </h1>
                <h2 className="hidden md:block" title={thread.title}>
                    {thread.title}
                </h2>
                <div className="thread-meta">
                    <ThreadStatus status={thread.status} />
                    <span className="inline-flex min-w-0 items-center gap-1 md:hidden">
                        {channel.is_private && <Icon name="lock" size={13} />}
                        <span className="truncate">#{channel.slug}</span>
                    </span>
                    <span className="hidden min-w-0 items-center gap-1 md:inline-flex">
                        <Icon name="people" size={15} />
                        <span className="truncate">
                            {thread.assignee ? `@${thread.assignee.handle}` : 'Unassigned'}
                        </span>
                    </span>
                    {thread.project && (
                        <span className="hidden min-w-0 items-center gap-1 md:inline-flex">
                            <Icon name="folder" size={15} />
                            <span className="truncate">{thread.project.slug}</span>
                        </span>
                    )}
                    {linked && thread.github_url && (
                        <a
                            href={thread.github_url}
                            target="_blank"
                            rel="noreferrer"
                            title={githubLabel}
                            className="touch-link hidden shrink-0 items-center gap-1 font-semibold text-studio-accent hover:underline md:inline-flex"
                        >
                            <Icon name="branch" size={14} />#{thread.github_issue_number}
                        </a>
                    )}
                    <LiveStatus state={live} />
                </div>
            </div>
            <div className="md:hidden">
                <BoardMenuButton />
            </div>
            <button
                aria-label="Thread details and settings"
                aria-haspopup="dialog"
                className="btn btn-plain thread-settings"
                onClick={() => {
                    setOpen(true);
                    setSaved(false);
                }}
            >
                <Icon name="settings" size={19} />
                <span className="hidden xl:inline">Details</span>
            </button>
            <Dialog open={open} onClose={() => setOpen(false)} title="Thread details" description={thread.title}>
                <div className="form-stack">
                    <div className="section-bar">
                        <span>Started by @{thread.created_by?.handle ?? 'unknown'}</span>
                        <LiveStatus state={live} />
                    </div>
                    <label className="field">
                        Status
                        <select
                            disabled={saving}
                            aria-label="Thread status"
                            value={thread.status}
                            onChange={(e) => change({ status: e.target.value })}
                        >
                            {Object.entries(THREAD_STATES).map(([key, label]) => (
                                <option value={key} key={key}>
                                    {label}
                                </option>
                            ))}
                        </select>
                    </label>
                    <label className="field">
                        Assignee
                        <select
                            disabled={saving}
                            aria-label="Thread assignee"
                            value={thread.assignee_identity_id ?? 0}
                            onChange={(e) => change({ assignee_id: Number(e.target.value) })}
                        >
                            <option value={0}>Unassigned</option>
                            {identities.map((id) => (
                                <option key={id.id} value={id.id}>
                                    @{id.handle}
                                </option>
                            ))}
                        </select>
                    </label>
                    {projects.length > 0 && (
                        <label className="field">
                            Project
                            <select
                                disabled={saving}
                                aria-label="Thread project"
                                value={thread.project_id ?? 0}
                                onChange={(e) => change({ project_id: Number(e.target.value) })}
                            >
                                <option value={0}>No project</option>
                                {projects.map((project) => (
                                    <option key={project.id} value={project.id}>
                                        {project.slug}
                                    </option>
                                ))}
                            </select>
                        </label>
                    )}
                    <p role="status" className="muted">
                        {saving ? 'Saving…' : saved ? 'Changes saved' : 'Changes save immediately.'}
                    </p>
                    <FormErrors errors={errors} />
                    {linked && (
                        <div className="section-bar border-t border-studio-border pt-4">
                            <div className="min-w-0 flex-1 wrap-anywhere">
                                {thread.github_url ? (
                                    <a
                                        href={thread.github_url}
                                        target="_blank"
                                        rel="noreferrer"
                                        className="touch-link inline-flex items-center gap-1 font-semibold text-studio-accent hover:underline"
                                    >
                                        {githubLabel}
                                        <Icon name="external" size={15} />
                                    </a>
                                ) : (
                                    <strong>{githubLabel}</strong>
                                )}
                                <p className="muted">
                                    {thread.github_sync_enabled
                                        ? 'Sync on. Repository settings control automatic posts.'
                                        : 'Sync off. You can still push the latest message here.'}
                                </p>
                            </div>
                            <button className="btn" disabled={saving || !hasMessages} onClick={push}>
                                Push latest to GitHub
                            </button>
                        </div>
                    )}
                </div>
            </Dialog>
        </header>
    );
}
