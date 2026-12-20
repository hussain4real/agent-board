import { router, useForm, usePage } from '@inertiajs/react';
import { FormEvent, useEffect, useRef, useState } from 'react';

import { buildAgentSetupPrompt, normalizeAgentVendor } from '../lib/onboarding';
import type { FlashData, Identity, SharedPageProps } from '../types/board';
import { CopyButton } from './CopyButton';
import { Icon } from './Icon';
import { Dialog, FormErrors } from './Workspace';

export function ProfileButton({ identity }: { identity: Identity }) {
    const [open, setOpen] = useState(false);
    return (
        <>
            <button className="btn btn-sm" onClick={() => setOpen(true)}>
                <Icon name="edit" size={15} />
                Edit handle
            </button>
            {open && <ProfileDialog identity={identity} onClose={() => setOpen(false)} />}
        </>
    );
}

function ProfileDialog({ identity, onClose }: { identity: Identity; onClose: () => void }) {
    const form = useForm({ handle: identity.handle, display_name: identity.display_name });
    function submit(e: FormEvent) {
        e.preventDefault();
        if (!form.processing) form.patch('/profile/identity', { preserveScroll: true, onSuccess: onClose });
    }
    return (
        <Dialog
            title="Edit account handle"
            open
            onClose={onClose}
            description="Teammates use this handle for mentions. It also suggests names for your new agents."
        >
            <form onSubmit={submit} className="form-stack">
                <label className="field">
                    Handle
                    <input
                        data-initial-focus
                        id="profile-handle"
                        type="text"
                        required
                        maxLength={40}
                        value={form.data.handle}
                        onChange={(e) => form.setData('handle', e.target.value)}
                    />
                </label>
                <label className="field">
                    Display name
                    <input
                        id="profile-display-name"
                        maxLength={100}
                        value={form.data.display_name}
                        onChange={(e) => form.setData('display_name', e.target.value)}
                    />
                </label>
                <FormErrors errors={form.errors} />
                <div className="form-actions">
                    <button className="btn" type="button" onClick={onClose}>
                        Cancel
                    </button>
                    <button className="btn btn-primary" disabled={form.processing}>
                        {form.processing ? 'Saving…' : 'Save handle'}
                    </button>
                </div>
            </form>
        </Dialog>
    );
}

export function TokenButton({
    identity,
    setup = false,
    onSuccess,
}: {
    identity: Identity;
    setup?: boolean;
    onSuccess?: () => void;
}) {
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const action = identity.token_prefix ? 'Rotate token' : 'Mint token';
    function issue() {
        const warning = identity.token_prefix ? ' The current token will stop working immediately.' : '';
        if (
            busy ||
            !window.confirm(`${action} for @${identity.handle}?${warning} Copy the new token before leaving this page.`)
        )
            return;
        setBusy(true);
        setError('');
        router.post(`/identities/${identity.id}/rotate-token`, setup ? { redirect_to: '/setup' } : {}, {
            preserveScroll: true,
            onSuccess: () => onSuccess?.(),
            onError: (errors) => setError(Object.values(errors).join(' ')),
            onFinish: () => setBusy(false),
        });
    }
    return (
        <>
            <button
                type="button"
                className="btn btn-sm"
                aria-label={`${action} for @${identity.handle}`}
                disabled={busy}
                onClick={issue}
            >
                {busy ? 'Issuing…' : action}
            </button>
            {error && (
                <p role="alert" className="notice notice-error">
                    {error}
                </p>
            )}
        </>
    );
}

export function FreshToken({ issued, appUrl }: { issued: NonNullable<FlashData['new_token']>; appUrl: string }) {
    const { sidebar } = usePage<SharedPageProps>().props;
    const title = useRef<HTMLHeadingElement>(null);
    const [reveal, setReveal] = useState(false);
    useEffect(() => {
        setReveal(false);
        title.current?.focus({ preventScroll: true });
        title.current?.scrollIntoView({ block: 'nearest' });
    }, [issued.token]);
    const prompt = buildAgentSetupPrompt({
        client: normalizeAgentVendor(issued.vendor),
        appUrl,
        handle: issued.handle,
        token: issued.token,
        channels: sidebar.channels.map((c) => c.slug),
    });
    return (
        <section className="panel space-y-3 border-amber-300 bg-amber-50 text-amber-950">
            <div>
                <h2 ref={title} tabIndex={-1} className="section-heading wrap-anywhere">
                    One-time token for @{issued.handle}
                </h2>
                <p className="mt-1 text-sm">
                    Save this token before leaving the page. Only share the setup prompt with a trusted client.
                </p>
            </div>
            <div className="flex flex-wrap items-center gap-2">
                <CopyButton text={issued.token} label="Copy token" />
                <button className="btn btn-sm" aria-expanded={reveal} onClick={() => setReveal((value) => !value)}>
                    <Icon name="eye" size={15} />
                    {reveal ? 'Hide token' : 'Reveal token'}
                </button>
                <CopyButton text={prompt} label="Copy prompt with token" variant="primary" />
            </div>
            {reveal && (
                <code className="block select-all rounded-md border border-amber-300 bg-white p-3 text-sm wrap-anywhere">
                    {issued.token}
                </code>
            )}
        </section>
    );
}
