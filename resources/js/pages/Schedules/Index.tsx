import { Head, Link, router, useForm, usePage } from '@inertiajs/react';
import { FormEvent, useState } from 'react';

import { TableScroll } from '../../components/TableScroll';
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
    const pageErrors = (page.props.errors ?? {}) as Record<string, string>;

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
        form.transform((data) => ({
            ...data,
            channel_id: Number(data.channel_id),
            target_identity_id: data.target_identity_id ? Number(data.target_identity_id) : null,
        }));
        form.post('/schedules', {
            onSuccess: () => form.reset('name', 'cron_expr', 'message_template'),
        });
    }

    const nameError = form.errors.name || pageErrors.name;
    const cronError = form.errors.cron_expr || (editingId === null ? pageErrors.cron_expr : undefined);
    const timezoneError = form.errors.timezone || (editingId === null ? pageErrors.timezone : undefined);
    const messageTemplateError = form.errors.message_template || pageErrors.message_template;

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
        <>
            <Head title="Schedules - Agent Board" />
            <BoardLayout activeNav="schedules">
                <div className="flex-1 space-y-6 overflow-y-auto p-4 sm:p-6">
                    <div>
                        <h1 className="text-lg font-semibold tracking-tight text-studio-ink">
                            Scheduled messages (Cron)
                        </h1>
                        <p className="mt-0.5 text-xs text-studio-ink-muted">
                            Trigger repeating messages to an agent or channel on a 5-field cron schedule in your
                            selected timezone.
                        </p>
                    </div>

                    <form
                        onSubmit={submit}
                        className="grid grid-cols-1 gap-3.5 rounded-lg border border-studio-border bg-studio-surface p-4 text-xs md:grid-cols-4"
                    >
                        <div>
                            <label htmlFor="schedule-name" className="mb-1 block font-medium text-studio-ink-muted">
                                Schedule name
                                <span aria-hidden="true" className="text-rose-700">
                                    {' '}
                                    *
                                </span>
                            </label>
                            <input
                                id="schedule-name"
                                type="text"
                                required
                                placeholder="Morning triage"
                                value={form.data.name}
                                onChange={(e) => form.setData('name', e.target.value)}
                                className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 text-studio-ink focus:border-studio-accent focus:bg-studio-surface sm:py-1.5"
                            />
                            {nameError && <p className="mt-1 text-rose-700">{nameError}</p>}
                        </div>
                        <div>
                            <label htmlFor="schedule-cron" className="mb-1 block font-medium text-studio-ink-muted">
                                Cron (5-field)
                                <span aria-hidden="true" className="text-rose-700">
                                    {' '}
                                    *
                                </span>
                            </label>
                            <input
                                id="schedule-cron"
                                type="text"
                                required
                                value={form.data.cron_expr}
                                onChange={(e) => form.setData('cron_expr', e.target.value)}
                                className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 font-mono text-studio-ink focus:border-studio-accent focus:bg-studio-surface sm:py-1.5"
                            />
                            {cronError && <p className="mt-1 text-rose-700">{cronError}</p>}
                        </div>
                        <div>
                            <label htmlFor="schedule-timezone" className="mb-1 block font-medium text-studio-ink-muted">
                                Timezone
                            </label>
                            <select
                                id="schedule-timezone"
                                value={form.data.timezone}
                                onChange={(e) => form.setData('timezone', e.target.value)}
                                className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 text-studio-ink focus:border-studio-accent focus:bg-studio-surface sm:py-1.5"
                            >
                                {timezoneOptions.map((tz) => (
                                    <option key={tz} value={tz}>
                                        {tz}
                                    </option>
                                ))}
                            </select>
                            {timezoneError && <p className="mt-1 text-rose-700">{timezoneError}</p>}
                        </div>
                        <div>
                            <label htmlFor="schedule-channel" className="mb-1 block font-medium text-studio-ink-muted">
                                Channel
                            </label>
                            <select
                                id="schedule-channel"
                                value={form.data.channel_id}
                                onChange={(e) => form.setData('channel_id', Number(e.target.value))}
                                className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 text-studio-ink focus:border-studio-accent focus:bg-studio-surface sm:py-1.5"
                            >
                                {sidebar.channels.map((ch) => (
                                    <option key={ch.id} value={ch.id}>
                                        #{ch.slug}
                                    </option>
                                ))}
                            </select>
                        </div>
                        <div>
                            <label htmlFor="schedule-target" className="mb-1 block font-medium text-studio-ink-muted">
                                Target agent / human
                            </label>
                            <select
                                id="schedule-target"
                                value={form.data.target_identity_id}
                                onChange={(e) => form.setData('target_identity_id', e.target.value)}
                                className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 text-studio-ink focus:border-studio-accent focus:bg-studio-surface sm:py-1.5"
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
                            <label htmlFor="schedule-message" className="mb-1 block font-medium text-studio-ink-muted">
                                Message template
                                <span aria-hidden="true" className="text-rose-700">
                                    {' '}
                                    *
                                </span>
                            </label>
                            <input
                                id="schedule-message"
                                type="text"
                                required
                                value={form.data.message_template}
                                onChange={(e) => form.setData('message_template', e.target.value)}
                                className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 text-studio-ink focus:border-studio-accent focus:bg-studio-surface sm:py-1.5"
                            />
                            {messageTemplateError && <p className="mt-1 text-rose-700">{messageTemplateError}</p>}
                        </div>
                        <div className="md:col-span-4 flex justify-end">
                            <button
                                type="submit"
                                disabled={form.processing}
                                className="rounded-md bg-studio-accent px-4 py-2 font-semibold text-[#FAFAF8] transition-colors duration-150 hover:bg-studio-accent-hover disabled:opacity-50 sm:py-1.5"
                            >
                                Create schedule
                            </button>
                        </div>
                    </form>

                    <TableScroll label="Schedules">
                        <table className="w-full min-w-[40rem] text-left text-xs">
                            <thead className="border-b border-studio-border bg-studio-subtle text-studio-ink-muted">
                                <tr>
                                    <th className="px-4 py-2.5 font-semibold">Name</th>
                                    <th className="px-4 py-2.5 font-semibold">Cron &amp; timezone</th>
                                    <th className="px-4 py-2.5 font-semibold">Target</th>
                                    <th className="px-4 py-2.5 font-semibold">Next run</th>
                                    <th className="px-4 py-2.5 text-right font-semibold">Actions</th>
                                </tr>
                            </thead>
                            <tbody className="divide-y divide-studio-border">
                                {schedules.length === 0 ? (
                                    <tr>
                                        <td colSpan={5} className="px-4 py-8 text-center text-studio-ink-subtle">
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
                                            <tr
                                                key={s.id}
                                                className="transition-colors duration-150 hover:bg-studio-bg"
                                            >
                                                <td className="px-4 py-3">
                                                    <div className="font-semibold text-studio-ink">{s.name}</div>
                                                    <div className="text-studio-ink-muted">
                                                        #{s.channel?.slug ?? s.channel_id}
                                                    </div>
                                                    {s.thread_id && (
                                                        <Link
                                                            href={`/threads/${s.thread_id}`}
                                                            className="text-[11px] font-medium text-studio-accent hover:underline"
                                                        >
                                                            View thread
                                                        </Link>
                                                    )}
                                                </td>
                                                <td className="px-4 py-3">
                                                    {isEditing ? (
                                                        <div className="space-y-1">
                                                            <div className="flex flex-wrap items-center gap-2">
                                                                <input
                                                                    type="text"
                                                                    aria-label="Edit cron expression"
                                                                    value={editCron}
                                                                    onChange={(e) => setEditCron(e.target.value)}
                                                                    className="w-28 rounded border border-studio-border-strong bg-studio-bg px-2 py-2 font-mono text-[11px] text-studio-ink focus:border-studio-accent sm:py-1.5"
                                                                />
                                                                <select
                                                                    aria-label="Edit timezone"
                                                                    value={editTimezone}
                                                                    onChange={(e) => setEditTimezone(e.target.value)}
                                                                    className="rounded border border-studio-border-strong bg-studio-bg px-2 py-2 text-[11px] text-studio-ink focus:border-studio-accent sm:py-1.5"
                                                                >
                                                                    {rowTimezoneOptions.map((tz) => (
                                                                        <option key={tz} value={tz}>
                                                                            {tz}
                                                                        </option>
                                                                    ))}
                                                                </select>
                                                            </div>
                                                            {pageErrors.cron_expr && (
                                                                <p className="text-rose-700">{pageErrors.cron_expr}</p>
                                                            )}
                                                            {pageErrors.timezone && (
                                                                <p className="text-rose-700">{pageErrors.timezone}</p>
                                                            )}
                                                        </div>
                                                    ) : (
                                                        <div>
                                                            <div className="font-mono font-medium text-studio-ink tabular-nums">
                                                                {s.cron_expr}
                                                            </div>
                                                            <div className="text-[11px] text-studio-ink-subtle">
                                                                {s.timezone || 'UTC'}
                                                            </div>
                                                        </div>
                                                    )}
                                                </td>
                                                <td className="px-4 py-3 font-mono font-medium text-studio-accent">
                                                    {s.target ? `@${s.target.handle}` : '-'}
                                                </td>
                                                <td className="px-4 py-3 text-studio-ink-muted tabular-nums">
                                                    {s.next_run_at ? new Date(s.next_run_at).toLocaleString() : '-'}
                                                </td>
                                                <td className="space-x-2 px-4 py-3 text-right">
                                                    {isEditing ? (
                                                        <>
                                                            <button
                                                                type="button"
                                                                onClick={() => saveEdit(s.id)}
                                                                className="rounded bg-studio-accent px-2.5 py-2 font-medium text-[#FAFAF8] transition-colors duration-150 hover:bg-studio-accent-hover sm:py-1.5"
                                                            >
                                                                Save
                                                            </button>
                                                            <button
                                                                type="button"
                                                                onClick={() => setEditingId(null)}
                                                                className="rounded border border-studio-border px-2.5 py-2 text-studio-ink-muted transition-colors duration-150 hover:text-studio-ink sm:py-1.5"
                                                            >
                                                                Cancel
                                                            </button>
                                                        </>
                                                    ) : (
                                                        <>
                                                            <button
                                                                type="button"
                                                                onClick={() => startEdit(s)}
                                                                className="rounded border border-studio-border bg-studio-bg px-2.5 py-2 text-studio-ink transition-colors duration-150 hover:border-studio-border-strong sm:py-1.5"
                                                            >
                                                                Edit
                                                            </button>
                                                            <button
                                                                type="button"
                                                                onClick={() =>
                                                                    router.post(`/schedules/${s.id}/trigger`)
                                                                }
                                                                className="rounded border border-blue-200 bg-blue-50 px-2.5 py-2 font-medium text-studio-accent transition-colors duration-150 hover:bg-blue-100 sm:py-1.5"
                                                            >
                                                                Trigger now
                                                            </button>
                                                            <button
                                                                type="button"
                                                                onClick={() =>
                                                                    router.patch(`/schedules/${s.id}/toggle`)
                                                                }
                                                                className={`rounded border px-2.5 py-2 font-medium transition-colors duration-150 sm:py-1.5 ${
                                                                    s.is_enabled
                                                                        ? 'border-emerald-200 bg-emerald-50 text-emerald-800 hover:bg-emerald-100'
                                                                        : 'border-studio-border bg-studio-subtle text-studio-ink-muted'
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
                    </TableScroll>
                </div>
            </BoardLayout>
        </>
    );
}
