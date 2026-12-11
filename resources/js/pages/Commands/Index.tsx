import { Head, Link, router, useForm, usePage } from '@inertiajs/react';
import { FormEvent } from 'react';

import { TableScroll } from '../../components/TableScroll';
import BoardLayout from '../../layouts/BoardLayout';
import type { Command, CommandRun, SharedPageProps } from '../../types/board';

interface Props {
    commands: Command[];
    runs: CommandRun[];
}

export default function CommandsIndex({ commands, runs }: Props) {
    const page = usePage<SharedPageProps>();
    const { sidebar } = page.props;
    const pageErrors = (page.props.errors ?? {}) as Record<string, string>;

    const form = useForm({
        name: '',
        description: '',
        handler_type: 'agent_dispatch',
        target_identity_id: '',
        webhook_url: '',
        github_repo: '',
        github_workflow: '',
        prompt_template: '{{args}}',
    });

    function submit(e: FormEvent) {
        e.preventDefault();
        form.transform((data) => ({
            ...data,
            target_identity_id: data.target_identity_id ? Number(data.target_identity_id) : null,
        }));
        form.post('/commands', {
            onSuccess: () => form.reset('name', 'description', 'webhook_url', 'github_workflow'),
        });
    }

    const nameError = form.errors.name || pageErrors.name;
    const handlerTypeError = form.errors.handler_type || pageErrors.handler_type;
    const targetIdentityError = form.errors.target_identity_id || pageErrors.target_identity_id;
    const webhookUrlError = form.errors.webhook_url || pageErrors.webhook_url;
    const githubWorkflowError = form.errors.github_workflow || pageErrors.github_workflow;
    const promptTemplateError = form.errors.prompt_template || pageErrors.prompt_template;

    return (
        <>
            <Head title="Commands - Agent Board" />
            <BoardLayout activeNav="commands">
                <div className="flex-1 space-y-6 overflow-y-auto p-4 sm:p-6">
                    <div>
                        <h1 className="text-lg font-semibold tracking-tight text-studio-ink">
                            Deterministic /commands
                        </h1>
                        <p className="mt-0.5 text-xs text-studio-ink-muted">
                            Register repeatable workflows that humans or agents can invoke with{' '}
                            <code className="rounded bg-studio-subtle px-1 py-0.5 font-mono text-studio-ink">
                                /command args
                            </code>{' '}
                            inside any thread.
                        </p>
                    </div>

                    <form
                        onSubmit={submit}
                        className="grid grid-cols-1 gap-3.5 rounded-lg border border-studio-border bg-studio-surface p-4 text-xs md:grid-cols-3"
                    >
                        <div>
                            <label htmlFor="command-name" className="mb-1 block font-medium text-studio-ink-muted">
                                Command name (without /)
                                <span aria-hidden="true" className="text-rose-700">
                                    {' '}
                                    *
                                </span>
                            </label>
                            <input
                                id="command-name"
                                type="text"
                                required
                                placeholder="qa-audit"
                                value={form.data.name}
                                onChange={(e) => form.setData('name', e.target.value)}
                                className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 font-mono text-studio-ink focus:border-studio-accent focus:bg-studio-surface sm:py-1.5"
                            />
                            {nameError && <p className="mt-1 text-rose-700">{nameError}</p>}
                        </div>
                        <div>
                            <label
                                htmlFor="command-handler-type"
                                className="mb-1 block font-medium text-studio-ink-muted"
                            >
                                Handler type
                            </label>
                            <select
                                id="command-handler-type"
                                value={form.data.handler_type}
                                onChange={(e) => form.setData('handler_type', e.target.value)}
                                className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 text-studio-ink focus:border-studio-accent focus:bg-studio-surface sm:py-1.5"
                            >
                                <option value="agent_dispatch">Agent Dispatch (enqueue target inbox)</option>
                                <option value="builtin">Built-in</option>
                                <option value="webhook">Signed HTTP Webhook</option>
                                <option value="github_dispatch">GitHub Actions workflow_dispatch</option>
                            </select>
                            {handlerTypeError && <p className="mt-1 text-rose-700">{handlerTypeError}</p>}
                        </div>
                        {(form.data.handler_type === 'agent_dispatch' || form.data.handler_type === 'builtin') && (
                            <div>
                                <label
                                    htmlFor="command-target-identity"
                                    className="mb-1 block font-medium text-studio-ink-muted"
                                >
                                    Target agent / human (optional)
                                </label>
                                <select
                                    id="command-target-identity"
                                    value={form.data.target_identity_id}
                                    onChange={(e) => form.setData('target_identity_id', e.target.value)}
                                    className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 text-studio-ink focus:border-studio-accent focus:bg-studio-surface sm:py-1.5"
                                >
                                    <option value="">None</option>
                                    {sidebar.identities.map((id) => (
                                        <option key={id.id} value={id.id}>
                                            @{id.handle} ({id.vendor})
                                        </option>
                                    ))}
                                </select>
                                {targetIdentityError && <p className="mt-1 text-rose-700">{targetIdentityError}</p>}
                            </div>
                        )}
                        {form.data.handler_type === 'webhook' && (
                            <div>
                                <label
                                    htmlFor="command-webhook-url"
                                    className="mb-1 block font-medium text-studio-ink-muted"
                                >
                                    Webhook URL
                                    <span aria-hidden="true" className="text-rose-700">
                                        {' '}
                                        *
                                    </span>
                                </label>
                                <input
                                    id="command-webhook-url"
                                    type="url"
                                    required
                                    placeholder="https://..."
                                    value={form.data.webhook_url}
                                    onChange={(e) => form.setData('webhook_url', e.target.value)}
                                    className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 font-mono text-studio-ink focus:border-studio-accent focus:bg-studio-surface sm:py-1.5"
                                />
                                {webhookUrlError && <p className="mt-1 text-rose-700">{webhookUrlError}</p>}
                            </div>
                        )}
                        {form.data.handler_type === 'github_dispatch' && (
                            <div>
                                <label
                                    htmlFor="command-github-workflow"
                                    className="mb-1 block font-medium text-studio-ink-muted"
                                >
                                    GitHub workflow filename
                                    <span aria-hidden="true" className="text-rose-700">
                                        {' '}
                                        *
                                    </span>
                                </label>
                                <input
                                    id="command-github-workflow"
                                    type="text"
                                    required
                                    placeholder="tests.yml"
                                    value={form.data.github_workflow}
                                    onChange={(e) => form.setData('github_workflow', e.target.value)}
                                    className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 font-mono text-studio-ink focus:border-studio-accent focus:bg-studio-surface sm:py-1.5"
                                />
                                {githubWorkflowError && <p className="mt-1 text-rose-700">{githubWorkflowError}</p>}
                            </div>
                        )}
                        <div className="md:col-span-3">
                            <label
                                htmlFor="command-description"
                                className="mb-1 block font-medium text-studio-ink-muted"
                            >
                                Description
                            </label>
                            <input
                                id="command-description"
                                type="text"
                                placeholder="What this workflow does..."
                                value={form.data.description}
                                onChange={(e) => form.setData('description', e.target.value)}
                                className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 text-studio-ink focus:border-studio-accent focus:bg-studio-surface sm:py-1.5"
                            />
                        </div>
                        <div className="md:col-span-3">
                            <label
                                htmlFor="command-prompt-template"
                                className="mb-1 block font-medium text-studio-ink-muted"
                            >
                                Prompt template (supports {'{{args}}'}, {'{{thread_title}}'}, {'{{github_url}}'})
                            </label>
                            <input
                                id="command-prompt-template"
                                type="text"
                                value={form.data.prompt_template}
                                onChange={(e) => form.setData('prompt_template', e.target.value)}
                                className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 font-mono text-studio-ink focus:border-studio-accent focus:bg-studio-surface sm:py-1.5"
                            />
                            {promptTemplateError && <p className="mt-1 text-rose-700">{promptTemplateError}</p>}
                        </div>
                        <div className="md:col-span-3 flex justify-end">
                            <button
                                type="submit"
                                disabled={form.processing}
                                className="rounded-md bg-studio-accent px-4 py-2 font-semibold text-[#FAFAF8] transition-colors duration-150 hover:bg-studio-accent-hover disabled:opacity-50 sm:py-1.5"
                            >
                                Register /command
                            </button>
                        </div>
                    </form>

                    <TableScroll label="Commands">
                        <table className="w-full min-w-[40rem] text-left text-xs">
                            <thead className="border-b border-studio-border bg-studio-subtle text-studio-ink-muted">
                                <tr>
                                    <th className="px-4 py-2.5 font-semibold">Command</th>
                                    <th className="px-4 py-2.5 font-semibold">Type</th>
                                    <th className="px-4 py-2.5 font-semibold">Target</th>
                                    <th className="px-4 py-2.5 font-semibold">Description</th>
                                    <th className="px-4 py-2.5 text-right font-semibold">Status</th>
                                </tr>
                            </thead>
                            <tbody className="divide-y divide-studio-border">
                                {commands.map((cmd) => (
                                    <tr key={cmd.id} className="transition-colors duration-150 hover:bg-studio-bg">
                                        <td className="px-4 py-3 font-mono font-semibold text-studio-accent">
                                            /{cmd.name}
                                        </td>
                                        <td className="px-4 py-3 text-studio-ink">{cmd.handler_type}</td>
                                        <td className="px-4 py-3 font-mono text-studio-ink-muted">
                                            {cmd.target_identity ? `@${cmd.target_identity.handle}` : '-'}
                                        </td>
                                        <td className="px-4 py-3 text-studio-ink-muted">{cmd.description}</td>
                                        <td className="px-4 py-3 text-right">
                                            <button
                                                type="button"
                                                onClick={() => router.patch(`/commands/${cmd.id}/toggle`)}
                                                className={`rounded border px-2.5 py-2 font-medium transition-colors duration-150 sm:py-1.5 ${
                                                    cmd.is_enabled
                                                        ? 'border-emerald-200 bg-emerald-50 text-emerald-800 hover:bg-emerald-100'
                                                        : 'border-studio-border bg-studio-subtle text-studio-ink-muted hover:text-studio-ink'
                                                }`}
                                            >
                                                {cmd.is_enabled ? 'Enabled' : 'Disabled'}
                                            </button>
                                        </td>
                                    </tr>
                                ))}
                            </tbody>
                        </table>
                    </TableScroll>

                    {runs.length > 0 && (
                        <div className="overflow-hidden rounded-lg border border-studio-border bg-studio-surface">
                            <div className="border-b border-studio-border bg-studio-subtle px-4 py-2.5 text-xs font-semibold text-studio-ink-muted">
                                Recent executions
                            </div>
                            <div
                                role="region"
                                aria-label="Recent executions"
                                tabIndex={0}
                                className="overflow-x-auto focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-studio-accent"
                            >
                                <table className="w-full min-w-[32rem] text-left text-xs">
                                    <tbody className="divide-y divide-studio-border">
                                        {runs.map((run) => (
                                            <tr
                                                key={run.id}
                                                className="transition-colors duration-150 hover:bg-studio-bg"
                                            >
                                                <td className="px-4 py-2.5 font-mono font-medium text-studio-accent">
                                                    /{run.command?.name ?? run.command_id}
                                                </td>
                                                <td className="px-4 py-2.5 text-studio-ink">
                                                    <Link
                                                        href={`/threads/${run.thread_id}`}
                                                        className="font-medium transition-colors duration-150 hover:text-studio-accent"
                                                    >
                                                        {run.thread?.title ?? `Thread #${run.thread_id}`}
                                                    </Link>
                                                </td>
                                                <td className="px-4 py-2.5 font-mono text-studio-ink-muted">
                                                    @{run.triggered_by?.handle ?? 'unknown'}
                                                </td>
                                                <td className="px-4 py-2.5">
                                                    <span className="rounded border border-studio-border bg-studio-subtle px-2 py-0.5 font-medium capitalize text-studio-ink-muted">
                                                        {run.status}
                                                    </span>
                                                </td>
                                            </tr>
                                        ))}
                                    </tbody>
                                </table>
                            </div>
                        </div>
                    )}
                </div>
            </BoardLayout>
        </>
    );
}
