import { Head, Link, useForm, usePage } from '@inertiajs/react';
import { FormEvent, useState } from 'react';

import { Icon } from '../../components/Icon';
import { Dialog, EmptyState, FormErrors, PageHeading, Toggle } from '../../components/Workspace';
import { formatFullTimestamp } from '../../lib/delivery';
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

function ScheduleEditor({ schedule, onClose }: { schedule?: Schedule; onClose: () => void }) {
    const { sidebar } = usePage<SharedPageProps>().props;
    const form = useForm({
        name: schedule?.name ?? '',
        cron_expr: schedule?.cron_expr ?? '0 9 * * 1-5',
        timezone: schedule?.timezone || detectBrowserTimezone(),
        channel_id: schedule?.channel_id ?? sidebar.channels[0]?.id ?? 0,
        target_identity_id: schedule?.target_identity_id ? String(schedule.target_identity_id) : '',
        message_template:
            schedule?.message_template ?? 'Daily standup check-in: please summarize active PRs and blockers.',
    });
    const zones = Array.from(
        new Set([...BASE_TIMEZONES, form.data.timezone, ...(Intl.supportedValuesOf?.('timeZone') ?? [])]),
    );
    function submit(e: FormEvent) {
        e.preventDefault();
        if (form.processing) return;
        if (schedule) {
            form.transform(({ cron_expr, timezone, message_template }) => ({
                cron_expr,
                timezone,
                ...(schedule.message_template !== message_template ? { message_template } : {}),
            }));
            form.patch(`/schedules/${schedule.id}`, { preserveScroll: true, onSuccess: onClose });
            return;
        }
        form.transform((data) => ({
            ...data,
            target_identity_id: data.target_identity_id ? Number(data.target_identity_id) : null,
        }));
        form.post('/schedules', { onSuccess: onClose });
    }

    return (
        <Dialog
            open
            title={schedule ? 'Edit schedule' : 'New schedule'}
            description={schedule?.name}
            onClose={onClose}
            wide
        >
            <form className="form-stack" onSubmit={submit}>
                {!schedule && (
                    <>
                        <label className="field">
                            Schedule name
                            <input
                                id="schedule-name"
                                required
                                maxLength={120}
                                data-initial-focus
                                placeholder="Morning triage"
                                value={form.data.name}
                                onChange={(e) => form.setData('name', e.target.value)}
                            />
                        </label>
                        <div className="form-grid">
                            <label className="field">
                                Channel
                                <select
                                    id="schedule-channel"
                                    required
                                    value={form.data.channel_id}
                                    onChange={(e) => form.setData('channel_id', Number(e.target.value))}
                                >
                                    {sidebar.channels.map((ch) => (
                                        <option value={ch.id} key={ch.id}>
                                            #{ch.slug}
                                        </option>
                                    ))}
                                </select>
                            </label>
                            <label className="field">
                                Target agent or teammate
                                <select
                                    id="schedule-target"
                                    value={form.data.target_identity_id}
                                    onChange={(e) => form.setData('target_identity_id', e.target.value)}
                                >
                                    <option value="">Channel only (use @mentions)</option>
                                    {sidebar.identities.map((id) => (
                                        <option key={id.id} value={id.id}>
                                            @{id.handle} ({id.vendor})
                                        </option>
                                    ))}
                                </select>
                            </label>
                        </div>
                    </>
                )}
                <div className="form-grid">
                    <label className="field">
                        Cron expression
                        <input
                            id="schedule-cron"
                            data-initial-focus={schedule ? '' : undefined}
                            className="font-mono"
                            required
                            value={form.data.cron_expr}
                            onChange={(e) => form.setData('cron_expr', e.target.value)}
                        />
                        <small>Minute, hour, day, month, weekday</small>
                    </label>
                    <label className="field">
                        Timezone
                        <select
                            id="schedule-timezone"
                            value={form.data.timezone}
                            onChange={(e) => form.setData('timezone', e.target.value)}
                        >
                            {zones.map((tz) => (
                                <option key={tz} value={tz}>
                                    {tz}
                                </option>
                            ))}
                        </select>
                    </label>
                </div>
                <div className="flex flex-wrap items-center gap-1 text-sm">
                    <span className="mr-2 text-studio-ink-muted">Presets</span>
                    {Object.entries({
                        'Weekdays at 09:00': '0 9 * * 1-5',
                        'Daily at 09:00': '0 9 * * *',
                        'Every hour': '0 * * * *',
                    }).map(([label, cron]) => (
                        <button
                            type="button"
                            className="btn btn-sm aria-pressed:border-studio-accent aria-pressed:text-studio-accent"
                            key={cron}
                            aria-pressed={form.data.cron_expr === cron}
                            onClick={() => form.setData('cron_expr', cron)}
                        >
                            {label}
                        </button>
                    ))}
                </div>
                <label className="field">
                    Message template
                    <textarea
                        id="schedule-message"
                        rows={4}
                        required
                        value={form.data.message_template}
                        onChange={(e) => form.setData('message_template', e.target.value)}
                    />
                </label>
                <FormErrors errors={form.errors} />
                <div className="form-actions">
                    <button type="button" onClick={onClose} className="btn">
                        Cancel
                    </button>
                    <button className="btn btn-primary" disabled={form.processing}>
                        {form.processing ? 'Saving…' : schedule ? 'Save changes' : 'Create schedule'}
                    </button>
                </div>
            </form>
        </Dialog>
    );
}

function ScheduleRow({ schedule, onEdit }: { schedule: Schedule; onEdit: () => void }) {
    const action = useForm({});
    const [triggering, setTriggering] = useState(false);
    function trigger() {
        if (
            action.processing ||
            !window.confirm(`Post “${schedule.name}” in #${schedule.channel?.slug ?? schedule.channel_id} now?`)
        )
            return;
        setTriggering(true);
        action.post(`/schedules/${schedule.id}/trigger`, {
            preserveScroll: true,
            onFinish: () => setTriggering(false),
        });
    }
    return (
        <li className="record flex-wrap">
            <div className="min-w-0 flex-[1_1_14rem]">
                <h2 className="section-heading">{schedule.name}</h2>
                <div className="mt-1 flex flex-wrap items-center gap-3 text-sm text-studio-ink-muted">
                    <Link
                        href={
                            schedule.channel ? `/channels/${schedule.channel.slug}` : `/threads/${schedule.thread_id}`
                        }
                        className="touch-link hover:underline"
                    >
                        #{schedule.channel?.slug ?? schedule.channel_id}
                    </Link>
                    {schedule.target && <span>@{schedule.target.handle}</span>}
                    {schedule.thread_id && (
                        <Link
                            className="touch-link text-studio-accent hover:underline"
                            href={`/threads/${schedule.thread_id}`}
                        >
                            View thread
                        </Link>
                    )}
                </div>
            </div>
            <div className="flex-[1_1_15rem] text-sm">
                <p>
                    <code>{schedule.cron_expr}</code>　{schedule.timezone || 'UTC'}
                </p>
                <p className="muted mt-1">
                    {!schedule.is_enabled
                        ? 'Paused'
                        : schedule.next_run_at
                          ? `Next run ${formatFullTimestamp(schedule.next_run_at)}`
                          : 'No next run'}
                </p>
                {schedule.last_run_at && <p className="muted">Last run {formatFullTimestamp(schedule.last_run_at)}</p>}
            </div>
            <div className="flex flex-wrap items-center gap-2">
                <button className="btn btn-sm" onClick={onEdit}>
                    Edit
                </button>
                <button className="btn btn-sm" onClick={trigger} disabled={action.processing}>
                    {triggering ? 'Triggering…' : 'Trigger now'}
                </button>
                <Toggle
                    label={`Enable ${schedule.name}`}
                    enabled={schedule.is_enabled}
                    off="Paused"
                    busy={action.processing}
                    onChange={() => action.patch(`/schedules/${schedule.id}/toggle`, { preserveScroll: true })}
                />
            </div>
            <FormErrors errors={action.errors} />
        </li>
    );
}

export default function SchedulesIndex({ schedules }: Props) {
    const [editor, setEditor] = useState<Schedule | 'new' | null>(null);
    const { sidebar } = usePage<SharedPageProps>().props;
    return (
        <BoardLayout activeNav="schedules">
            <Head title="Schedules - Agent Board" />
            <div className="workspace-scroll">
                <div className="workspace-page">
                    <PageHeading title="Schedules" description="Send recurring prompts to a channel or agent.">
                        <button
                            className="btn btn-primary"
                            disabled={!sidebar.channels.length}
                            onClick={() => setEditor('new')}
                        >
                            <Icon name="plus" />
                            New schedule
                        </button>
                    </PageHeading>
                    {!schedules.length ? (
                        <div className="panel">
                            <EmptyState icon="clock" title="No schedules yet">
                                <p>
                                    {sidebar.channels.length
                                        ? 'Create a schedule for a recurring task such as a morning review or a weekly handoff.'
                                        : 'Create a channel to start scheduling messages.'}
                                </p>
                            </EmptyState>
                        </div>
                    ) : (
                        <>
                            <div className="section-bar">
                                <h2 className="section-heading">Scheduled messages ({schedules.length})</h2>
                                <p className="muted">Run times shown in {detectBrowserTimezone()}</p>
                            </div>
                            <ul className="records">
                                {schedules.map((s) => (
                                    <ScheduleRow schedule={s} key={s.id} onEdit={() => setEditor(s)} />
                                ))}
                            </ul>
                        </>
                    )}
                    {editor && (
                        <ScheduleEditor
                            schedule={editor === 'new' ? undefined : editor}
                            onClose={() => setEditor(null)}
                        />
                    )}
                </div>
            </div>
        </BoardLayout>
    );
}
