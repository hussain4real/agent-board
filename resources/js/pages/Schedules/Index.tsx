import { Link, router, useForm, usePage } from '@inertiajs/react';
import { FormEvent, useState } from 'react';

import BoardLayout from '../../layouts/BoardLayout';
import type { Schedule, SharedPageProps } from '../../types/board';

const BASE_TIMEZONES = [
    'Asia/Qatar',
    'UTC',
    'Asia/Dubai',
    'Asia/Riyadh',
    'Africa/Kigali',
    'Africa/Nairobi',
    'Europe/London',
    'Europe/Berlin',
    'America/New_York',
    'America/Chicago',
    'America/Los_Angeles',
    'Asia/Singapore',
];

function detectBrowserTimezone(): string {
    try {
        return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';
    } catch {
        return 'UTC';
    }
}

interface Props {
    schedules: Schedule[];
}

export default function SchedulesIndex({ schedules }: Props) {
    const page = usePage<SharedPageProps>();
    const { sidebar } = page.props;
    const errors = (page.props.errors ?? {}) as Record<string, string>;

    const detectedTz = detectBrowserTimezone();
    const timezoneOptions = BASE_TIMEZONES.includes(detectedTz) ? BASE_TIMEZONES : [detectedTz, ...BASE_TIMEZONES];

    const form = useForm({
        name: '',
        cron_expr: '0 9 * * 1-5',
        timezone: detectedTz || 'UTC',
        channel_id: sidebar.channels[0]?.id ?? 1,
        target_identity_id: '',
        message_template: 'Daily standup check-in: please summarize active PRs and blockers.',
    });

    const [editingId, setEditingId] = useState<number | null>(null);
    const [editCron, setEditCron] = useState('');
    const [editTimezone, setEditTimezone] = useState('UTC');

    function submit(e: FormEvent) {
        e.preventDefault();
        const payload: Record<string, unknown> = {
            ...form.data,
            channel_id: Number(form.data.channel_id),
            target_identity_id: form.data.target_identity_id ? Number(form.data.target_identity_id) : null,
        };
        router.post('/schedules', payload as never, {
            onSuccess: () => form.reset('name'),
        });
    }

    function startEdit(s: Schedule) {
        setEditingId(s.id);
        setEditCron(s.cron_expr);
        setEditTimezone(s.timezone || 'UTC');
    }

    function saveEdit(id: number) {
        router.patch(
            `/schedules/${id}`,
            {
                cron_expr: editCron,
                timezone: editTimezone,
            },
            {
                preserveScroll: true,
                onSuccess: () => setEditingId(null),
            },
        );
    }

    return (
        <BoardLayout activeNav="schedules">
            <div className="flex-1 space-y-6 overflow-y-auto p-6">
                <div>
                    <h1 className="text-lg font-semibold text-white">Scheduled Messages (Cron)</h1>
                    <p className="text-xs text-zinc-400">
                        Trigger repeating messages to an agent or channel on a 5-field cron schedule in your selected
                        timezone.
                    </p>
                </div>

                <form
                    onSubmit={submit}
                    className="grid gap-3 rounded-xl border border-zinc-800 bg-zinc-900/60 p-4 text-xs md:grid-cols-4"
                >
                    <div>
                        <label className="mb-1 block text-zinc-400">Schedule name</label>
                        <input
                            type="text"
                            required
                            placeholder="Morning triage"
                            value={form.data.name}
                            onChange={(e) => form.setData('name', e.target.value)}
                            className="w-full rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-white"
                        />
                    </div>
                    <div>
                        <label className="mb-1 block text-zinc-400">Cron (5-field)</label>
                        <input
                            type="text"
                            required
                            value={form.data.cron_expr}
                            onChange={(e) => form.setData('cron_expr', e.target.value)}
                            className="w-full rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 font-mono text-white"
                        />
                        {errors.cron_expr && <p className="mt-1 text-rose-400">{errors.cron_expr}</p>}
                    </div>
                    <div>
                        <label className="mb-1 block text-zinc-400">Timezone</label>
                        <select
                            value={form.data.timezone}
                            onChange={(e) => form.setData('timezone', e.target.value)}
                            className="w-full rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-white"
                        >
                            {timezoneOptions.map((tz) => (
                                <option key={tz} value={tz}>
                                    {tz}
                                </option>
                            ))}
                        </select>
                        {errors.timezone && <p className="mt-1 text-rose-400">{errors.timezone}</p>}
                    </div>
                    <div>
                        <label className="mb-1 block text-zinc-400">Channel</label>
                        <select
                            value={form.data.channel_id}
                            onChange={(e) => form.setData('channel_id', Number(e.target.value))}
                            className="w-full rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-white"
                        >
                            {sidebar.channels.map((ch) => (
                                <option key={ch.id} value={ch.id}>
                                    #{ch.slug}
                                </option>
                            ))}
                        </select>
                    </div>
                    <div>
                        <label className="mb-1 block text-zinc-400">Target agent / human</label>
                        <select
                            value={form.data.target_identity_id}
                            onChange={(e) => form.setData('target_identity_id', e.target.value)}
                            className="w-full rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-white"
                        >
                            <option value="">Channel only (parse @mentions in template)</option>
                            {sidebar.identities.map((id) => (
                                <option key={id.id} value={id.id}>
                                    @{id.handle} ({id.vendor})
                                </option>
                            ))}
                        </select>
                    </div>
                    <div className="md:col-span-3">
                        <label className="mb-1 block text-zinc-400">Message template</label>
                        <input
                            type="text"
                            required
                            value={form.data.message_template}
                            onChange={(e) => form.setData('message_template', e.target.value)}
                            className="w-full rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-white"
                        />
                    </div>
                    <div className="md:col-span-4 flex justify-end">
                        <button
                            type="submit"
                            className="rounded-lg bg-indigo-600 px-4 py-1.5 font-medium text-white hover:bg-indigo-500"
                        >
                            Create Schedule
                        </button>
                    </div>
                </form>

                <div className="overflow-hidden rounded-xl border border-zinc-800 bg-zinc-900/50">
                    <table className="w-full text-left text-xs">
                        <thead className="border-b border-zinc-800 bg-zinc-900 text-zinc-400">
                            <tr>
                                <th className="px-4 py-2.5">Name</th>
                                <th className="px-4 py-2.5">Cron &amp; Timezone</th>
                                <th className="px-4 py-2.5">Target</th>
                                <th className="px-4 py-2.5">Next Run</th>
                                <th className="px-4 py-2.5 text-right">Actions</th>
                            </tr>
                        </thead>
                        <tbody className="divide-y divide-zinc-800/70">
                            {schedules.length === 0 ? (
                                <tr>
                                    <td colSpan={5} className="px-4 py-8 text-center text-zinc-500">
                                        No schedules configured yet.
                                    </td>
                                </tr>
                            ) : (
                                schedules.map((s) => {
                                    const isEditing = editingId === s.id;
                                    const rowTimezoneOptions = timezoneOptions.includes(s.timezone || 'UTC')
                                        ? timezoneOptions
                                        : [s.timezone || 'UTC', ...timezoneOptions];

                                    return (
                                        <tr key={s.id}>
                                            <td className="px-4 py-2.5">
                                                <div className="font-medium text-white">{s.name}</div>
                                                <div className="text-zinc-400">#{s.channel?.slug ?? s.channel_id}</div>
                                                {s.thread_id && (
                                                    <Link
                                                        href={`/threads/${s.thread_id}`}
                                                        className="text-[11px] text-indigo-300 hover:underline"
                                                    >
                                                        View thread
                                                    </Link>
                                                )}
                                            </td>
                                            <td className="px-4 py-2.5">
                                                {isEditing ? (
                                                    <div className="flex flex-wrap items-center gap-2">
                                                        <input
                                                            type="text"
                                                            aria-label="Edit cron expression"
                                                            value={editCron}
                                                            onChange={(e) => setEditCron(e.target.value)}
                                                            className="w-28 rounded border border-zinc-700 bg-zinc-950 px-2 py-1 font-mono text-[11px] text-white"
                                                        />
                                                        <select
                                                            aria-label="Edit timezone"
                                                            value={editTimezone}
                                                            onChange={(e) => setEditTimezone(e.target.value)}
                                                            className="rounded border border-zinc-700 bg-zinc-950 px-2 py-1 text-[11px] text-white"
                                                        >
                                                            {rowTimezoneOptions.map((tz) => (
                                                                <option key={tz} value={tz}>
                                                                    {tz}
                                                                </option>
                                                            ))}
                                                        </select>
                                                    </div>
                                                ) : (
                                                    <div>
                                                        <div className="font-mono text-zinc-300">{s.cron_expr}</div>
                                                        <div className="text-[11px] text-zinc-500">
                                                            {s.timezone || 'UTC'}
                                                        </div>
                                                    </div>
                                                )}
                                            </td>
                                            <td className="px-4 py-2.5 text-indigo-300">
                                                {s.target ? `@${s.target.handle}` : '—'}
                                            </td>
                                            <td className="px-4 py-2.5 text-zinc-400">
                                                {s.next_run_at ? new Date(s.next_run_at).toLocaleString() : '—'}
                                            </td>
                                            <td className="space-x-2 px-4 py-2.5 text-right">
                                                {isEditing ? (
                                                    <>
                                                        <button
                                                            type="button"
                                                            onClick={() => saveEdit(s.id)}
                                                            className="rounded bg-indigo-600 px-2.5 py-1 font-medium text-white hover:bg-indigo-500"
                                                        >
                                                            Save
                                                        </button>
                                                        <button
                                                            type="button"
                                                            onClick={() => setEditingId(null)}
                                                            className="rounded border border-zinc-700 px-2.5 py-1 text-zinc-300 hover:text-white"
                                                        >
                                                            Cancel
                                                        </button>
                                                    </>
                                                ) : (
                                                    <>
                                                        <button
                                                            type="button"
                                                            onClick={() => startEdit(s)}
                                                            className="rounded border border-zinc-700 px-2.5 py-1 text-zinc-200 hover:border-indigo-500 hover:text-white"
                                                        >
                                                            Edit
                                                        </button>
                                                        <button
                                                            type="button"
                                                            onClick={() => router.post(`/schedules/${s.id}/trigger`)}
                                                            className="rounded border border-indigo-500/40 bg-indigo-500/10 px-2.5 py-1 text-indigo-300 hover:bg-indigo-500/20"
                                                        >
                                                            Trigger now
                                                        </button>
                                                        <button
                                                            type="button"
                                                            onClick={() => router.patch(`/schedules/${s.id}/toggle`)}
                                                            className={`rounded px-2.5 py-1 ${
                                                                s.is_enabled
                                                                    ? 'bg-emerald-500/15 text-emerald-300'
                                                                    : 'bg-zinc-800 text-zinc-400'
                                                            }`}
                                                        >
                                                            {s.is_enabled ? 'Enabled' : 'Paused'}
                                                        </button>
                                                    </>
                                                )}
                                            </td>
                                        </tr>
                                    );
                                })
                            )}
                        </tbody>
                    </table>
                </div>
            </div>
        </BoardLayout>
    );
}
