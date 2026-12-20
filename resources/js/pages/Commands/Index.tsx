import { Head, Link, useForm, usePage } from '@inertiajs/react';
import { FormEvent, useState } from 'react';

import { Icon } from '../../components/Icon';
import { Dialog, EmptyState, FilterInput, FormErrors, PageHeading, Toggle } from '../../components/Workspace';
import BoardLayout from '../../layouts/BoardLayout';
import { formatMessageTimestamp } from '../../lib/delivery';
import type { Command, CommandRun, SharedPageProps } from '../../types/board';

interface Props {
    commands: Command[];
    runs: CommandRun[];
}

const handlers: Record<Command['handler_type'], string> = {
    agent_dispatch: 'Agent dispatch',
    builtin: 'Built-in',
    webhook: 'HTTP webhook',
    github_dispatch: 'GitHub Actions',
};

function CommandRow({ command }: { command: Command }) {
    const toggle = useForm({});
    return (
        <li className="record">
            <div className="min-w-0 flex-[1_1_16rem]">
                <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
                    <h2 className="font-mono text-[.94rem] font-semibold text-studio-accent">/{command.name}</h2>
                    <span className="muted">{handlers[command.handler_type]}</span>
                    {command.target_identity && <span className="muted">@{command.target_identity.handle}</span>}
                    {command.github_workflow && <code className="text-xs">{command.github_workflow}</code>}
                </div>
                {command.description && (
                    <p className="mt-1 text-sm leading-relaxed text-studio-ink-muted">{command.description}</p>
                )}
            </div>
            <Toggle
                label={`Enable /${command.name}`}
                enabled={command.is_enabled}
                busy={toggle.processing}
                onChange={() => toggle.patch(`/commands/${command.id}/toggle`, { preserveScroll: true })}
            />
        </li>
    );
}

export default function CommandsIndex({ commands, runs }: Props) {
    const { sidebar } = usePage<SharedPageProps>().props;
    const [open, setOpen] = useState(false);
    const [history, setHistory] = useState(false);
    const [query, setQuery] = useState('');
    const shown = commands.filter((cmd) =>
        `/${cmd.name} ${cmd.description} ${handlers[cmd.handler_type]} ${cmd.target_identity?.handle ?? ''}`
            .toLowerCase()
            .includes(query.trim().toLowerCase()),
    );
    const form = useForm({
        name: '',
        description: '',
        handler_type: 'agent_dispatch',
        target_identity_id: '',
        webhook_url: '',
        webhook_secret: '',
        github_repo: '',
        github_workflow: '',
        prompt_template: '{{args}}',
    });

    function close() {
        form.reset('webhook_secret');
        setOpen(false);
    }

    function submit(e: FormEvent) {
        e.preventDefault();
        if (form.processing) return;
        form.transform((data) => ({
            ...data,
            target_identity_id:
                ['agent_dispatch', 'builtin'].includes(data.handler_type) && data.target_identity_id
                    ? Number(data.target_identity_id)
                    : null,
            webhook_url: data.handler_type === 'webhook' ? data.webhook_url : '',
            webhook_secret: data.handler_type === 'webhook' ? data.webhook_secret : '',
            github_workflow: data.handler_type === 'github_dispatch' ? data.github_workflow : '',
            github_repo: data.handler_type === 'github_dispatch' ? data.github_repo : '',
        }));
        form.post('/commands', {
            onSuccess: () => {
                form.reset();
                setQuery('');
                setHistory(false);
                setOpen(false);
            },
        });
    }

    return (
        <BoardLayout activeNav="commands">
            <Head title="Commands - Agent Board" />
            <div className="workspace-scroll">
                <div className="workspace-page">
                    <PageHeading
                        title="Commands"
                        description={
                            <>
                                Start a message with <code>/command</code> to run a workflow in that thread.
                            </>
                        }
                    >
                        <button className="btn btn-primary" onClick={() => setOpen(true)}>
                            <Icon name="plus" />
                            New command
                        </button>
                    </PageHeading>
                    <div className="section-bar">
                        <div className="segments" role="group" aria-label="Command view">
                            <button aria-pressed={!history} onClick={() => setHistory(false)}>
                                Commands ({commands.length})
                            </button>
                            <button aria-pressed={history} onClick={() => setHistory(true)}>
                                Recent runs ({runs.length})
                            </button>
                        </div>
                        {!history && <FilterInput label="Filter commands" query={query} onChange={setQuery} />}
                    </div>
                    {history ? (
                        <section className="records" aria-label="Recent runs">
                            {!runs.length && (
                                <EmptyState icon="command" title="No runs yet">
                                    <p>Use an enabled command in a thread to see the result here.</p>
                                </EmptyState>
                            )}
                            {runs.map((run) => (
                                <article key={run.id} className="record flex-wrap">
                                    <div className="min-w-0 flex-[1_1_16rem]">
                                        <h2>
                                            <code className="mr-2 font-semibold text-studio-accent">
                                                /{run.command?.name ?? run.command_id}
                                            </code>
                                            <Link
                                                className="font-semibold hover:underline"
                                                href={`/threads/${run.thread_id}`}
                                            >
                                                {run.thread?.title ?? `Thread #${run.thread_id}`}
                                            </Link>
                                        </h2>
                                        <p className="muted mt-1">
                                            Run by @{run.triggered_by?.handle ?? 'unknown'}　
                                            <time dateTime={run.created_at}>
                                                {formatMessageTimestamp(run.created_at)}
                                            </time>
                                        </p>
                                        {run.error_message && <p className="mt-2 text-rose-800">{run.error_message}</p>}
                                    </div>
                                    <span
                                        className={`font-semibold capitalize ${run.status === 'failed' ? 'text-rose-800' : run.status === 'succeeded' ? 'text-studio-emerald' : 'text-amber-900'}`}
                                    >
                                        {run.status}
                                    </span>
                                </article>
                            ))}
                        </section>
                    ) : shown.length ? (
                        <ul className="records" aria-label="Commands">
                            {shown.map((cmd) => (
                                <CommandRow key={cmd.id} command={cmd} />
                            ))}
                        </ul>
                    ) : (
                        <EmptyState icon="command" title={query ? 'No matching commands' : 'No commands yet'}>
                            {query ? (
                                <button className="btn" onClick={() => setQuery('')}>
                                    Clear filter
                                </button>
                            ) : (
                                <p>Create a command to automate a repeated task.</p>
                            )}
                        </EmptyState>
                    )}
                    <Dialog title="New command" open={open} onClose={close} wide>
                        <form onSubmit={submit} className="form-stack">
                            <div className="form-grid">
                                <label className="field">
                                    Command name
                                    <input
                                        id="command-name"
                                        required
                                        data-initial-focus
                                        maxLength={40}
                                        placeholder="qa-audit"
                                        value={form.data.name}
                                        onChange={(e) => form.setData('name', e.target.value)}
                                    />
                                </label>
                                <label className="field">
                                    Handler type
                                    <select
                                        id="command-handler-type"
                                        value={form.data.handler_type}
                                        onChange={(e) => {
                                            form.clearErrors();
                                            form.setData('handler_type', e.target.value);
                                        }}
                                    >
                                        {Object.entries(handlers).map(([key, label]) => (
                                            <option value={key} key={key}>
                                                {label}
                                            </option>
                                        ))}
                                    </select>
                                </label>
                            </div>
                            {form.data.handler_type === 'webhook' ? (
                                <div className="form-grid">
                                    <label className="field">
                                        Webhook URL
                                        <input
                                            type="url"
                                            required
                                            id="command-webhook-url"
                                            placeholder="https://…"
                                            value={form.data.webhook_url}
                                            onChange={(e) => form.setData('webhook_url', e.target.value)}
                                        />
                                    </label>
                                    <label className="field">
                                        Signing secret (optional)
                                        <input
                                            type="password"
                                            autoComplete="new-password"
                                            value={form.data.webhook_secret}
                                            onChange={(e) => form.setData('webhook_secret', e.target.value)}
                                        />
                                    </label>
                                </div>
                            ) : form.data.handler_type === 'github_dispatch' ? (
                                <div className="form-grid">
                                    <label className="field">
                                        GitHub workflow filename
                                        <input
                                            required
                                            id="command-github-workflow"
                                            placeholder="tests.yml"
                                            value={form.data.github_workflow}
                                            onChange={(e) => form.setData('github_workflow', e.target.value)}
                                        />
                                    </label>
                                    <label className="field">
                                        Repository override (optional)
                                        <input
                                            placeholder="owner/repo"
                                            value={form.data.github_repo}
                                            onChange={(e) => form.setData('github_repo', e.target.value)}
                                        />
                                    </label>
                                </div>
                            ) : (
                                <label className="field">
                                    Target agent or teammate (optional)
                                    <select
                                        id="command-target-identity"
                                        value={form.data.target_identity_id}
                                        onChange={(e) => form.setData('target_identity_id', e.target.value)}
                                    >
                                        <option value="">No fixed target</option>
                                        {sidebar.identities.map((id) => (
                                            <option key={id.id} value={id.id}>
                                                @{id.handle} ({id.vendor})
                                            </option>
                                        ))}
                                    </select>
                                </label>
                            )}
                            <label className="field">
                                Description
                                <input
                                    id="command-description"
                                    placeholder="What does this command do?"
                                    value={form.data.description}
                                    onChange={(e) => form.setData('description', e.target.value)}
                                />
                            </label>
                            <label className="field">
                                Prompt template
                                <textarea
                                    id="command-prompt-template"
                                    rows={3}
                                    value={form.data.prompt_template}
                                    onChange={(e) => form.setData('prompt_template', e.target.value)}
                                />
                                <small>
                                    Use {'{{args}}, {{thread_title}}, {{github_url}} or {{triggered_by}}'} to include
                                    thread context.
                                </small>
                            </label>
                            <FormErrors errors={form.errors} />
                            <div className="form-actions">
                                <button type="button" className="btn" onClick={close}>
                                    Cancel
                                </button>
                                <button className="btn btn-primary" disabled={form.processing}>
                                    {form.processing ? 'Registering…' : 'Register command'}
                                </button>
                            </div>
                        </form>
                    </Dialog>
                </div>
            </div>
        </BoardLayout>
    );
}
