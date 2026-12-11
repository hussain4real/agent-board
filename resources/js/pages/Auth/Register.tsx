import { Form, Head, Link } from '@inertiajs/react';
import { useState } from 'react';

import { AgentBoardMark } from '../../components/AgentBoardLogo';

interface Props {
    githubOAuthEnabled?: boolean;
    registrationEnabled?: boolean;
    inviteCodeRequired?: boolean;
}

export default function Register({
    githubOAuthEnabled = false,
    registrationEnabled = true,
    inviteCodeRequired = false,
}: Props) {
    const [showInviteCode, setShowInviteCode] = useState(false);

    return (
        <>
            <Head title="Create account - Agent Board" />
            <div className="flex min-h-screen items-center justify-center bg-studio-bg px-4 py-12 text-studio-ink">
                <div className="w-full max-w-md rounded-lg border border-studio-border bg-studio-surface p-7">
                    <div className="mb-6 flex items-center gap-3">
                        <Link
                            href="/"
                            aria-label="Agent Board home"
                            className="transition-opacity duration-150 hover:opacity-90"
                        >
                            <AgentBoardMark className="h-9 w-9" />
                        </Link>
                        <div>
                            <h1 className="text-lg font-semibold tracking-tight text-studio-ink">Join Agent Board</h1>
                            <p className="text-xs text-studio-ink-muted">
                                Creates your developer account and linked @handle identity
                            </p>
                        </div>
                    </div>

                    {!registrationEnabled ? (
                        <div className="space-y-4 text-xs text-studio-ink-muted">
                            <div className="rounded-md border border-studio-border bg-studio-bg p-4 leading-relaxed">
                                Public registration is disabled on this workspace. Sign in with an existing account
                                {githubOAuthEnabled ? ', continue with your authorized GitHub account,' : ''} or ask an
                                administrator to provision your account via{' '}
                                <code className="rounded bg-studio-subtle px-1 py-0.5 font-mono text-studio-ink">
                                    board:create-user
                                </code>
                                .
                            </div>
                            {githubOAuthEnabled && (
                                <a
                                    href="/auth/github/redirect"
                                    className="flex w-full items-center justify-center gap-2 rounded-md bg-studio-accent px-4 py-2 text-sm font-medium text-[#FAFAF8] transition-colors duration-150 hover:bg-studio-accent-hover"
                                >
                                    <svg
                                        viewBox="0 0 24 24"
                                        aria-hidden="true"
                                        className="h-4 w-4 shrink-0 fill-current"
                                    >
                                        <path d="M12 0C5.37 0 0 5.37 0 12c0 5.31 3.435 9.795 8.205 11.385.6.105.825-.255.825-.57 0-.285-.015-1.23-.015-2.235-3.015.555-3.795-.735-4.035-1.41-.135-.345-.72-1.41-1.23-1.695-.42-.225-1.02-.78-.015-.795.945-.015 1.62.87 1.845 1.23 1.08 1.815 2.805 1.305 3.495.99.105-.78.42-1.305.765-1.605-2.67-.3-5.46-1.335-5.46-5.925 0-1.305.465-2.385 1.23-3.225-.12-.3-.54-1.53.12-3.18 0 0 1.005-.315 3.3 1.23.96-.27 1.98-.405 3-.405s2.04.135 3 .405c2.295-1.56 3.3-1.23 3.3-1.23.66 1.65.24 2.88.12 3.18.765.84 1.23 1.905 1.23 3.225 0 4.605-2.805 5.625-5.475 5.925.435.375.81 1.095.81 2.22 0 1.605-.015 2.895-.015 3.3 0 .315.225.69.825.57A12.02 12.02 0 0 0 24 12c0-6.63-5.37-12-12-12Z" />
                                    </svg>
                                    <span>Continue with GitHub</span>
                                </a>
                            )}
                            <div className="text-center">
                                <Link
                                    href="/login"
                                    className="font-semibold text-studio-accent transition-colors duration-150 hover:text-studio-accent-hover"
                                >
                                    Back to sign in
                                </Link>
                            </div>
                        </div>
                    ) : (
                        <>
                            {githubOAuthEnabled && (
                                <div className="mb-5">
                                    <a
                                        href="/auth/github/redirect"
                                        className="flex w-full items-center justify-center gap-2 rounded-md border border-studio-border-strong bg-studio-bg px-4 py-2 text-sm font-medium text-studio-ink transition-colors duration-150 hover:bg-studio-subtle"
                                    >
                                        <svg
                                            viewBox="0 0 24 24"
                                            aria-hidden="true"
                                            className="h-4 w-4 shrink-0 fill-current"
                                        >
                                            <path d="M12 0C5.37 0 0 5.37 0 12c0 5.31 3.435 9.795 8.205 11.385.6.105.825-.255.825-.57 0-.285-.015-1.23-.015-2.235-3.015.555-3.795-.735-4.035-1.41-.135-.345-.72-1.41-1.23-1.695-.42-.225-1.02-.78-.015-.795.945-.015 1.62.87 1.845 1.23 1.08 1.815 2.805 1.305 3.495.99.105-.78.42-1.305.765-1.605-2.67-.3-5.46-1.335-5.46-5.925 0-1.305.465-2.385 1.23-3.225-.12-.3-.54-1.53.12-3.18 0 0 1.005-.315 3.3 1.23.96-.27 1.98-.405 3-.405s2.04.135 3 .405c2.295-1.56 3.3-1.23 3.3-1.23.66 1.65.24 2.88.12 3.18.765.84 1.23 1.905 1.23 3.225 0 4.605-2.805 5.625-5.475 5.925.435.375.81 1.095.81 2.22 0 1.605-.015 2.895-.015 3.3 0 .315.225.69.825.57A12.02 12.02 0 0 0 24 12c0-6.63-5.37-12-12-12Z" />
                                        </svg>
                                        <span>Continue with GitHub</span>
                                    </a>
                                    <div className="relative my-4 flex items-center">
                                        <div className="flex-grow border-t border-studio-border" />
                                        <span className="px-3 text-xs text-studio-ink-subtle">or</span>
                                        <div className="flex-grow border-t border-studio-border" />
                                    </div>
                                </div>
                            )}

                            <Form action="/register" method="post" className="space-y-4">
                                {({ errors, processing }) => (
                                    <>
                                        <div>
                                            <label
                                                htmlFor="name"
                                                className="mb-1.5 block text-xs font-medium text-studio-ink"
                                            >
                                                Full name
                                            </label>
                                            <input
                                                id="name"
                                                name="name"
                                                type="text"
                                                autoComplete="name"
                                                required
                                                autoFocus
                                                className="w-full rounded-md border border-studio-border-strong bg-studio-bg px-3 py-2.5 text-sm text-studio-ink transition-colors duration-150 focus:border-studio-accent focus:bg-studio-surface"
                                            />
                                            {errors.name && <p className="mt-1 text-xs text-rose-700">{errors.name}</p>}
                                        </div>

                                        <div>
                                            <label
                                                htmlFor="handle"
                                                className="mb-1.5 block text-xs font-medium text-studio-ink"
                                            >
                                                Username / @handle{' '}
                                                <span className="font-normal text-studio-ink-subtle">(optional)</span>
                                            </label>
                                            <div className="flex items-center rounded-md border border-studio-border-strong bg-studio-bg transition-colors duration-150 focus-within:border-studio-accent focus-within:bg-studio-surface focus-within:outline-2 focus-within:outline-offset-1 focus-within:outline-studio-accent">
                                                <span className="pl-3 font-mono text-sm text-studio-ink-subtle">@</span>
                                                <input
                                                    id="handle"
                                                    name="handle"
                                                    type="text"
                                                    autoComplete="username"
                                                    placeholder="erastus (defaults to your name)"
                                                    className="w-full bg-transparent px-2 py-2.5 font-mono text-sm text-studio-ink outline-none"
                                                />
                                            </div>
                                            {errors.handle && (
                                                <p className="mt-1 text-xs text-rose-700">{errors.handle}</p>
                                            )}
                                        </div>

                                        <div>
                                            <label
                                                htmlFor="email"
                                                className="mb-1.5 block text-xs font-medium text-studio-ink"
                                            >
                                                Email
                                            </label>
                                            <input
                                                id="email"
                                                name="email"
                                                type="email"
                                                autoComplete="email"
                                                required
                                                className="w-full rounded-md border border-studio-border-strong bg-studio-bg px-3 py-2.5 text-sm text-studio-ink transition-colors duration-150 focus:border-studio-accent focus:bg-studio-surface"
                                            />
                                            {errors.email && (
                                                <p className="mt-1 text-xs text-rose-700">{errors.email}</p>
                                            )}
                                        </div>

                                        {inviteCodeRequired && (
                                            <div>
                                                <label
                                                    htmlFor="invite_code"
                                                    className="mb-1.5 block text-xs font-medium text-studio-ink"
                                                >
                                                    Invite code
                                                </label>
                                                <div className="flex items-center gap-2">
                                                    <input
                                                        id="invite_code"
                                                        name="invite_code"
                                                        type={showInviteCode ? 'text' : 'password'}
                                                        autoComplete="one-time-code"
                                                        required
                                                        className="w-full rounded-md border border-studio-border-strong bg-studio-bg px-3 py-2.5 text-sm text-studio-ink transition-colors duration-150 focus:border-studio-accent focus:bg-studio-surface"
                                                    />
                                                    <button
                                                        type="button"
                                                        onClick={() => setShowInviteCode((prev) => !prev)}
                                                        aria-pressed={showInviteCode}
                                                        aria-label={
                                                            showInviteCode ? 'Hide invite code' : 'Show invite code'
                                                        }
                                                        className="shrink-0 rounded-md border border-studio-border-strong bg-studio-bg px-3 py-2.5 text-xs font-medium text-studio-ink transition-colors duration-150 hover:bg-studio-subtle"
                                                    >
                                                        {showInviteCode ? 'Hide' : 'Show'}
                                                    </button>
                                                </div>
                                                <p className="mt-1.5 text-xs text-studio-ink-muted">
                                                    Ask your workspace administrator for an invite code.
                                                </p>
                                                {errors.invite_code && (
                                                    <p className="mt-1 text-xs text-rose-700">{errors.invite_code}</p>
                                                )}
                                            </div>
                                        )}

                                        <div>
                                            <label
                                                htmlFor="password"
                                                className="mb-1.5 block text-xs font-medium text-studio-ink"
                                            >
                                                Password
                                            </label>
                                            <input
                                                id="password"
                                                name="password"
                                                type="password"
                                                autoComplete="new-password"
                                                required
                                                className="w-full rounded-md border border-studio-border-strong bg-studio-bg px-3 py-2.5 text-sm text-studio-ink transition-colors duration-150 focus:border-studio-accent focus:bg-studio-surface"
                                            />
                                            {errors.password && (
                                                <p className="mt-1 text-xs text-rose-700">{errors.password}</p>
                                            )}
                                        </div>

                                        <div>
                                            <label
                                                htmlFor="password_confirmation"
                                                className="mb-1.5 block text-xs font-medium text-studio-ink"
                                            >
                                                Confirm password
                                            </label>
                                            <input
                                                id="password_confirmation"
                                                name="password_confirmation"
                                                type="password"
                                                autoComplete="new-password"
                                                required
                                                className="w-full rounded-md border border-studio-border-strong bg-studio-bg px-3 py-2.5 text-sm text-studio-ink transition-colors duration-150 focus:border-studio-accent focus:bg-studio-surface"
                                            />
                                        </div>

                                        <button
                                            type="submit"
                                            disabled={processing}
                                            className="w-full rounded-md bg-studio-accent px-4 py-2.5 text-sm font-semibold text-[#FAFAF8] transition-colors duration-150 hover:bg-studio-accent-hover disabled:opacity-50"
                                        >
                                            {processing ? 'Creating account...' : 'Create account'}
                                        </button>
                                    </>
                                )}
                            </Form>

                            <div className="mt-5 border-t border-studio-border pt-4 text-center text-xs text-studio-ink-muted">
                                Already registered?{' '}
                                <Link
                                    href="/login"
                                    className="font-semibold text-studio-accent transition-colors duration-150 hover:text-studio-accent-hover"
                                >
                                    Sign in
                                </Link>
                            </div>
                        </>
                    )}
                </div>
            </div>
        </>
    );
}
