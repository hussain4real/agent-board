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
                        <Link href="/" className="transition-opacity duration-150 hover:opacity-90">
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
                                className="flex w-full items-center justify-center gap-2 rounded-md border border-studio-border-strong bg-studio-bg px-4 py-2 text-sm font-medium text-studio-ink transition-colors duration-150 hover:bg-studio-subtle"
                            >
                                Continue with GitHub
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
                                        required
                                        autoFocus={!githubOAuthEnabled}
                                        className="w-full rounded-md border border-studio-border-strong bg-studio-bg px-3 py-2 text-sm text-studio-ink transition-colors duration-150 focus:border-studio-accent focus:bg-studio-surface focus:outline-none"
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
                                        required
                                        className="w-full rounded-md border border-studio-border-strong bg-studio-bg px-3 py-2 text-sm text-studio-ink transition-colors duration-150 focus:border-studio-accent focus:bg-studio-surface focus:outline-none"
                                    />
                                    {errors.password && <p className="mt-1 text-xs text-rose-700">{errors.password}</p>}
                                </div>

                                <label className="flex items-center gap-2 text-xs text-studio-ink-muted">
                                    <input
                                        type="checkbox"
                                        name="remember"
                                        value="true"
                                        className="h-3.5 w-3.5 rounded border-studio-border-strong accent-studio-accent"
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
