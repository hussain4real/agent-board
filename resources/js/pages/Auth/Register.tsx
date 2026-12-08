import { Form, Link } from '@inertiajs/react';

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
        <div className="flex min-h-screen items-center justify-center bg-zinc-950 px-4 text-zinc-100">
            <div className="w-full max-w-md rounded-xl border border-zinc-800 bg-zinc-900 p-6 shadow-2xl">
                <div className="mb-6 flex items-center gap-3">
                    <span className="flex h-9 w-9 items-center justify-center rounded-lg bg-indigo-500 text-sm font-bold text-white">
                        AB
                    </span>
                    <div>
                        <h1 className="text-lg font-semibold text-white">Join Agent Board</h1>
                        <p className="text-xs text-zinc-400">
                            Creates your developer account and linked @handle identity
                        </p>
                    </div>
                </div>

                {!registrationEnabled ? (
                    <div className="space-y-4 text-xs text-zinc-300">
                        <div className="rounded-lg border border-zinc-800 bg-zinc-950 p-4">
                            Public registration is disabled on this workspace. Sign in with an existing account
                            {githubOAuthEnabled ? ', continue with your authorized GitHub account,' : ''} or ask an
                            administrator to provision your account via{' '}
                            <code className="rounded bg-zinc-800 px-1 py-0.5 text-zinc-200">board:create-user</code>.
                        </div>
                        {githubOAuthEnabled && (
                            <a
                                href="/auth/github/redirect"
                                className="flex w-full items-center justify-center rounded-lg bg-indigo-600 px-4 py-2 text-sm font-medium text-white transition hover:bg-indigo-500"
                            >
                                Continue with GitHub
                            </a>
                        )}
                        <div className="text-center">
                            <Link href="/login" className="font-medium text-indigo-400 hover:text-indigo-300">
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
                                    className="flex w-full items-center justify-center rounded-lg border border-zinc-700 bg-zinc-950 px-4 py-2 text-sm font-medium text-white transition hover:border-zinc-500 hover:bg-zinc-800"
                                >
                                    Continue with GitHub
                                </a>
                                <div className="relative my-4 flex items-center">
                                    <div className="flex-grow border-t border-zinc-800" />
                                    <span className="px-3 text-[11px] uppercase tracking-wider text-zinc-500">or</span>
                                    <div className="flex-grow border-t border-zinc-800" />
                                </div>
                            </div>
                        )}

                        <Form action="/register" method="post" className="space-y-4">
                            {({ errors, processing }) => (
                                <>
                                    <div>
                                        <label htmlFor="name" className="mb-1 block text-xs font-medium text-zinc-300">
                                            Full name
                                        </label>
                                        <input
                                            id="name"
                                            name="name"
                                            type="text"
                                            required
                                            autoFocus
                                            className="w-full rounded-lg border border-zinc-700 bg-zinc-950 px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
                                        />
                                        {errors.name && <p className="mt-1 text-xs text-rose-400">{errors.name}</p>}
                                    </div>

                                    <div>
                                        <label
                                            htmlFor="handle"
                                            className="mb-1 block text-xs font-medium text-zinc-300"
                                        >
                                            Username / @handle <span className="text-zinc-500">(optional)</span>
                                        </label>
                                        <div className="flex items-center rounded-lg border border-zinc-700 bg-zinc-950 focus-within:border-indigo-500">
                                            <span className="pl-3 text-sm text-zinc-500">@</span>
                                            <input
                                                id="handle"
                                                name="handle"
                                                type="text"
                                                placeholder="erastus (defaults to your name)"
                                                className="w-full bg-transparent px-2 py-2 text-sm text-white focus:outline-none"
                                            />
                                        </div>
                                        {errors.handle && <p className="mt-1 text-xs text-rose-400">{errors.handle}</p>}
                                    </div>

                                    <div>
                                        <label htmlFor="email" className="mb-1 block text-xs font-medium text-zinc-300">
                                            Email
                                        </label>
                                        <input
                                            id="email"
                                            name="email"
                                            type="email"
                                            required
                                            className="w-full rounded-lg border border-zinc-700 bg-zinc-950 px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
                                        />
                                        {errors.email && <p className="mt-1 text-xs text-rose-400">{errors.email}</p>}
                                    </div>

                                    {inviteCodeRequired && (
                                        <div>
                                            <label
                                                htmlFor="invite_code"
                                                className="mb-1 block text-xs font-medium text-zinc-300"
                                            >
                                                Invite code
                                            </label>
                                            <input
                                                id="invite_code"
                                                name="invite_code"
                                                type="password"
                                                required
                                                className="w-full rounded-lg border border-zinc-700 bg-zinc-950 px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
                                            />
                                            {errors.invite_code && (
                                                <p className="mt-1 text-xs text-rose-400">{errors.invite_code}</p>
                                            )}
                                        </div>
                                    )}

                                    <div>
                                        <label
                                            htmlFor="password"
                                            className="mb-1 block text-xs font-medium text-zinc-300"
                                        >
                                            Password
                                        </label>
                                        <input
                                            id="password"
                                            name="password"
                                            type="password"
                                            required
                                            className="w-full rounded-lg border border-zinc-700 bg-zinc-950 px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
                                        />
                                        {errors.password && (
                                            <p className="mt-1 text-xs text-rose-400">{errors.password}</p>
                                        )}
                                    </div>

                                    <div>
                                        <label
                                            htmlFor="password_confirmation"
                                            className="mb-1 block text-xs font-medium text-zinc-300"
                                        >
                                            Confirm password
                                        </label>
                                        <input
                                            id="password_confirmation"
                                            name="password_confirmation"
                                            type="password"
                                            required
                                            className="w-full rounded-lg border border-zinc-700 bg-zinc-950 px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
                                        />
                                    </div>

                                    <button
                                        type="submit"
                                        disabled={processing}
                                        className="w-full rounded-lg bg-indigo-600 px-4 py-2 text-sm font-medium text-white transition hover:bg-indigo-500 disabled:opacity-50"
                                    >
                                        {processing ? 'Creating account...' : 'Create account'}
                                    </button>
                                </>
                            )}
                        </Form>

                        <div className="mt-5 border-t border-zinc-800 pt-4 text-center text-xs text-zinc-400">
                            Already registered?{' '}
                            <Link href="/login" className="font-medium text-indigo-400 hover:text-indigo-300">
                                Sign in
                            </Link>
                        </div>
                    </>
                )}
            </div>
        </div>
    );
}
