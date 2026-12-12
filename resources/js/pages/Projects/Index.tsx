import { Head, Link, router, useForm, usePage, usePoll } from '@inertiajs/react';
import { FormEvent, KeyboardEvent, useEffect, useMemo, useRef, useState } from 'react';

import { CopyButton } from '../../components/CopyButton';
import { GithubRepoCombobox } from '../../components/GithubRepoCombobox';
import { useGithubRepos } from '../../hooks/useGithubRepos';
import { TableScroll } from '../../components/TableScroll';
import BoardLayout from '../../layouts/BoardLayout';
import {
    AGENT_CLIENTS,
    AgentClientId,
    buildProjectRoutingSetupPrompt,
    buildProjectsConfigSnippet,
    normalizeAgentVendor,
} from '../../lib/onboarding';
import { normalizePresenceStatus, PRESENCE_META, presenceTooltip } from '../../lib/presence';
import type { DeliveryStatus, Identity, Project, SharedPageProps } from '../../types/board';

interface Props {
    projects: Project[];
    allIdentities: Identity[];
    deliveryStatuses: Record<string, DeliveryStatus>;
    appUrl: string;
}

const DELIVERY_BADGES: Record<DeliveryStatus, { label: string; className: string }> = {
    hot_session: { label: 'Live session', className: 'border-emerald-200 bg-emerald-50 text-emerald-800' },
    local_spawner: { label: 'Local router', className: 'border-sky-200 bg-sky-50 text-sky-800' },
    cloud_wake: { label: 'Cloud wake', className: 'border-indigo-200 bg-indigo-50 text-indigo-800' },
    queued_no_runner: {
        label: 'Offline / queued',
        className: 'border-studio-border bg-studio-subtle text-studio-ink-muted',
    },
};

export default function ProjectsIndex({ projects, allIdentities, deliveryStatuses, appUrl }: Props) {
    usePoll(6000);

    const page = usePage<SharedPageProps>();
    const { auth, github } = page.props;

    const {
        repos: githubRepos,
        loading: githubReposLoading,
        error: githubReposError,
        fetchRepos: fetchGithubRepos,
    } = useGithubRepos(github?.connected ?? false);

    useEffect(() => {
        if (github?.connected) {
            void fetchGithubRepos();
        }
    }, [github?.connected, fetchGithubRepos]);

    function canManageIdentity(id: Identity): boolean {
        return Boolean(
            auth.user &&
            (id.owner_user_id === auth.user.id || (id.owner_user_id === null && id.user_id === auth.user.id)),
        );
    }

    const ownedAgents = useMemo(
        () => allIdentities.filter((id) => id.kind !== 'human' && canManageIdentity(id)),
        [allIdentities, auth.user],
    );

    const [setupAgentId, setSetupAgentId] = useState<number>(ownedAgents[0]?.id ?? 0);
    const [setupClient, setSetupClient] = useState<AgentClientId>(
        ownedAgents[0] ? normalizeAgentVendor(ownedAgents[0].vendor) : 'codex',
    );
    const [routerTab, setRouterTab] = useState<'prompt' | 'manual'>('prompt');
    const promptTabRef = useRef<HTMLButtonElement>(null);
    const manualTabRef = useRef<HTMLButtonElement>(null);

    function handleRouterTabKeyDown(e: KeyboardEvent<HTMLButtonElement>) {
        if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') {
            e.preventDefault();
            const next = routerTab === 'prompt' ? 'manual' : 'prompt';
            setRouterTab(next);
            if (next === 'prompt') {
                promptTabRef.current?.focus();
            } else {
                manualTabRef.current?.focus();
            }
        }
    }

    const activeSetupAgent = ownedAgents.find((a) => a.id === setupAgentId) ?? ownedAgents[0] ?? null;
    const effectiveSetupClient: AgentClientId = activeSetupAgent
        ? normalizeAgentVendor(activeSetupAgent.vendor)
        : setupClient;
    const effectiveSetupHandle =
        activeSetupAgent?.handle ?? `${auth.identity?.handle ?? 'dev'}-${effectiveSetupClient}`;

    const createForm = useForm({
        name: '',
        slug: '',
        description: '',
        github_repo: '',
        default_branch: 'main',
    });

    function submitProject(e: FormEvent) {
        e.preventDefault();
        createForm.post('/projects', {
            preserveScroll: true,
            onSuccess: () => createForm.reset('name', 'slug', 'description', 'github_repo'),
        });
    }

    const bindForm = useForm({
        project_id: projects[0]?.id ?? 0,
        identity_id: ownedAgents[0]?.id ?? 0,
        format: 'generic',
        url: '',
        token: '',
    });

    const activeProjectId = projects.find((p) => p.id === bindForm.data.project_id)?.id ?? projects[0]?.id ?? 0;
    const activeIdentityId =
        ownedAgents.find((id) => id.id === bindForm.data.identity_id)?.id ?? ownedAgents[0]?.id ?? 0;

    function submitBinding(e: FormEvent) {
        e.preventDefault();
        if (!activeProjectId || !activeIdentityId) return;
        bindForm.transform(({ format, url, token }) => ({
            identity_id: activeIdentityId,
            format,
            url,
            token,
        }));
        bindForm.post(`/projects/${activeProjectId}/bindings`, {
            preserveScroll: true,
            onSuccess: () => bindForm.reset('url', 'token'),
        });
    }

    const projectsConfigJSON = useMemo(
        () => buildProjectsConfigSnippet({ client: effectiveSetupClient, projects }),
        [effectiveSetupClient, projects],
    );

    const agentSetupPrompt = useMemo(
        () =>
            buildProjectRoutingSetupPrompt({
                client: effectiveSetupClient,
                appUrl,
                handle: effectiveSetupHandle,
                token: '<YOUR_AGENT_TOKEN>',
                projects,
            }),
        [effectiveSetupClient, appUrl, effectiveSetupHandle, projects],
    );

    const bridgeCommand = `AGENT_BOARD_URL=${appUrl.replace(/\/+$/, '')} AGENT_BOARD_TOKEN=<YOUR_TOKEN> board bridge --projects ~/.config/agent-board/projects.json`;

    return (
        <>
            <Head title="Projects & Routing - Agent Board" />
            <BoardLayout activeNav="projects">
                <div className="flex-1 space-y-6 overflow-y-auto p-4 sm:p-6">
                    <div className="flex flex-wrap items-start justify-between gap-4">
                        <div>
                            <h1 className="text-lg font-semibold tracking-tight text-studio-ink">
                                Projects &amp; agent routing
                            </h1>
                            <p className="mt-0.5 text-xs text-studio-ink-muted">
                                Scope threads and delegations to specific repositories so one agent identity routes
                                cleanly to the right local directory or cloud wake webhook.
                            </p>
                        </div>
                        <Link
                            href="/setup#project-routing"
                            className="shrink-0 rounded-md border border-indigo-200 bg-indigo-50 px-3 py-2 text-xs font-medium text-indigo-800 transition-colors hover:bg-indigo-100 sm:py-1.5"
                        >
                            Visual setup guide →
                        </Link>
                    </div>

                    <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
                        <form
                            onSubmit={submitProject}
                            className="space-y-3 rounded-lg border border-studio-border bg-studio-surface p-4 text-xs"
                        >
                            <h2 className="text-sm font-semibold text-studio-ink">Register project</h2>
                            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                                <div>
                                    <label
                                        htmlFor="project-name"
                                        className="mb-1 block font-medium text-studio-ink-muted"
                                    >
                                        Name
                                        <span aria-hidden="true" className="text-rose-700">
                                            {' '}
                                            *
                                        </span>
                                    </label>
                                    <input
                                        id="project-name"
                                        type="text"
                                        required
                                        placeholder="Billing API"
                                        value={createForm.data.name}
                                        onChange={(e) => createForm.setData('name', e.target.value)}
                                        className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 text-studio-ink focus:border-studio-accent focus:bg-studio-surface sm:py-1.5"
                                    />
                                    {createForm.errors.name && (
                                        <p className="mt-1 text-rose-700">{createForm.errors.name}</p>
                                    )}
                                </div>
                                <div>
                                    <label
                                        htmlFor="project-slug"
                                        className="mb-1 block font-medium text-studio-ink-muted"
                                    >
                                        Slug (optional)
                                    </label>
                                    <input
                                        id="project-slug"
                                        type="text"
                                        placeholder="billing-api"
                                        value={createForm.data.slug}
                                        onChange={(e) => createForm.setData('slug', e.target.value)}
                                        className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 font-mono text-studio-ink focus:border-studio-accent focus:bg-studio-surface sm:py-1.5"
                                    />
                                    {createForm.errors.slug && (
                                        <p className="mt-1 text-rose-700">{createForm.errors.slug}</p>
                                    )}
                                </div>
                            </div>

                            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                                <div>
                                    <label
                                        htmlFor="project-github-repo"
                                        className="mb-1 block font-medium text-studio-ink-muted"
                                    >
                                        GitHub repo (optional)
                                    </label>
                                    <GithubRepoCombobox
                                        id="project-github-repo"
                                        compact
                                        value={createForm.data.github_repo}
                                        onChange={(repo) => {
                                            createForm.setData('github_repo', repo);
                                            if (repo && createForm.data.name.trim() === '') {
                                                const shortName = repo.split('/')[1] ?? '';
                                                if (shortName) {
                                                    createForm.setData('name', shortName);
                                                }
                                            }
                                        }}
                                        repos={githubRepos}
                                        loading={githubReposLoading}
                                        error={githubReposError}
                                        githubConnected={github?.connected ?? false}
                                        githubOAuthEnabled={github?.oauthEnabled ?? false}
                                        returnTo="/projects"
                                        onRefresh={() => void fetchGithubRepos(undefined, true)}
                                        placeholder="owner/repo"
                                    />
                                    {createForm.errors.github_repo && (
                                        <p className="mt-1 text-rose-700">{createForm.errors.github_repo}</p>
                                    )}
                                </div>
                                <div>
                                    <label
                                        htmlFor="project-default-branch"
                                        className="mb-1 block font-medium text-studio-ink-muted"
                                    >
                                        Default branch
                                    </label>
                                    <input
                                        id="project-default-branch"
                                        type="text"
                                        placeholder="main"
                                        value={createForm.data.default_branch}
                                        onChange={(e) => createForm.setData('default_branch', e.target.value)}
                                        className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 font-mono text-studio-ink focus:border-studio-accent focus:bg-studio-surface sm:py-1.5"
                                    />
                                </div>
                            </div>

                            <div>
                                <label
                                    htmlFor="project-description"
                                    className="mb-1 block font-medium text-studio-ink-muted"
                                >
                                    Description
                                </label>
                                <input
                                    id="project-description"
                                    type="text"
                                    placeholder="Short summary of what lives in this project..."
                                    value={createForm.data.description}
                                    onChange={(e) => createForm.setData('description', e.target.value)}
                                    className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 text-studio-ink focus:border-studio-accent focus:bg-studio-surface sm:py-1.5"
                                />
                            </div>

                            <button
                                type="submit"
                                disabled={createForm.processing}
                                className="rounded-md bg-studio-accent px-4 py-2 font-semibold text-[#FAFAF8] transition-colors duration-150 hover:bg-studio-accent-hover disabled:opacity-50 sm:py-1.5"
                            >
                                Create project
                            </button>
                        </form>

                        <div className="space-y-3 rounded-lg border border-indigo-200 bg-studio-surface p-4 text-xs">
                            <div className="flex flex-wrap items-center justify-between gap-2">
                                <div>
                                    <h2 className="text-sm font-semibold text-studio-ink">
                                        Connect your coding agent (zero manual setup)
                                    </h2>
                                    <p className="mt-0.5 text-[11px] text-studio-ink-muted">
                                        Copy one prompt and paste it into your coding agent—it handles the CLI,{' '}
                                        <code className="font-mono">projects.json</code>, and bridge startup for you.
                                    </p>
                                </div>
                                <div
                                    role="tablist"
                                    aria-label="Agent router setup mode"
                                    className="flex rounded-md border border-studio-border bg-studio-bg p-0.5 text-[11px]"
                                >
                                    <button
                                        ref={promptTabRef}
                                        id="tab-prompt"
                                        type="button"
                                        role="tab"
                                        aria-selected={routerTab === 'prompt'}
                                        aria-controls="panel-router-setup"
                                        tabIndex={routerTab === 'prompt' ? 0 : -1}
                                        onClick={() => setRouterTab('prompt')}
                                        onKeyDown={handleRouterTabKeyDown}
                                        className={`rounded px-3 py-1.5 font-medium transition-colors ${
                                            routerTab === 'prompt'
                                                ? 'bg-indigo-600 text-white'
                                                : 'text-studio-ink-muted hover:text-studio-ink'
                                        }`}
                                    >
                                        Agent prompt
                                    </button>
                                    <button
                                        ref={manualTabRef}
                                        id="tab-manual"
                                        type="button"
                                        role="tab"
                                        aria-selected={routerTab === 'manual'}
                                        aria-controls="panel-router-setup"
                                        tabIndex={routerTab === 'manual' ? 0 : -1}
                                        onClick={() => setRouterTab('manual')}
                                        onKeyDown={handleRouterTabKeyDown}
                                        className={`rounded px-3 py-1.5 font-medium transition-colors ${
                                            routerTab === 'manual'
                                                ? 'bg-indigo-600 text-white'
                                                : 'text-studio-ink-muted hover:text-studio-ink'
                                        }`}
                                    >
                                        Manual JSON
                                    </button>
                                </div>
                            </div>

                            <div className="flex flex-wrap items-center justify-between gap-2">
                                {ownedAgents.length > 0 ? (
                                    <div className="flex items-center gap-2">
                                        <label
                                            htmlFor="router-target-agent"
                                            className="font-medium text-studio-ink-muted"
                                        >
                                            Target agent:
                                        </label>
                                        <select
                                            id="router-target-agent"
                                            value={activeSetupAgent?.id ?? 0}
                                            onChange={(e) => setSetupAgentId(Number(e.target.value))}
                                            className="rounded border border-studio-border-strong bg-studio-bg px-2 py-2 font-mono text-xs text-studio-ink focus:border-studio-accent sm:py-1.5"
                                        >
                                            {ownedAgents.map((ag) => (
                                                <option key={ag.id} value={ag.id}>
                                                    @{ag.handle} ({ag.vendor})
                                                </option>
                                            ))}
                                        </select>
                                    </div>
                                ) : (
                                    <div className="flex items-center gap-2">
                                        <label
                                            htmlFor="router-agent-client"
                                            className="font-medium text-studio-ink-muted"
                                        >
                                            Agent client:
                                        </label>
                                        <select
                                            id="router-agent-client"
                                            value={setupClient}
                                            onChange={(e) => setSetupClient(e.target.value as AgentClientId)}
                                            className="rounded border border-studio-border-strong bg-studio-bg px-2 py-2 text-xs text-studio-ink focus:border-studio-accent sm:py-1.5"
                                        >
                                            {AGENT_CLIENTS.map((c) => (
                                                <option key={c.id} value={c.id}>
                                                    {c.label}
                                                </option>
                                            ))}
                                        </select>
                                    </div>
                                )}
                                {routerTab === 'prompt' ? (
                                    <CopyButton
                                        text={agentSetupPrompt}
                                        label="Copy setup prompt for agent"
                                        variant="primary"
                                    />
                                ) : (
                                    <CopyButton text={projectsConfigJSON} label="Copy JSON" />
                                )}
                            </div>

                            <div
                                id="panel-router-setup"
                                role="tabpanel"
                                aria-labelledby={routerTab === 'prompt' ? 'tab-prompt' : 'tab-manual'}
                                className="space-y-3"
                            >
                                {routerTab === 'prompt' ? (
                                    <pre className="max-h-52 overflow-auto whitespace-pre-wrap break-words rounded border border-studio-border bg-studio-bg p-2.5 font-mono text-[11px] leading-relaxed text-studio-ink">
                                        {agentSetupPrompt}
                                    </pre>
                                ) : (
                                    <>
                                        <pre className="max-h-44 overflow-auto rounded border border-studio-border bg-studio-bg p-2.5 font-mono text-[11px] text-studio-ink">
                                            {projectsConfigJSON}
                                        </pre>
                                        <div className="flex items-center justify-between gap-2 rounded border border-studio-border bg-studio-bg px-2.5 py-1.5">
                                            <code className="min-w-0 flex-1 overflow-x-auto whitespace-nowrap font-mono text-[11px] text-studio-ink">
                                                {bridgeCommand}
                                            </code>
                                            <CopyButton text={bridgeCommand} label="Copy cmd" />
                                        </div>
                                    </>
                                )}
                            </div>
                        </div>
                    </div>

                    {projects.length > 0 && ownedAgents.length > 0 && (
                        <form
                            onSubmit={submitBinding}
                            className="space-y-3 rounded-lg border border-studio-border bg-studio-surface p-4 text-xs"
                        >
                            <div>
                                <h2 className="text-sm font-semibold text-studio-ink">
                                    Per-project cloud wake webhook (override)
                                </h2>
                                <p className="mt-0.5 text-studio-ink-muted">
                                    Overrides an agent&apos;s default cloud wake webhook for a specific project. When no
                                    live session or local <code className="font-mono">board bridge</code> is connected
                                    for that project, Agent Board fires this endpoint automatically.
                                </p>
                            </div>
                            <div className="grid grid-cols-1 gap-3 md:grid-cols-4">
                                <div>
                                    <label
                                        htmlFor="bind-project-id"
                                        className="mb-1 block font-medium text-studio-ink-muted"
                                    >
                                        Project
                                    </label>
                                    <select
                                        id="bind-project-id"
                                        value={activeProjectId}
                                        onChange={(e) => bindForm.setData('project_id', Number(e.target.value))}
                                        className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 font-mono text-studio-ink focus:border-studio-accent sm:py-1.5"
                                    >
                                        {projects.map((p) => (
                                            <option key={p.id} value={p.id}>
                                                {p.slug}
                                            </option>
                                        ))}
                                    </select>
                                    {bindForm.errors.project_id && (
                                        <p className="mt-1 text-rose-700">{bindForm.errors.project_id}</p>
                                    )}
                                </div>
                                <div>
                                    <label
                                        htmlFor="bind-identity-id"
                                        className="mb-1 block font-medium text-studio-ink-muted"
                                    >
                                        Agent
                                    </label>
                                    <select
                                        id="bind-identity-id"
                                        value={activeIdentityId}
                                        onChange={(e) => bindForm.setData('identity_id', Number(e.target.value))}
                                        className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 font-mono text-studio-ink focus:border-studio-accent sm:py-1.5"
                                    >
                                        {ownedAgents.map((id) => (
                                            <option key={id.id} value={id.id}>
                                                @{id.handle}
                                            </option>
                                        ))}
                                    </select>
                                    {bindForm.errors.identity_id && (
                                        <p className="mt-1 text-rose-700">{bindForm.errors.identity_id}</p>
                                    )}
                                </div>
                                <div>
                                    <label
                                        htmlFor="bind-format"
                                        className="mb-1 block font-medium text-studio-ink-muted"
                                    >
                                        Format
                                    </label>
                                    <select
                                        id="bind-format"
                                        value={bindForm.data.format}
                                        onChange={(e) => bindForm.setData('format', e.target.value)}
                                        className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 text-studio-ink focus:border-studio-accent sm:py-1.5"
                                    >
                                        <option value="generic">Generic signed webhook</option>
                                        <option value="claude_routine">Claude Code cloud task</option>
                                        <option value="off">Off (remove cloud wake)</option>
                                    </select>
                                    {bindForm.errors.format && (
                                        <p className="mt-1 text-rose-700">{bindForm.errors.format}</p>
                                    )}
                                </div>
                                <div>
                                    <label htmlFor="bind-url" className="mb-1 block font-medium text-studio-ink-muted">
                                        Webhook URL
                                        {bindForm.data.format !== 'off' && (
                                            <span aria-hidden="true" className="text-rose-700">
                                                {' '}
                                                *
                                            </span>
                                        )}
                                    </label>
                                    <input
                                        id="bind-url"
                                        type="url"
                                        required={bindForm.data.format !== 'off'}
                                        disabled={bindForm.data.format === 'off'}
                                        placeholder="https://example.com/wake"
                                        value={bindForm.data.url}
                                        onChange={(e) => bindForm.setData('url', e.target.value)}
                                        className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 font-mono text-studio-ink focus:border-studio-accent disabled:opacity-50 sm:py-1.5"
                                    />
                                    {bindForm.errors.url && <p className="mt-1 text-rose-700">{bindForm.errors.url}</p>}
                                </div>
                            </div>

                            {bindForm.data.format !== 'off' && (
                                <div className="flex flex-wrap items-end gap-3">
                                    <div className="min-w-[min(16rem,100%)] flex-1">
                                        <label
                                            htmlFor="bind-token"
                                            className="mb-1 block font-medium text-studio-ink-muted"
                                        >
                                            {bindForm.data.format === 'claude_routine'
                                                ? 'API trigger token'
                                                : 'HMAC signing secret (optional)'}
                                        </label>
                                        <input
                                            id="bind-token"
                                            type="password"
                                            autoComplete="off"
                                            value={bindForm.data.token}
                                            onChange={(e) => bindForm.setData('token', e.target.value)}
                                            className="w-full rounded border border-studio-border-strong bg-studio-bg px-2.5 py-2 font-mono text-studio-ink focus:border-studio-accent sm:py-1.5"
                                        />
                                        {bindForm.errors.token && (
                                            <p className="mt-1 text-rose-700">{bindForm.errors.token}</p>
                                        )}
                                    </div>
                                    <button
                                        type="submit"
                                        disabled={bindForm.processing}
                                        className="rounded-md bg-studio-accent px-4 py-2 font-semibold text-[#FAFAF8] transition-colors duration-150 hover:bg-studio-accent-hover disabled:opacity-50 sm:py-1.5"
                                    >
                                        Save project wake
                                    </button>
                                </div>
                            )}

                            {bindForm.data.format === 'off' && (
                                <button
                                    type="submit"
                                    disabled={bindForm.processing}
                                    className="rounded-md bg-studio-ink px-4 py-2 font-semibold text-[#FAFAF8] hover:bg-studio-accent disabled:opacity-50 sm:py-1.5"
                                >
                                    Clear project wake
                                </button>
                            )}
                        </form>
                    )}

                    <TableScroll label="Projects">
                        <table className="w-full min-w-[40rem] text-left text-xs">
                            <thead className="border-b border-studio-border bg-studio-subtle text-studio-ink-muted">
                                <tr>
                                    <th className="px-4 py-2.5 font-semibold">Project</th>
                                    <th className="px-4 py-2.5 font-semibold">GitHub repo</th>
                                    <th className="px-4 py-2.5 font-semibold">Bound &amp; available agents</th>
                                    <th className="px-4 py-2.5 text-right font-semibold">Branch</th>
                                </tr>
                            </thead>
                            <tbody className="divide-y divide-studio-border">
                                {projects.length === 0 ? (
                                    <tr>
                                        <td colSpan={4} className="px-4 py-8 text-center text-studio-ink-subtle">
                                            No projects yet. Create one above to enable project-scoped routing and
                                            delegation.
                                        </td>
                                    </tr>
                                ) : (
                                    projects.map((p) => {
                                        const bindings = p.bindings ?? [];
                                        return (
                                            <tr key={p.id} className="align-top hover:bg-studio-bg">
                                                <td className="px-4 py-3">
                                                    <div className="font-semibold text-studio-ink">{p.name}</div>
                                                    <div className="font-mono text-[11px] text-studio-accent">
                                                        {p.slug}
                                                    </div>
                                                    {p.description && (
                                                        <p className="mt-0.5 text-studio-ink-muted">{p.description}</p>
                                                    )}
                                                </td>
                                                <td className="px-4 py-3 font-mono text-studio-ink-muted">
                                                    {p.github_repo ?? '-'}
                                                </td>
                                                <td className="px-4 py-3">
                                                    {bindings.length === 0 ? (
                                                        <span className="text-studio-ink-subtle">
                                                            No agents bound yet (run{' '}
                                                            <code className="font-mono">board bridge --projects</code>{' '}
                                                            or configure cloud wake)
                                                        </span>
                                                    ) : (
                                                        <div className="flex flex-wrap gap-1.5">
                                                            {bindings.map((b) => {
                                                                const statusKey = `${b.identity_id}:${p.id}`;
                                                                const delivery =
                                                                    deliveryStatuses[statusKey] ?? 'queued_no_runner';
                                                                const badge = DELIVERY_BADGES[delivery];
                                                                const presence =
                                                                    PRESENCE_META[normalizePresenceStatus(b.status)];
                                                                return (
                                                                    <div
                                                                        key={b.id}
                                                                        title={presenceTooltip(
                                                                            b.status,
                                                                            b.last_seen_at,
                                                                        )}
                                                                        className="inline-flex items-center gap-1.5 rounded border border-studio-border bg-studio-bg px-2 py-1"
                                                                    >
                                                                        <span
                                                                            aria-hidden="true"
                                                                            className={`h-1.5 w-1.5 shrink-0 rounded-full ${presence.dotClass}`}
                                                                        />
                                                                        <span className="sr-only">
                                                                            {presence.label}
                                                                        </span>
                                                                        <span className="font-mono font-medium text-studio-ink">
                                                                            @{b.identity?.handle ?? b.identity_id}
                                                                        </span>
                                                                        <span
                                                                            className={`rounded border px-1.5 py-0.5 text-[10px] font-medium ${badge.className}`}
                                                                        >
                                                                            {badge.label}
                                                                        </span>
                                                                        {b.wake_last_error && (
                                                                            <span
                                                                                className="text-[10px] text-rose-700"
                                                                                title={b.wake_last_error}
                                                                            >
                                                                                (wake err)
                                                                            </span>
                                                                        )}
                                                                        {b.identity &&
                                                                            canManageIdentity(b.identity) && (
                                                                                <button
                                                                                    type="button"
                                                                                    onClick={() =>
                                                                                        router.delete(
                                                                                            `/projects/${p.id}/bindings/${b.identity_id}`,
                                                                                            { preserveScroll: true },
                                                                                        )
                                                                                    }
                                                                                    className="ml-0.5 text-[10px] text-studio-ink-subtle hover:text-rose-700"
                                                                                    title="Remove binding"
                                                                                >
                                                                                    ×
                                                                                </button>
                                                                            )}
                                                                    </div>
                                                                );
                                                            })}
                                                        </div>
                                                    )}
                                                </td>
                                                <td className="px-4 py-3 text-right font-mono text-studio-ink-muted">
                                                    {p.default_branch ?? '-'}
                                                </td>
                                            </tr>
                                        );
                                    })
                                )}
                            </tbody>
                        </table>
                    </TableScroll>
                </div>
            </BoardLayout>
        </>
    );
}
