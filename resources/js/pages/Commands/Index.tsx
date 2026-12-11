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
    const { sidebar } = usePage<SharedPageProps>().props;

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
        const payload: Record<string, unknown> = {
            ...form.data,
            target_identity_id: form.data.target_identity_id ? Number(form.data.target_identity_id) : null,
        };
        router.post('/commands', payload as never, {
            onSuccess: () => form.reset('name', 'description', 'webhook_url', 'github_workflow'),
        });
    }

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
                            <label className="mb-1 block font-medium text-studio-ink-muted">
                                Command name (without /)
                            </label>
                            <input
                                type="text"
                                required
                                placeholder="qa-audit"
                                value={form.data.name}
                                onChange={(e) => form.setData('name', e.target.value)}
                                className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-1.5 font-mono text-studio-ink focus:border-studio-accent focus:bg-studio-surface focus:outline-none"
                            />
                        </div>
                        <div>
                            <label className="mb-1 block font-medium text-studio-ink-muted">Handler type</label>
                            <select
                                value={form.data.handler_type}
                                onChange={(e) => form.setData('handler_type', e.target.value)}
                                className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-1.5 text-studio-ink focus:border-studio-accent focus:bg-studio-surface focus:outline-none"
                            >
                                <option value="agent_dispatch">Agent Dispatch (enqueue target inbox)</option>
                                <option value="builtin">Built-in</option>
                                <option value="webhook">Signed HTTP Webhook</option>
                                <option value="github_dispatch">GitHub Actions workflow_dispatch</option>
                            </select>
                        </div>
                        <div>
                            <label className="mb-1 block font-medium text-studio-ink-muted">
                                Target agent / human (optional)
                            </label>
                            <select
                                value={form.data.target_identity_id}
                                onChange={(e) => form.setData('target_identity_id', e.target.value)}
                                className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-1.5 text-studio-ink focus:border-studio-accent focus:bg-studio-surface focus:outline-none"
                            >
                                <option value="">None</option>
                                {sidebar.identities.map((id) => (
                                    <option key={id.id} value={id.id}>
                                        @{id.handle} ({id.vendor})
                                    </option>
                                ))}
                            </select>
                        </div>
                        <div className="md:col-span-2">
                            <label className="mb-1 block font-medium text-studio-ink-muted">Description</label>
                            <input
                                type="text"
                                placeholder="What this workflow does..."
                                value={form.data.description}
                                onChange={(e) => form.setData('description', e.target.value)}
                                className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-1.5 text-studio-ink focus:border-studio-accent focus:bg-studio-surface focus:outline-none"
                            />
                        </div>
                        <div>
                            <label className="mb-1 block font-medium text-studio-ink-muted">
                                Webhook URL / GH workflow
                            </label>
                            <input
                                type="text"
                                placeholder="https://... or tests.yml"
                                value={
                                    form.data.handler_type === 'github_dispatch'
                                        ? form.data.github_workflow
                                        : form.data.webhook_url
                                }
                                onChange={(e) =>
                                    form.setData(
                                        form.data.handler_type === 'github_dispatch'
                                            ? 'github_workflow'
                                            : 'webhook_url',
                                        e.target.value,
                                    )
                                }
                                className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-1.5 font-mono text-studio-ink focus:border-studio-accent focus:bg-studio-surface focus:outline-none"
                            />
                        </div>
                        <div className="md:col-span-3">
                            <label className="mb-1 block font-medium text-studio-ink-muted">
                                Prompt template (supports {'{{args}}'}, {'{{thread_title}}'}, {'{{github_url}}'})
                            </label>
                            <input
                                type="text"
                                value={form.data.prompt_template}
                                onChange={(e) => form.setData('prompt_template', e.target.value)}
                                className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-1.5 font-mono text-studio-ink focus:border-studio-accent focus:bg-studio-surface focus:outline-none"
                            />
                        </div>
                        <div className="md:col-span-3 flex justify-end">
                            <button
                                type="submit"
                                className="rounded-md bg-studio-accent px-4 py-1.5 font-semibold text-[#FAFAF8] transition-colors duration-150 hover:bg-studio-accent-hover"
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
                                                className={`rounded border px-2.5 py-1 font-medium transition-colors duration-150 ${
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
