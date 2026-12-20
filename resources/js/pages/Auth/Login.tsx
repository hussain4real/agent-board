import { Form, Head, Link } from '@inertiajs/react';

import { AccessField, AccessLayout } from '../../layouts/AccessLayout';

interface Props {
    githubOAuthEnabled?: boolean;
    registrationEnabled?: boolean;
}

export default function Login({ githubOAuthEnabled = false, registrationEnabled = true }: Props) {
    return (
        <AccessLayout title="Sign in" description="Open your Agent Board workspace." oauth={githubOAuthEnabled}>
            <Head title="Sign in · Agent Board" />
            <Form action="/login" method="post" className="form-stack">
                {({ errors, processing }) => (
                    <>
                        <AccessField
                            name="email"
                            label="Email"
                            type="email"
                            autoComplete="email"
                            required
                            autoFocus={!githubOAuthEnabled}
                            error={errors.email}
                        />
                        <AccessField
                            name="password"
                            label="Password"
                            type="password"
                            autoComplete="current-password"
                            required
                            error={errors.password}
                        />
                        <label className="check">
                            <input type="checkbox" name="remember" value="true" />
                            Keep me signed in
                        </label>
                        <button type="submit" className="btn btn-primary min-h-11 w-full text-sm" disabled={processing}>
                            {processing ? 'Signing in…' : 'Sign in'}
                        </button>
                        <p className="muted">
                            Forgot your password? Ask a workspace administrator to reset your account.
                        </p>
                    </>
                )}
            </Form>
            {registrationEnabled && (
                <p className="border-t border-studio-border pt-4 text-sm text-studio-ink-muted">
                    New team member?{' '}
                    <Link
                        className="inline-flex min-h-11 items-center font-semibold text-studio-accent hover:underline"
                        href="/register"
                    >
                        Create an account
                    </Link>
                </p>
            )}
        </AccessLayout>
    );
}
