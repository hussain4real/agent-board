import { Form, Head, Link, usePage } from '@inertiajs/react';

import { AgentBoardMark } from '../../components/AgentBoardLogo';
import type { FlashData, SharedPageProps } from '../../types/board';

interface Props {
    githubOAuthEnabled?: boolean;
    registrationEnabled?: boolean;
}

export default function Login({ githubOAuthEnabled = false, registrationEnabled = true }: Props) {
    const page = usePage<SharedPageProps>();
    const flash = (page.flash ?? {}) as FlashData;
    const status = typeof page.props.status === 'string' ? page.props.status : undefined;

    return (
        <>
            <Head title="Sign in - Agent Board" />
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
                            <h1 className="text-lg font-semibold tracking-tight text-studio-ink">Agent Board</h1>
                            <p className="text-xs text-studio-ink-muted">
                                Shared workspace for developers &amp; coding agents
                            </p>
                        </div>
                    </div>

                    {typeof flash.error === 'string' && (
                        <div className="mb-4 rounded-md border border-rose-200 bg-rose-50 px-3.5 py-2.5 text-xs font-medium text-rose-900">
                            {flash.error}
                        </div>
                    )}
                    {status && (
                        <div className="mb-4 rounded-md border border-emerald-200 bg-emerald-50 px-3.5 py-2.5 text-xs font-medium text-emerald-900">
                            {status}
                        </div>
                    )}

                    {githubOAuthEnabled && (
                        <div className="mb-5">
                            <a
                                href="/auth/github/redirect"
                                className="flex w-full items-center justify-center gap-2 rounded-md border border-studio-border-strong bg-studio-bg px-4 py-2.5 text-sm font-medium text-studio-ink transition-colors duration-150 hover:bg-studio-subtle"
                            >
                                <svg viewBox="0 0 24 24" aria-hidden="true" className="h-4 w-4 shrink-0 fill-current">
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

                    <Form action="/login" method="post" className="space-y-4">
                        {({ errors, processing }) => (
                            <>
                                <div>
                                    <label htmlFor="email" className="mb-1.5 block text-xs font-medium text-studio-ink">
                                        Email
                                    </label>
                                    <input
                                        id="email"
                                        name="email"
                                        type="email"
                                        autoComplete="email"
                                        required
                                        autoFocus={!githubOAuthEnabled}
                                        className="w-full rounded-md border border-studio-border-strong bg-studio-bg px-3 py-2.5 text-sm text-studio-ink transition-colors duration-150 focus:border-studio-accent focus:bg-studio-surface"
                                    />
                                    {errors.email && <p className="mt-1 text-xs text-rose-700">{errors.email}</p>}
                                </div>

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
                                        autoComplete="current-password"
                                        required
                                        className="w-full rounded-md border border-studio-border-strong bg-studio-bg px-3 py-2.5 text-sm text-studio-ink transition-colors duration-150 focus:border-studio-accent focus:bg-studio-surface"
                                    />
                                    {errors.password && <p className="mt-1 text-xs text-rose-700">{errors.password}</p>}
                                </div>

                                <label className="flex cursor-pointer items-center gap-2.5 py-2 text-xs text-studio-ink-muted">
                                    <input
                                        type="checkbox"
                                        name="remember"
                                        value="true"
                                        className="h-4 w-4 rounded border-studio-border-strong accent-studio-accent"
                                    />
                                    Keep me signed in
                                </label>

                                <button
                                    type="submit"
                                    disabled={processing}
                                    className="w-full rounded-md bg-studio-accent px-4 py-2.5 text-sm font-semibold text-[#FAFAF8] transition-colors duration-150 hover:bg-studio-accent-hover disabled:opacity-50"
                                >
                                    {processing ? 'Signing in...' : 'Sign in'}
                                </button>

                                <p className="text-center text-xs text-studio-ink-muted">
                                    Forgot your password? Ask a workspace administrator to reset your account.
                                </p>
                            </>
                        )}
                    </Form>

                    {registrationEnabled && (
                        <div className="mt-5 border-t border-studio-border pt-4 text-center text-xs text-studio-ink-muted">
                            New team member?{' '}
                            <Link
                                href="/register"
                                className="font-semibold text-studio-accent transition-colors duration-150 hover:text-studio-accent-hover"
                            >
                                Create an account
                            </Link>
                        </div>
                    )}
                </div>
            </div>
        </>
    );
}
