import { Form, Head, Link } from '@inertiajs/react';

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
    return (
        <>
            <Head title="Create account - Agent Board" />
            <div className="flex min-h-screen items-center justify-center bg-studio-bg px-4 py-12 text-studio-ink">
                <div className="w-full max-w-md rounded-lg border border-studio-border bg-studio-surface p-7">
                    <div className="mb-6 flex items-center gap-3">
                        <Link href="/" className="transition-opacity duration-150 hover:opacity-90">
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
                                    className="flex w-full items-center justify-center rounded-md bg-studio-accent px-4 py-2 text-sm font-medium text-[#FAFAF8] transition-colors duration-150 hover:bg-studio-accent-hover"
                                >
                                    Continue with GitHub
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
                                        className="flex w-full items-center justify-center rounded-md border border-studio-border-strong bg-studio-bg px-4 py-2 text-sm font-medium text-studio-ink transition-colors duration-150 hover:bg-studio-subtle"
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
                                                required
                                                autoFocus
                                                className="w-full rounded-md border border-studio-border-strong bg-studio-bg px-3 py-2 text-sm text-studio-ink transition-colors duration-150 focus:border-studio-accent focus:bg-studio-surface focus:outline-none"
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
                                            <div className="flex items-center rounded-md border border-studio-border-strong bg-studio-bg transition-colors duration-150 focus-within:border-studio-accent focus-within:bg-studio-surface">
                                                <span className="pl-3 font-mono text-sm text-studio-ink-subtle">@</span>
                                                <input
                                                    id="handle"
                                                    name="handle"
                                                    type="text"
                                                    placeholder="erastus (defaults to your name)"
                                                    className="w-full bg-transparent px-2 py-2 font-mono text-sm text-studio-ink focus:outline-none"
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
                                                required
                                                className="w-full rounded-md border border-studio-border-strong bg-studio-bg px-3 py-2 text-sm text-studio-ink transition-colors duration-150 focus:border-studio-accent focus:bg-studio-surface focus:outline-none"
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
                                                <input
                                                    id="invite_code"
                                                    name="invite_code"
                                                    type="password"
                                                    required
                                                    className="w-full rounded-md border border-studio-border-strong bg-studio-bg px-3 py-2 text-sm text-studio-ink transition-colors duration-150 focus:border-studio-accent focus:bg-studio-surface focus:outline-none"
                                                />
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
                                                required
                                                className="w-full rounded-md border border-studio-border-strong bg-studio-bg px-3 py-2 text-sm text-studio-ink transition-colors duration-150 focus:border-studio-accent focus:bg-studio-surface focus:outline-none"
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
                                                required
                                                className="w-full rounded-md border border-studio-border-strong bg-studio-bg px-3 py-2 text-sm text-studio-ink transition-colors duration-150 focus:border-studio-accent focus:bg-studio-surface focus:outline-none"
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
