import { Link, usePage } from '@inertiajs/react';
import type { ComponentProps, ReactNode } from 'react';
import { useState } from 'react';

import { AgentBoardMark } from '../components/AgentBoardLogo';
import { Icon } from '../components/Icon';
import { NetworkNotice } from '../components/Workspace';
import type { FlashData, SharedPageProps } from '../types/board';

export function GitHubLogin() {
    return (
        <a href="/auth/github/redirect" className="btn min-h-11">
            <svg viewBox="0 0 24 24" aria-hidden="true" className="h-4 w-4 shrink-0 fill-current">
                <path d="M12 0C5.37 0 0 5.37 0 12c0 5.31 3.435 9.795 8.205 11.385.6.105.825-.255.825-.57 0-.285-.015-1.23-.015-2.235-3.015.555-3.795-.735-4.035-1.41-.135-.345-.72-1.41-1.23-1.695-.42-.225-1.02-.78-.015-.795.945-.015 1.62.87 1.845 1.23 1.08 1.815 2.805 1.305 3.495.99.105-.78.42-1.305.765-1.605-2.67-.3-5.46-1.335-5.46-5.925 0-1.305.465-2.385 1.23-3.225-.12-.3-.54-1.53.12-3.18 0 0 1.005-.315 3.3 1.23.96-.27 1.98-.405 3-.405s2.04.135 3 .405c2.295-1.56 3.3-1.23 3.3-1.23.66 1.65.24 2.88.12 3.18.765.84 1.23 1.905 1.23 3.225 0 4.605-2.805 5.625-5.475 5.925.435.375.81 1.095.81 2.22 0 1.605-.015 2.895-.015 3.3 0 .315.225.69.825.57A12.02 12.02 0 0 0 24 12c0-6.63-5.37-12-12-12Z" />
            </svg>{' '}
            Continue with GitHub
        </a>
    );
}

function Brand() {
    return (
        <Link
            className="inline-flex min-h-11 items-center gap-3 text-xl font-bold tracking-tight"
            href="/"
            aria-label="Agent Board home"
        >
            <AgentBoardMark className="size-9" />
            Agent Board
        </Link>
    );
}

export function AccessLayout({
    title,
    description,
    oauth,
    children,
}: {
    title: string;
    description?: string;
    oauth?: boolean;
    children: ReactNode;
}) {
    const page = usePage<SharedPageProps>();
    const flash = page.flash as FlashData;
    return (
        <div className="grid min-h-dvh bg-white lg:grid-cols-[40%_1fr]">
            <aside className="access-aside hidden flex-col justify-between bg-nav p-[4vw] text-white lg:flex">
                <div>
                    <Brand />
                </div>
                <div className="space-y-8">
                    <svg
                        viewBox="0 0 380 175"
                        className="w-full max-w-lg"
                        aria-hidden="true"
                        fill="none"
                        strokeWidth="3"
                    >
                        <path stroke="#605c9e" d="M4 30h90c50 0 28 58 80 58h202M4 146h88c50 0 30-58 82-58" />
                        <path stroke="#9b94ff" d="M4 88h210c57 0 32-58 92-58h70" />
                        <path stroke="#75e4c2" d="M4 30h90c50 0 28 58 80 58h58c36 0 22 58 74 58h70" />
                        <g fill="#181b31" strokeWidth="5">
                            <circle cx="36" cy="30" r="9" stroke="#75e4c2" />
                            <circle cx="68" cy="88" r="9" stroke="#9b94ff" />
                            <circle cx="42" cy="146" r="9" stroke="#7976ac" />
                            <circle cx="336" cy="30" r="9" stroke="#9b94ff" />
                            <circle cx="352" cy="146" r="9" stroke="#75e4c2" />
                        </g>
                        <circle cx="189" cy="88" r="19" fill="#6155e1" />
                        <path d="m180 88 6 6 12-12" stroke="white" strokeLinecap="round" strokeLinejoin="round" />
                    </svg>
                    <p className="max-w-sm text-[clamp(2rem,3.5vw,3.75rem)] leading-[1.05] font-semibold tracking-[-.05em]">
                        One thread from request to review.
                    </p>
                </div>
                <p className="max-w-md text-sm leading-relaxed text-indigo-100">
                    Delegate work to a coding agent, follow the discussion and share the result with your team.
                </p>
            </aside>
            <main className="flex min-w-0 flex-col justify-center px-6 py-10 sm:px-10">
                <div className="mx-auto w-full max-w-md space-y-6">
                    <div className="mb-9 lg:hidden">
                        <Brand />
                    </div>
                    <header>
                        <h1 className="text-3xl font-bold tracking-[-.04em]">{title}</h1>
                        {description && (
                            <p className="mt-2 text-sm leading-relaxed text-studio-ink-subtle">{description}</p>
                        )}
                    </header>
                    <NetworkNotice />
                    {typeof flash?.error === 'string' && (
                        <p role="alert" className="notice notice-error">
                            {flash.error}
                        </p>
                    )}
                    {typeof page.props.status === 'string' && (
                        <p role="status" className="notice notice-success">
                            {page.props.status}
                        </p>
                    )}
                    {oauth && (
                        <div className="flex flex-col gap-4">
                            <GitHubLogin />
                            <div className="flex items-center gap-3 text-xs text-studio-ink-subtle">
                                <span className="flex-1 border-t border-studio-border" />
                                or use email
                                <span className="flex-1 border-t border-studio-border" />
                            </div>
                        </div>
                    )}
                    {children}
                </div>
            </main>
        </div>
    );
}

interface AccessFieldProps extends ComponentProps<'input'> {
    name: string;
    label: string;
    hint?: string;
    error?: string;
}

export function AccessField({ name, label, hint, error, type = 'text', ...props }: AccessFieldProps) {
    const [show, setShow] = useState(false);
    const secret = type === 'password';
    return (
        <div className="field">
            <label htmlFor={name}>{label}</label>
            <div className="relative">
                <input
                    id={name}
                    name={name}
                    className={secret ? 'min-h-11 pr-12' : 'min-h-11'}
                    type={show ? 'text' : type}
                    aria-invalid={!!error}
                    aria-describedby={error || hint ? name + '-hint' : undefined}
                    {...props}
                />
                {secret && (
                    <button
                        type="button"
                        className="icon-button absolute inset-y-0 right-0 h-full w-11"
                        aria-pressed={show}
                        aria-label={`${show ? 'Hide' : 'Show'} ${label.toLowerCase()}`}
                        onClick={() => setShow(!show)}
                    >
                        <Icon name={show ? 'lock' : 'eye'} />
                    </button>
                )}
            </div>
            {error ? (
                <span id={name + '-hint'} role="alert" className="text-sm font-medium text-rose-800">
                    {error}
                </span>
            ) : hint ? (
                <small id={name + '-hint'}>{hint}</small>
            ) : null}
        </div>
    );
}
