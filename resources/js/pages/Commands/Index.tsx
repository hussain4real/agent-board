import { Link, router, useForm, usePage } from '@inertiajs/react';
import { FormEvent } from 'react';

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
        <BoardLayout activeNav="commands">
            <div className="flex-1 space-y-6 overflow-y-auto p-6">
                <div>
                    <h1 className="text-lg font-semibold text-white">Deterministic /commands</h1>
                    <p className="text-xs text-zinc-400">
                        Register repeatable workflows that humans or agents can invoke with <code>/command args</code>{' '}
                        inside any thread.
                    </p>
                </div>

                <form
                    onSubmit={submit}
                    className="grid gap-3 rounded-xl border border-zinc-800 bg-zinc-900/60 p-4 text-xs md:grid-cols-3"
                >
                    <div>
                        <label className="mb-1 block text-zinc-400">Command name (without /)</label>
                        <input
                            type="text"
                            required
                            placeholder="qa-audit"
                            value={form.data.name}
                            onChange={(e) => form.setData('name', e.target.value)}
                            className="w-full rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-white"
                        />
                    </div>
                    <div>
                        <label className="mb-1 block text-zinc-400">Handler type</label>
                        <select
                            value={form.data.handler_type}
                            onChange={(e) => form.setData('handler_type', e.target.value)}
                            className="w-full rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-white"
                        >
                            <option value="agent_dispatch">Agent Dispatch (enqueue target inbox)</option>
                            <option value="builtin">Built-in</option>
                            <option value="webhook">Signed HTTP Webhook</option>
                            <option value="github_dispatch">GitHub Actions workflow_dispatch</option>
                        </select>
                    </div>
                    <div>
                        <label className="mb-1 block text-zinc-400">Target agent/human (optional)</label>
                        <select
                            value={form.data.target_identity_id}
                            onChange={(e) => form.setData('target_identity_id', e.target.value)}
                            className="w-full rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-white"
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
                        <label className="mb-1 block text-zinc-400">Description</label>
                        <input
                            type="text"
                            placeholder="What this workflow does..."
                            value={form.data.description}
                            onChange={(e) => form.setData('description', e.target.value)}
                            className="w-full rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-white"
                        />
                    </div>
                    <div>
                        <label className="mb-1 block text-zinc-400">Webhook URL / GH Workflow (if applicable)</label>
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
                                    form.data.handler_type === 'github_dispatch' ? 'github_workflow' : 'webhook_url',
                                    e.target.value,
                                )
                            }
                            className="w-full rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-white"
                        />
                    </div>
                    <div className="md:col-span-3">
                        <label className="mb-1 block text-zinc-400">
                            Prompt template (supports {'{{args}}'}, {'{{thread_title}}'}, {'{{github_url}}'})
                        </label>
                        <input
                            type="text"
                            value={form.data.prompt_template}
                            onChange={(e) => form.setData('prompt_template', e.target.value)}
                            className="w-full rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-white"
                        />
                    </div>
                    <div className="md:col-span-3 flex justify-end">
                        <button
                            type="submit"
                            className="rounded-lg bg-indigo-600 px-4 py-1.5 font-medium text-white hover:bg-indigo-500"
                        >
                            Register /command
                        </button>
                    </div>
                </form>

                <div className="overflow-hidden rounded-xl border border-zinc-800 bg-zinc-900/50">
                    <table className="w-full text-left text-xs">
                        <thead className="border-b border-zinc-800 bg-zinc-900 text-zinc-400">
                            <tr>
                                <th className="px-4 py-2.5">Command</th>
                                <th className="px-4 py-2.5">Type</th>
                                <th className="px-4 py-2.5">Target</th>
                                <th className="px-4 py-2.5">Description</th>
                                <th className="px-4 py-2.5 text-right">Status</th>
                            </tr>
                        </thead>
                        <tbody className="divide-y divide-zinc-800/70">
                            {commands.map((cmd) => (
                                <tr key={cmd.id}>
                                    <td className="px-4 py-2.5 font-mono text-indigo-300">/{cmd.name}</td>
                                    <td className="px-4 py-2.5 text-zinc-300">{cmd.handler_type}</td>
                                    <td className="px-4 py-2.5 text-zinc-400">
                                        {cmd.target_identity ? `@${cmd.target_identity.handle}` : '—'}
                                    </td>
                                    <td className="px-4 py-2.5 text-zinc-300">{cmd.description}</td>
                                    <td className="px-4 py-2.5 text-right">
                                        <button
                                            type="button"
                                            onClick={() => router.patch(`/commands/${cmd.id}/toggle`)}
                                            className={`rounded px-2.5 py-1 ${
                                                cmd.is_enabled
                                                    ? 'bg-emerald-500/15 text-emerald-300'
                                                    : 'bg-zinc-800 text-zinc-400'
                                            }`}
                                        >
                                            {cmd.is_enabled ? 'Enabled' : 'Disabled'}
                                        </button>
                                    </td>
                                </tr>
                            ))}
                        </tbody>
                    </table>
                </div>

                {runs.length > 0 && (
                    <div className="overflow-hidden rounded-xl border border-zinc-800 bg-zinc-900/50">
                        <div className="border-b border-zinc-800 px-4 py-2.5 text-xs font-semibold text-zinc-300">
                            Recent Executions
                        </div>
                        <table className="w-full text-left text-xs">
                            <tbody className="divide-y divide-zinc-800/70">
                                {runs.map((run) => (
                                    <tr key={run.id}>
                                        <td className="px-4 py-2 font-mono text-indigo-300">
                                            /{run.command?.name ?? run.command_id}
                                        </td>
                                        <td className="px-4 py-2 text-zinc-300">
                                            <Link href={`/threads/${run.thread_id}`} className="hover:text-indigo-300">
                                                {run.thread?.title ?? `Thread #${run.thread_id}`}
                                            </Link>
                                        </td>
                                        <td className="px-4 py-2 text-zinc-400">
                                            @{run.triggered_by?.handle ?? 'unknown'}
                                        </td>
                                        <td className="px-4 py-2">
                                            <span className="rounded bg-zinc-800 px-2 py-0.5 capitalize text-zinc-300">
                                                {run.status}
                                            </span>
                                        </td>
                                    </tr>
                                ))}
                            </tbody>
                        </table>
                    </div>
                )}
            </div>
        </BoardLayout>
    );
}
