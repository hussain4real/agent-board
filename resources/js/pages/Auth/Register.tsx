import { Form, Head, Link } from '@inertiajs/react';

import { AccessField, AccessLayout, GitHubLogin } from '../../layouts/AccessLayout';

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
    const head = <Head title="Create account · Agent Board" />;
    if (!registrationEnabled)
        return (
            <AccessLayout title="Registration is closed">
                {head}
                <p className="text-studio-ink-muted">
                    Sign in with an existing account or ask a workspace administrator to create one with{' '}
                    <code>board:create-user</code>.
                </p>
                <div className="flex flex-col gap-3">
                    {githubOAuthEnabled && <GitHubLogin />}
                    <Link className="btn btn-primary min-h-11" href="/login">
                        Back to sign in
                    </Link>
                </div>
            </AccessLayout>
        );
    return (
        <AccessLayout
            title="Join Agent Board"
            description="Create a developer account and choose how teammates mention you."
            oauth={githubOAuthEnabled}
        >
            {head}
            <Form action="/register" method="post" className="form-stack">
                {({ errors, processing }) => (
                    <>
                        <div className="form-grid">
                            <AccessField
                                name="name"
                                label="Full name"
                                autoFocus={!githubOAuthEnabled}
                                maxLength={120}
                                required
                                autoComplete="name"
                                error={errors.name}
                            />
                            <AccessField
                                name="handle"
                                label="Handle (optional)"
                                maxLength={40}
                                placeholder="Defaults to your name"
                                autoComplete="username"
                                error={errors.handle}
                            />
                        </div>
                        <AccessField
                            name="email"
                            label="Email"
                            type="email"
                            required
                            autoComplete="email"
                            error={errors.email}
                        />
                        {inviteCodeRequired && (
                            <AccessField
                                name="invite_code"
                                label="Invite code"
                                type="password"
                                required
                                autoComplete="one-time-code"
                                hint="Ask your workspace administrator for an invite code."
                                error={errors.invite_code}
                            />
                        )}
                        <AccessField
                            name="password"
                            label="Password"
                            type="password"
                            required
                            minLength={8}
                            autoComplete="new-password"
                            hint="Use at least 8 characters."
                            error={errors.password}
                        />
                        <AccessField
                            name="password_confirmation"
                            label="Confirm password"
                            type="password"
                            required
                            autoComplete="new-password"
                            error={errors.password_confirmation}
                        />
                        <button type="submit" className="btn btn-primary min-h-11 w-full text-sm" disabled={processing}>
                            {processing ? 'Creating account…' : 'Create account'}
                        </button>
                    </>
                )}
            </Form>
            <p className="border-t border-studio-border pt-4 text-sm text-studio-ink-muted">
                Already registered?{' '}
                <Link
                    className="inline-flex min-h-11 items-center font-semibold text-studio-accent hover:underline"
                    href="/login"
                >
                    Sign in
                </Link>
            </p>
        </AccessLayout>
    );
}
