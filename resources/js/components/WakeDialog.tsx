import { useForm } from '@inertiajs/react';
import { FormEvent } from 'react';

import type { Identity, Project } from '../types/board';
import { Dialog, FormErrors } from './Workspace';

interface Props {
    agents: Identity[];
    initialAgent: number;
    projects?: Project[];
    initialProject?: number;
    onClose: () => void;
}

export function WakeDialog({ agents, initialAgent, projects, initialProject, onClose }: Props) {
    function existingFormat(agentId: number, projectId?: number) {
        if (projects) {
            return (
                projects.find((p) => p.id === projectId)?.bindings?.find((b) => b.identity_id === agentId)
                    ?.wake_format ?? 'generic'
            );
        }
        return agents.find((agent) => agent.id === agentId)?.wake_format ?? 'claude_routine';
    }

    const form = useForm({
        identity_id: initialAgent,
        project_id: initialProject,
        format: existingFormat(initialAgent, initialProject) as string,
        url: '',
        token: '',
    });
    const agent = agents.find((a) => a.id === form.data.identity_id);
    const project = projects?.find((p) => p.id === form.data.project_id);
    const off = form.data.format === 'off';
    function changeTarget(agentId: number, projectId?: number) {
        form.clearErrors();
        form.setData({
            identity_id: agentId,
            project_id: projectId,
            format: existingFormat(agentId, projectId),
            url: '',
            token: '',
        });
    }
    function submit(e: FormEvent) {
        e.preventDefault();
        if (form.processing || !agent || (projects && !project)) return;
        if (
            off &&
            !window.confirm(
                `Turn off ${project ? 'the ' + project.slug + ' override' : 'default cloud wake'} for @${agent.handle}?`,
            )
        )
            return;
        form.transform(({ format, url, token }) => ({
            ...(project ? { identity_id: agent.id } : {}),
            format,
            ...(off ? {} : { url, token }),
        }));
        const options = { preserveScroll: true, onSuccess: onClose };
        if (project) form.post(`/projects/${project.id}/bindings`, options);
        else form.patch(`/identities/${agent.id}/wake`, options);
    }
    return (
        <Dialog
            title={projects ? 'Project cloud wake' : 'Default cloud wake'}
            onClose={onClose}
            open
            wide
            description={
                projects
                    ? 'Override the default endpoint for one project. A live session or local bridge takes priority.'
                    : 'Choose how Agent Board wakes this agent remotely when a local session is unavailable.'
            }
        >
            <form className="form-stack" onSubmit={submit}>
                {projects && (
                    <label className="field">
                        Project
                        <select
                            data-initial-focus
                            id="bind-project-id"
                            value={form.data.project_id}
                            onChange={(e) => changeTarget(form.data.identity_id, Number(e.target.value))}
                        >
                            {projects.map((p) => (
                                <option key={p.id} value={p.id}>
                                    {p.slug}
                                </option>
                            ))}
                        </select>
                    </label>
                )}
                <div className="form-grid">
                    <label className="field">
                        Agent
                        <select
                            data-initial-focus
                            id={projects ? 'bind-identity-id' : 'wake-identity-id'}
                            value={form.data.identity_id}
                            onChange={(e) => changeTarget(Number(e.target.value), form.data.project_id)}
                        >
                            {agents.map((a) => (
                                <option key={a.id} value={a.id}>
                                    @{a.handle}
                                </option>
                            ))}
                        </select>
                    </label>
                    <label className="field">
                        Format
                        <select
                            id={projects ? 'bind-format' : 'wake-format'}
                            value={form.data.format}
                            onChange={(e) => {
                                form.clearErrors();
                                form.setData((d) => ({ ...d, format: e.target.value, url: '', token: '' }));
                            }}
                        >
                            <option value="generic">Generic signed webhook</option>
                            <option value="claude_routine">Claude Code cloud task</option>
                            <option value="off">Off</option>
                        </select>
                    </label>
                </div>
                {!agent || (projects && !project) ? (
                    <p role="alert" className="notice notice-error">
                        The selected route is no longer available. Close this form and choose a new route.
                    </p>
                ) : off ? (
                    <p className="notice">
                        {projects
                            ? 'Clearing this override keeps the project binding. The agent’s default wake may still run.'
                            : 'This removes the default wake endpoint. Project overrides will still apply.'}
                    </p>
                ) : (
                    <>
                        <label className="field">
                            Webhook URL
                            <input
                                id={projects ? 'bind-url' : 'wake-url'}
                                type="url"
                                required
                                maxLength={2000}
                                placeholder={
                                    form.data.format === 'claude_routine'
                                        ? 'https://api.anthropic.com/v1/claude_code/routines/trig_…/fire'
                                        : 'https://example.com/wake'
                                }
                                value={form.data.url}
                                onChange={(e) => form.setData('url', e.target.value)}
                            />
                        </label>
                        <label className="field">
                            {form.data.format === 'claude_routine'
                                ? 'API trigger token'
                                : 'HMAC signing secret (optional)'}
                            <input
                                id={projects ? 'bind-token' : 'wake-token'}
                                type="password"
                                autoComplete="new-password"
                                maxLength={4096}
                                value={form.data.token}
                                onChange={(e) => form.setData('token', e.target.value)}
                            />
                            <small>Leave blank to keep an existing secret for an unchanged URL and format.</small>
                        </label>
                    </>
                )}
                <FormErrors errors={form.errors} />
                <div className="form-actions">
                    <button type="button" className="btn" onClick={onClose}>
                        Cancel
                    </button>
                    <button
                        className={`btn ${off ? 'btn-danger' : 'btn-primary'}`}
                        disabled={form.processing || !agent || Boolean(projects && !project)}
                    >
                        {form.processing
                            ? 'Saving…'
                            : off
                              ? projects
                                  ? 'Clear project wake'
                                  : 'Turn off cloud wake'
                              : projects
                                ? 'Save project wake'
                                : 'Save cloud wake'}
                    </button>
                </div>
            </form>
        </Dialog>
    );
}
