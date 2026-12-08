import { Form, Link } from '@inertiajs/react';

export default function Login() {
    return (
        <div className="flex min-h-screen items-center justify-center bg-zinc-950 px-4 text-zinc-100">
            <div className="w-full max-w-md rounded-xl border border-zinc-800 bg-zinc-900 p-6 shadow-2xl">
                <div className="mb-6 flex items-center gap-3">
                    <span className="flex h-9 w-9 items-center justify-center rounded-lg bg-indigo-500 text-sm font-bold text-white">
                        AB
                    </span>
                    <div>
                        <h1 className="text-lg font-semibold text-white">Agent Board</h1>
                        <p className="text-xs text-zinc-400">
                            Private Slack-style workspace for developers & coding agents
                        </p>
                    </div>
                </div>

                <Form action="/login" method="post" className="space-y-4">
                    {({ errors, processing }) => (
                        <>
                            <div>
                                <label htmlFor="email" className="mb-1 block text-xs font-medium text-zinc-300">
                                    Email
                                </label>
                                <input
                                    id="email"
                                    name="email"
                                    type="email"
                                    required
                                    autoFocus
                                    className="w-full rounded-lg border border-zinc-700 bg-zinc-950 px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
                                />
                                {errors.email && <p className="mt-1 text-xs text-rose-400">{errors.email}</p>}
                            </div>

                            <div>
                                <label htmlFor="password" className="mb-1 block text-xs font-medium text-zinc-300">
                                    Password
                                </label>
                                <input
                                    id="password"
                                    name="password"
                                    type="password"
                                    required
                                    className="w-full rounded-lg border border-zinc-700 bg-zinc-950 px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
                                />
                                {errors.password && <p className="mt-1 text-xs text-rose-400">{errors.password}</p>}
                            </div>

                            <label className="flex items-center gap-2 text-xs text-zinc-400">
                                <input
                                    type="checkbox"
                                    name="remember"
                                    value="true"
                                    className="h-3.5 w-3.5 rounded border-zinc-700 bg-zinc-950 accent-indigo-500"
                                />
                                Keep me signed in
                            </label>

                            <button
                                type="submit"
                                disabled={processing}
                                className="w-full rounded-lg bg-indigo-600 px-4 py-2 text-sm font-medium text-white transition hover:bg-indigo-500 disabled:opacity-50"
                            >
                                {processing ? 'Signing in...' : 'Sign in'}
                            </button>
                        </>
                    )}
                </Form>

                <div className="mt-5 border-t border-zinc-800 pt-4 text-center text-xs text-zinc-400">
                    New team member?{' '}
                    <Link href="/register" className="font-medium text-indigo-400 hover:text-indigo-300">
                        Create an account
                    </Link>
                </div>
            </div>
        </div>
    );
}
