import { Head, Link } from '@inertiajs/react';

import { AgentBoardMark } from '../components/AgentBoardLogo';
import { Icon } from '../components/Icon';
import { NetworkNotice } from '../components/Workspace';

interface Props {
    error: { status: number; message: string };
}

export default function Error({ error }: Props) {
    const { status, message } = error;
    const unavailable = status === 404;
    const denied = status === 403;
    const expired = status === 419 || status === 401;
    return (
        <main className="mx-auto flex min-h-dvh max-w-lg flex-col justify-center gap-6 px-6 py-12">
            <Head title={`${status} · Agent Board`} />
            <NetworkNotice />
            <div className="flex items-center gap-3 font-semibold">
                <AgentBoardMark />
                Agent Board<span className="font-mono text-sm text-studio-ink-subtle">/ {status}</span>
            </div>
            <div>
                <h1 className="text-3xl font-bold tracking-tight">
                    {unavailable
                        ? 'Page not found'
                        : denied
                          ? 'Access restricted'
                          : expired
                            ? 'Sign in again'
                            : message || 'Unable to load this page'}
                </h1>
                <p className="mt-3 leading-relaxed text-studio-ink-muted">
                    {unavailable
                        ? 'Check the link or return to your workspace to find the channel or thread.'
                        : denied
                          ? 'Your account does not have access to this page. Ask a workspace administrator about the permissions you need.'
                          : expired
                            ? 'Your session has expired. Sign in to resume your work.'
                            : 'The request could not be completed. Check the workspace before trying the action again.'}
                </p>
            </div>
            <div className="flex flex-wrap gap-3">
                <Link className="btn btn-primary min-h-11" href={expired ? '/login' : '/'}>
                    <Icon name="back" />
                    {expired ? 'Sign in' : 'Back to workspace'}
                </Link>
            </div>
        </main>
    );
}
