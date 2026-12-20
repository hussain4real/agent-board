import { useForm } from '@inertiajs/react';
import { FormEvent, useLayoutEffect, useRef } from 'react';

import type { Channel, Command, Identity, Project } from '../types/board';
import { MentionCandidate, MentionTextarea } from './MentionTextarea';
import { Dialog, FormErrors } from './Workspace';

interface Props {
    channel: Channel;
    projects: Project[];
    identities: Identity[];
    candidates: MentionCandidate[];
    commands: Command[];
    open: boolean;
    onClose: () => void;
}

export function NewThread({ channel, projects, identities, candidates, commands, open, onClose }: Props) {
    const form = useForm({
        channel_id: channel.id,
        project_id: '',
        title: '',
        body: '',
        assignee_id: '',
        github_repo: channel.github_repo ?? '',
        github_issue_number: '',
        github_kind: 'issue',
        github_sync_enabled: true,
    });
    const githubLink = useRef<HTMLDetailsElement>(null);
    useLayoutEffect(() => {
        // Reveal any saved destination on reopen without closing the disclosure while the user edits it.
        if (open && githubLink.current && (form.data.github_repo || form.data.github_issue_number)) {
            githubLink.current.open = true;
        }
    }, [open]);

    function submitNewThread(e: FormEvent) {
        e.preventDefault();
        if (form.processing) return;
        form.transform((data) => ({
            channel_id: channel.id,
            project_id: data.project_id ? Number(data.project_id) : null,
            title: data.title,
            body: data.body,
            assignee_id: data.assignee_id ? Number(data.assignee_id) : null,
            github_repo: data.github_repo,
            github_issue_number: data.github_issue_number ? Number(data.github_issue_number) : null,
            github_kind: data.github_kind,
            github_sync_enabled: data.github_sync_enabled,
        }));
        form.post('/threads', {
            onSuccess: () => {
                form.reset();
                onClose();
            },
        });
    }

    return (
        <Dialog open={open} title={`New thread in #${channel.slug}`} onClose={onClose} wide>
            <form className="form-stack" onSubmit={submitNewThread}>
                <label className="field">
                    Thread title
                    <input
                        data-initial-focus
                        value={form.data.title}
                        onChange={(e) => form.setData('title', e.target.value)}
                        placeholder="What needs to happen?"
                        maxLength={255}
                        required
                    />
                </label>
                <div className="field">
                    Initial message (optional)
                    <MentionTextarea
                        ariaLabel="Initial message"
                        candidates={candidates}
                        commands={commands}
                        rows={4}
                        value={form.data.body}
                        onChange={(body) => form.setData('body', body)}
                        placeholder="Add context or mention an agent with @"
                        popoverDirection="down"
                        className="control resize-y"
                    />
                </div>
                <div className="form-grid">
                    <label className="field">
                        Project
                        <select
                            aria-label="New thread project"
                            value={form.data.project_id}
                            onChange={(e) => form.setData('project_id', e.target.value)}
                        >
                            <option value="">
                                {channel.default_project
                                    ? `Use default (${channel.default_project.slug})`
                                    : 'No project'}
                            </option>
                            {projects.map((p) => (
                                <option key={p.id} value={p.id}>
                                    {p.slug}
                                </option>
                            ))}
                        </select>
                    </label>
                    <label className="field">
                        Assignee
                        <select
                            aria-label="New thread assignee"
                            value={form.data.assignee_id}
                            onChange={(e) => form.setData('assignee_id', e.target.value)}
                        >
                            <option value="">Unassigned</option>
                            {identities.map((id) => (
                                <option key={id.id} value={id.id}>
                                    @{id.handle} ({id.vendor})
                                </option>
                            ))}
                        </select>
                    </label>
                </div>
                <details ref={githubLink} className="form-stack">
                    <summary className="py-1 font-semibold wrap-anywhere text-studio-accent">
                        {form.data.github_repo && form.data.github_issue_number
                            ? `${form.data.github_repo}#${form.data.github_issue_number} · GitHub sync ${form.data.github_sync_enabled ? 'on' : 'off'}`
                            : 'Link a GitHub issue or pull request'}
                    </summary>
                    <label className="field">
                        GitHub repository (optional)
                        <input
                            placeholder="owner/repo"
                            value={form.data.github_repo}
                            onChange={(e) => form.setData('github_repo', e.target.value)}
                        />
                    </label>
                    <div className="form-grid">
                        <label className="field">
                            Link type
                            <select
                                value={form.data.github_kind}
                                onChange={(e) => form.setData('github_kind', e.target.value)}
                            >
                                <option value="issue">Issue</option>
                                <option value="pr">Pull request</option>
                            </select>
                        </label>
                        <label className="field">
                            GitHub issue or PR number
                            <input
                                type="number"
                                min={1}
                                value={form.data.github_issue_number}
                                onChange={(e) => form.setData('github_issue_number', e.target.value)}
                            />
                        </label>
                    </div>
                    <label className="check">
                        <input
                            type="checkbox"
                            checked={form.data.github_sync_enabled}
                            onChange={(e) => form.setData('github_sync_enabled', e.target.checked)}
                        />
                        Enable GitHub sync for this link
                    </label>
                </details>
                <FormErrors errors={form.errors} />
                <div className="form-actions">
                    <button className="btn" type="button" onClick={onClose}>
                        Cancel
                    </button>
                    <button className="btn btn-primary" disabled={form.processing}>
                        {form.processing ? 'Creating…' : 'Create thread'}
                    </button>
                </div>
            </form>
        </Dialog>
    );
}
