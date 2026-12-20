import { Head, Link, router, useForm, usePage } from '@inertiajs/react';
import { FormEvent, useEffect, useMemo, useState } from 'react';

import { CopyButton } from '../../components/CopyButton';
import { GithubRepoCombobox } from '../../components/GithubRepoCombobox';
import { clearGithubReposCache, useGithubRepos } from '../../hooks/useGithubRepos';
import { Icon } from '../../components/Icon';
import { Dialog, EmptyState, FormErrors, PageHeading, ThreadStatus, Toggle } from '../../components/Workspace';
import BoardLayout from '../../layouts/BoardLayout';
import type { GithubIntegration, SharedPageProps, Thread } from '../../types/board';

interface Props {
    integrations: GithubIntegration[];
    linkedThreads: Thread[];
    webhookUrl: string;
    githubOAuthEnabled: boolean;
    githubReposConnected: boolean;
}

const settings = {
    sync_issues: 'Issues and PRs',
    sync_comments: 'Issue comments',
    push_handoffs_only: 'Handoffs and explicit pushes only',
} as const;
const settingKeys = Object.keys(settings) as (keyof typeof settings)[];

function Repository({ integration }: { integration: GithubIntegration }) {
    const [tokenOpen, setTokenOpen] = useState(false);
    const [saving, setSaving] = useState<string>();
    const token = useForm({ access_token: '' });
    const url = `/integrations/github/${integration.id}`;
    function update(key: keyof typeof settings) {
        if (saving) return;
        if (
            key === 'push_handoffs_only' &&
            integration.push_handoffs_only &&
            !window.confirm(`Allow regular messages from linked threads to be posted to ${integration.repo} on GitHub?`)
        )
            return;
        setSaving(key);
        // Other settings may have changed in another tab, especially the outbound policy.
        router.patch(url, { [key]: !integration[key] }, { preserveScroll: true, onFinish: () => setSaving(undefined) });
    }
    function closeToken() {
        token.reset();
        token.clearErrors();
        setTokenOpen(false);
    }
    function saveToken(e: FormEvent) {
        e.preventDefault();
        if (!token.data.access_token.trim() || token.processing) return;
        token.transform((data) => ({ access_token: data.access_token.trim() }));
        token.patch(url, { preserveScroll: true, onSuccess: closeToken });
    }
    function clearToken() {
        if (!window.confirm(`Remove the custom token for ${integration.repo} and use the server default?`)) return;
        setSaving('token');
        router.patch(url, { clear_access_token: true }, { preserveScroll: true, onFinish: () => setSaving(undefined) });
    }
    return (
        <article className="record flex-wrap">
            <div className="min-w-0 flex-[1_1_18rem] space-y-2">
                <h3 className="section-heading flex items-center gap-2">
                    <Icon name="branch" size={19} />
                    {integration.repo}
                </h3>
                <p className="muted">
                    Default channel　
                    <strong>#{integration.default_channel?.slug ?? integration.default_channel_id}</strong>
                </p>
                <div className="flex flex-wrap items-center gap-2">
                    <span className="muted">
                        {integration.access_token_prefix
                            ? `Custom PAT (${integration.access_token_prefix}…)`
                            : 'Default GITHUB_TOKEN'}
                    </span>
                    <button className="btn btn-sm" disabled={!!saving} onClick={() => setTokenOpen(true)}>
                        {integration.access_token_prefix ? 'Update token' : 'Set token'}
                    </button>
                    {integration.access_token_prefix && (
                        <button className="btn btn-sm btn-danger" disabled={!!saving} onClick={clearToken}>
                            Clear token
                        </button>
                    )}
                </div>
            </div>
            <fieldset className="flex-[1_1_20rem] space-y-1" disabled={!!saving}>
                <legend className="sr-only">Sync options for {integration.repo}</legend>
                {settingKeys.map((key) => (
                    <div key={key} className="flex items-center justify-between gap-4 text-sm">
                        <span>{settings[key]}</span>
                        <Toggle
                            enabled={integration[key]}
                            busy={key === saving}
                            on="On"
                            off="Off"
                            label={settings[key]}
                            onChange={() => update(key)}
                        />
                    </div>
                ))}
            </fieldset>
            <Dialog open={tokenOpen} title="Outbound token" description={integration.repo} onClose={closeToken}>
                <form onSubmit={saveToken} className="form-stack">
                    <label className="field">
                        Custom outbound GitHub token
                        <input
                            data-initial-focus
                            type="password"
                            required
                            autoComplete="new-password"
                            value={token.data.access_token}
                            onChange={(e) => token.setData('access_token', e.target.value)}
                        />
                        <small>Use a token with write access to issues and pull requests.</small>
                    </label>
                    <FormErrors errors={token.errors} />
                    <div className="form-actions">
                        <button className="btn" type="button" onClick={closeToken}>
                            Cancel
                        </button>
                        <button
                            className="btn btn-primary"
                            disabled={token.processing || !token.data.access_token.trim()}
                        >
                            {token.processing ? 'Saving…' : 'Save token'}
                        </button>
                    </div>
                </form>
            </Dialog>
        </article>
    );
}

export default function GithubIntegrations({
    integrations,
    linkedThreads,
    webhookUrl,
    githubOAuthEnabled,
    githubReposConnected,
}: Props) {
    const { github, sidebar } = usePage<SharedPageProps>().props;
    const isOAuthEnabled = Boolean(github?.oauthEnabled ?? githubOAuthEnabled);
    const isGithubConnected = Boolean(github?.connected || githubReposConnected);

    const form = useForm({
        repo: '',
        default_channel_id: sidebar.channels[0]?.id ?? 0,
        webhook_secret: '',
        access_token: '',
        sync_issues: true,
        sync_comments: true,
        push_handoffs_only: true,
    });

    const [open, setOpen] = useState(false);

    const {
        repos,
        loading: reposLoading,
        error: reposError,
        source: reposSource,
        fetchRepos,
    } = useGithubRepos(isGithubConnected);

    const connectedSet = useMemo(() => new Set(integrations.map((intg) => intg.repo.toLowerCase())), [integrations]);

    useEffect(() => {
        if (open && isGithubConnected) {
            void fetchRepos();
        }
    }, [open, isGithubConnected, fetchRepos]);

    function close() {
        form.reset('webhook_secret', 'access_token');
        setOpen(false);
    }
    function submit(e: FormEvent) {
        e.preventDefault();
        if (form.processing) return;
        form.post('/integrations/github', {
            onSuccess: () => {
                form.reset();
                setOpen(false);
            },
        });
    }
    function disconnect() {
        if (!window.confirm('Disconnect your GitHub account from Agent Board?')) return;
        clearGithubReposCache();
        router.post('/integrations/github/disconnect?return_to=/integrations/github');
    }
    function refresh() {
        void fetchRepos(form.data.access_token.trim() || undefined, true);
    }
    const oauthUrl = '/integrations/github/connect?return_to=/integrations/github';

    return (
        <BoardLayout activeNav="github">
            <Head title="GitHub sync - Agent Board" />
            <div className="workspace-scroll">
                <div className="workspace-page">
                    <PageHeading
                        title="GitHub sync"
                        description="Turn issues and pull requests into threads and choose what goes back to GitHub."
                    >
                        <button
                            className="btn btn-primary"
                            disabled={!sidebar.channels.length}
                            onClick={() => setOpen(true)}
                        >
                            <Icon name="plus" />
                            Connect repository
                        </button>
                    </PageHeading>
                    {(isGithubConnected || isOAuthEnabled) && (
                        <div className="section-bar panel">
                            {isGithubConnected ? (
                                <>
                                    <span className="font-semibold">
                                        {github?.username
                                            ? `Connected as @${github.username}`
                                            : 'GitHub account connected'}
                                    </span>
                                    <div className="flex flex-wrap gap-2">
                                        {isOAuthEnabled && (
                                            <a href={oauthUrl} className="btn btn-sm">
                                                Reconnect
                                            </a>
                                        )}
                                        <button className="btn btn-sm btn-danger" onClick={disconnect}>
                                            Disconnect
                                        </button>
                                    </div>
                                </>
                            ) : (
                                <>
                                    <p>Connect an account to browse your repositories.</p>
                                    <a href={oauthUrl} className="btn">
                                        Connect GitHub account
                                    </a>
                                </>
                            )}
                        </div>
                    )}
                    <section>
                        <h2 className="section-heading mb-3">Repositories ({integrations.length})</h2>
                        <div className="records">
                            {integrations.length ? (
                                integrations.map((item) => <Repository integration={item} key={item.id} />)
                            ) : (
                                <EmptyState title="No repositories connected" icon="branch">
                                    <p>
                                        {sidebar.channels.length
                                            ? 'Choose a repository, its default channel and sync options to start.'
                                            : 'Create a channel before connecting a repository.'}
                                    </p>
                                </EmptyState>
                            )}
                        </div>
                    </section>
                    <details className="panel space-y-3" open={integrations.length === 0 || undefined}>
                        <summary className="section-heading">Webhook setup</summary>
                        <div className="section-bar">
                            <code className="min-w-0 break-all text-sm">{webhookUrl}</code>
                            <CopyButton text={webhookUrl} label="Copy URL" />
                        </div>
                        <p className="muted">
                            Use <code>application/json</code> and the matching secret. Subscribe to issues, pull
                            requests, issue comments, pull request reviews, review comments, workflow runs, check suites
                            and check runs.
                        </p>
                        <div className="flex flex-wrap gap-2">
                            {[
                                'issues',
                                'pull_request',
                                'issue_comment',
                                'pull_request_review',
                                'pull_request_review_comment',
                                'workflow_run',
                                'check_suite',
                                'check_run',
                            ].map((name) => (
                                <code key={name} className="rounded bg-studio-bg px-2 py-1 text-xs">
                                    {name}
                                </code>
                            ))}
                        </div>
                    </details>
                    <section>
                        <h2 className="section-heading mb-3">Linked threads ({linkedThreads.length})</h2>
                        <div className="records">
                            {!linkedThreads.length && (
                                <EmptyState title="No linked threads yet" icon="thread">
                                    <p>Connect a repository or add an issue or PR number when creating a thread.</p>
                                </EmptyState>
                            )}
                            {linkedThreads.map((t) => (
                                <Link href={`/threads/${t.id}`} className="record hover:bg-indigo-50" key={t.id}>
                                    <div className="min-w-0 flex-[1_1_18rem]">
                                        <h3 className="font-semibold">{t.title}</h3>
                                        <p className="muted mt-1">
                                            {t.github_repo}#{t.github_issue_number}
                                        </p>
                                    </div>
                                    <ThreadStatus status={t.status} />
                                    <Icon name="right" />
                                </Link>
                            ))}
                        </div>
                    </section>
                    <Dialog open={open} title="Connect repository" onClose={close} wide>
                        <form onSubmit={submit} className="form-stack">
                            <div className="field">
                                <div className="section-bar">
                                    <label htmlFor="github-repo">Repository</label>
                                    {(isGithubConnected || repos.length > 0) && (
                                        <button
                                            className="btn btn-sm"
                                            type="button"
                                            onClick={refresh}
                                            disabled={reposLoading}
                                        >
                                            {reposLoading ? 'Loading…' : 'Refresh'}
                                        </button>
                                    )}
                                </div>
                                <GithubRepoCombobox
                                    id="github-repo"
                                    required
                                    value={form.data.repo}
                                    onChange={(repo) => form.setData('repo', repo)}
                                    repos={repos}
                                    loading={reposLoading}
                                    error={reposError}
                                    disabledRepos={connectedSet}
                                    githubConnected={isGithubConnected}
                                    githubOAuthEnabled={isOAuthEnabled}
                                    returnTo="/integrations/github"
                                    onRefresh={refresh}
                                />
                                {reposSource && (
                                    <p role="status" className="muted">
                                        {repos.length} repositories from{' '}
                                        {reposSource === 'pat' ? 'token' : 'GitHub account'}
                                    </p>
                                )}
                            </div>
                            <label className="field">
                                Default channel
                                <select
                                    id="github-default-channel"
                                    value={form.data.default_channel_id}
                                    onChange={(e) => form.setData('default_channel_id', Number(e.target.value))}
                                >
                                    {sidebar.channels.map((ch) => (
                                        <option key={ch.id} value={ch.id}>
                                            #{ch.slug}
                                        </option>
                                    ))}
                                </select>
                            </label>
                            <fieldset className="space-y-2">
                                <legend className="mb-2 font-semibold">Sync options</legend>
                                {settingKeys.map((key) => (
                                    <label key={key} className="check">
                                        <input
                                            type="checkbox"
                                            checked={form.data[key]}
                                            onChange={(e) => form.setData(key, e.target.checked)}
                                        />
                                        {settings[key]}
                                    </label>
                                ))}
                                {!form.data.push_handoffs_only && (
                                    <p className="notice notice-error">
                                        Regular messages in linked threads may be shared on GitHub.
                                    </p>
                                )}
                            </fieldset>
                            <details className="form-stack">
                                <summary className="font-semibold text-studio-accent">
                                    Webhook secret and outbound token
                                </summary>
                                <label className="field">
                                    Webhook secret
                                    <input
                                        id="github-webhook-secret"
                                        type="password"
                                        autoComplete="new-password"
                                        value={form.data.webhook_secret}
                                        onChange={(e) => form.setData('webhook_secret', e.target.value)}
                                    />
                                    <small>Optional when GITHUB_WEBHOOK_SECRET is set.</small>
                                </label>
                                <label className="field">
                                    Outbound GitHub token (PAT)
                                    <input
                                        id="github-pat"
                                        type="password"
                                        autoComplete="new-password"
                                        value={form.data.access_token}
                                        onChange={(e) => form.setData('access_token', e.target.value)}
                                    />
                                    <small>Optional. Overrides GITHUB_TOKEN for this repository.</small>
                                </label>
                                {!!form.data.access_token.trim() && (
                                    <button type="button" disabled={reposLoading} className="btn" onClick={refresh}>
                                        {reposLoading ? 'Loading…' : 'Load repos'}
                                    </button>
                                )}
                            </details>
                            <FormErrors errors={form.errors} />
                            <div className="form-actions">
                                <button type="button" className="btn" onClick={close}>
                                    Cancel
                                </button>
                                <button
                                    className="btn btn-primary"
                                    disabled={
                                        form.processing ||
                                        !form.data.repo ||
                                        connectedSet.has(form.data.repo.toLowerCase())
                                    }
                                >
                                    {form.processing ? 'Connecting…' : 'Connect repository'}
                                </button>
                            </div>
                        </form>
                    </Dialog>
                </div>
            </div>
        </BoardLayout>
    );
}
