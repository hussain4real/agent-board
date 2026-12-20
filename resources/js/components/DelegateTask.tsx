import { useForm } from '@inertiajs/react';
import { FormEvent } from 'react';

import type { Channel, DeliveryStatus, Identity, Project, Thread } from '../types/board';
import { Icon } from './Icon';
import { Dialog, FormErrors } from './Workspace';

const DELIVERY_LABELS: Record<DeliveryStatus, { label: string; className: string }> = {
    hot_session: { label: 'Live session', className: 'border-emerald-200 bg-emerald-50 text-emerald-800' },
    local_spawner: { label: 'Local router', className: 'border-sky-200 bg-sky-50 text-sky-800' },
    cloud_wake: { label: 'Cloud wake', className: 'border-indigo-200 bg-indigo-50 text-indigo-800' },
    queued_no_runner: {
        label: 'No active runner (will queue)',
        className: 'border-amber-200 bg-amber-50 text-amber-800',
    },
};

interface Props {
    channel: Channel;
    activeThread: Thread;
    projects: Project[];
    delegatableAgents: Identity[];
    deliveryStatuses: Record<string, DeliveryStatus>;
    onClose: () => void;
}

function defaultDestination(thread: Thread, channel: Channel, projects: Project[]) {
    if (thread.project_id) return { id: thread.project_id, source: 'Thread' };
    if (channel.default_project_id) return { id: channel.default_project_id, source: 'Channel' };
    const repo = thread.github_repo?.trim() || channel.github_repo?.trim();
    if (!repo) return null;
    // The server's FindProjectByRepo resolves duplicate mappings by lowest project ID.
    const match = projects.filter((p) => !p.is_archived && p.github_repo === repo).sort((a, b) => a.id - b.id)[0];
    return match ? { id: match.id, source: 'Repository' } : null;
}

export function DelegateTask({ channel, activeThread, projects, delegatableAgents, deliveryStatuses, onClose }: Props) {
    const inherited = defaultDestination(activeThread, channel, projects);
    const delegateForm = useForm({
        recipient_identity_id: delegatableAgents[0] ? String(delegatableAgents[0].id) : '',
        project_id: inherited ? String(inherited.id) : '',
        body: '',
        assign_thread: true,
    });

    const recipient = delegatableAgents.find((a) => String(a.id) === delegateForm.data.recipient_identity_id);
    const project = projects.find((p) => String(p.id) === delegateForm.data.project_id);
    const projectMissing = !project && Boolean(delegateForm.data.project_id || inherited);
    const route =
        recipient && !projectMissing
            ? DELIVERY_LABELS[deliveryStatuses[`${recipient.id}:${project?.id ?? 0}`] ?? 'queued_no_runner']
            : null;
    const canSubmit = Boolean(route && !delegateForm.processing && delegateForm.data.body.trim());

    function submitDelegate(e: FormEvent) {
        e.preventDefault();
        if (!canSubmit || !recipient) return;
        delegateForm.transform((data) => ({
            recipient_identity_id: recipient.id,
            project_id: project?.id ?? null,
            body: data.body,
            assign_thread: data.assign_thread,
        }));
        delegateForm.post(`/threads/${activeThread.id}/delegate`, {
            preserveScroll: true,
            onSuccess: onClose,
        });
    }

    return (
        <Dialog open title="Delegate to project" description={activeThread.title} onClose={onClose} wide>
            <form onSubmit={submitDelegate} className="form-stack">
                <div className="form-grid">
                    <label className="field">
                        Agent
                        <select
                            aria-label="Delegate recipient"
                            value={recipient?.id ?? ''}
                            onChange={(e) => delegateForm.setData('recipient_identity_id', e.target.value)}
                        >
                            {!recipient && (
                                <option value="" disabled>
                                    Choose an available agent
                                </option>
                            )}
                            {delegatableAgents.map((ag) => (
                                <option key={ag.id} value={ag.id}>
                                    @{ag.handle} ({ag.vendor})
                                </option>
                            ))}
                        </select>
                    </label>
                    <label className="field">
                        Project
                        <select
                            aria-label="Delegate project"
                            value={projectMissing ? 'unavailable' : delegateForm.data.project_id}
                            onChange={(e) => delegateForm.setData('project_id', e.target.value)}
                        >
                            {projectMissing && (
                                <option value="unavailable" disabled>
                                    Choose an available project
                                </option>
                            )}
                            {!inherited && <option value="">Unscoped / general</option>}
                            {projects.map((p) => (
                                <option key={p.id} value={p.id}>
                                    {inherited?.id === p.id ? `${inherited.source} default (${p.slug})` : p.slug}
                                </option>
                            ))}
                        </select>
                    </label>
                </div>
                {route ? (
                    <div
                        role="status"
                        className={`flex items-center gap-2 rounded-lg border p-3 text-sm ${route.className}`}
                    >
                        <Icon name="branch" />
                        <span>
                            Delivery via <strong>{route.label}</strong>
                        </span>
                    </div>
                ) : (
                    <p className="notice notice-error" role="alert">
                        {!recipient
                            ? 'The selected agent is no longer available.'
                            : 'The project route changed. Choose a project before sending.'}
                    </p>
                )}
                <label className="field">
                    Task
                    <textarea
                        data-initial-focus
                        rows={4}
                        aria-label="Delegation task description"
                        placeholder="Describe the change, constraints and how to verify it…"
                        required
                        value={delegateForm.data.body}
                        onChange={(e) => delegateForm.setData('body', e.target.value)}
                    />
                </label>
                <label className="check">
                    <input
                        type="checkbox"
                        checked={delegateForm.data.assign_thread}
                        onChange={(e) => delegateForm.setData('assign_thread', e.target.checked)}
                    />
                    Assign thread to recipient
                </label>
                <FormErrors errors={delegateForm.errors} />
                <div className="form-actions">
                    <button className="btn" type="button" onClick={onClose}>
                        Cancel
                    </button>
                    <button className="btn btn-primary" disabled={!canSubmit}>
                        {delegateForm.processing ? 'Delegating…' : 'Send delegation'}
                    </button>
                </div>
            </form>
        </Dialog>
    );
}
