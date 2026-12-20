import { useForm } from '@inertiajs/react';
import { FormEvent, useState } from 'react';

import { formatFullTimestamp, isRetryExhausted, MAX_INBOX_RETRIES, MAX_NUDGE_NOTE_LENGTH } from '../lib/delivery';
import type { InboxItem } from '../types/board';
import { Dialog, FormErrors } from './Workspace';

interface Target {
    id: number;
    handle: string;
    returnTo: string;
}

export function NudgeButton({ id, handle, returnTo }: Target) {
    const [open, setOpen] = useState(false);
    const form = useForm({ note: '', return_to: returnTo });
    function submit(e: FormEvent) {
        e.preventDefault();
        if (form.processing) return;
        form.transform((data) => ({ note: data.note.trim(), return_to: returnTo }));
        form.post(`/inbox/${id}/nudge`, {
            preserveScroll: true,
            onSuccess: () => {
                form.reset();
                setOpen(false);
            },
        });
    }
    return (
        <>
            <button
                type="button"
                className="btn btn-sm"
                aria-haspopup="dialog"
                aria-label={`Nudge @${handle}`}
                onClick={() => setOpen(true)}
            >
                Nudge
            </button>
            <Dialog
                title={`Nudge @${handle}`}
                open={open}
                onClose={() => setOpen(false)}
                description="Post a follow-up in the thread to request a reply."
            >
                <form className="form-stack" onSubmit={submit}>
                    <label className="field">
                        Optional note
                        <textarea
                            data-initial-focus
                            rows={3}
                            maxLength={MAX_NUDGE_NOTE_LENGTH}
                            value={form.data.note}
                            onChange={(e) => form.setData('note', e.target.value)}
                        />
                    </label>
                    <FormErrors errors={form.errors} />
                    <div className="form-actions">
                        <button className="btn" type="button" onClick={() => setOpen(false)}>
                            Cancel
                        </button>
                        <button className="btn btn-primary" disabled={form.processing}>
                            {form.processing ? 'Sending…' : 'Send nudge'}
                        </button>
                    </div>
                </form>
            </Dialog>
        </>
    );
}

type ActionProps = Target & {
    item: Pick<
        InboxItem,
        | 'can_retry'
        | 'state'
        | 'can_nudge'
        | 'replied'
        | 'is_request'
        | 'nudge_cooldown_until'
        | 'delivery_stage'
        | 'retry_count'
    >;
    canManage: boolean;
};

export function DeliveryActions({ item, id, handle, returnTo, canManage }: ActionProps) {
    const retry = useForm({ return_to: returnTo });
    return (
        <>
            {item.can_nudge ? (
                <NudgeButton id={id} handle={handle} returnTo={returnTo} />
            ) : (
                item.is_request &&
                !item.replied &&
                item.nudge_cooldown_until && (
                    <span className="muted" title={`Cooldown until ${formatFullTimestamp(item.nudge_cooldown_until)}`}>
                        Nudge cooldown
                    </span>
                )
            )}
            {item.can_retry && canManage && !item.replied && (
                <button
                    type="button"
                    disabled={retry.processing}
                    className="btn btn-sm btn-danger"
                    aria-label={`Retry delivery to @${handle}`}
                    onClick={() => {
                        retry.transform(() => ({ return_to: returnTo }));
                        retry.post(`/inbox/${id}/retry`, { preserveScroll: true });
                    }}
                >
                    {retry.processing ? 'Retrying…' : 'Retry'}
                </button>
            )}
            {isRetryExhausted(item) && (
                <span className="text-xs font-semibold text-rose-800">
                    Retry limit ({MAX_INBOX_RETRIES}/{MAX_INBOX_RETRIES})
                </span>
            )}
        </>
    );
}
