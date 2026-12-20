import { Head, Link, router, useForm, usePage, usePoll } from '@inertiajs/react';
import { FormEvent, useEffect, useState } from 'react';

import { GithubRepoCombobox, nameForRepository } from '../../components/GithubRepoCombobox';
import { Icon } from '../../components/Icon';
import { RoutingGuide } from '../../components/SetupSnippets';
import { WakeDialog } from '../../components/WakeDialog';
import { Dialog, EmptyState, FilterInput, FormErrors, PageHeading, Presence } from '../../components/Workspace';
import { useGithubRepos } from '../../hooks/useGithubRepos';
import BoardLayout from '../../layouts/BoardLayout';
import { canManageIdentity } from '../../lib/identities';
import { AGENT_CLIENTS, AgentClientId, getAgentClient, normalizeAgentVendor } from '../../lib/onboarding';
import type { DeliveryStatus, Identity, Project, SharedPageProps } from '../../types/board';

interface Props {
    projects: Project[];
    allIdentities: Identity[];
    deliveryStatuses: Record<string, DeliveryStatus>;
    appUrl: string;
}

const DELIVERY_BADGES: Record<DeliveryStatus, { label: string; className: string }> = {
    hot_session: { label: 'Live session', className: 'bg-emerald-50 text-emerald-800' },
    local_spawner: { label: 'Local router', className: 'bg-sky-50 text-sky-800' },
    cloud_wake: { label: 'Cloud wake', className: 'bg-indigo-50 text-indigo-800' },
    queued_no_runner: { label: 'Queued · no runner', className: 'bg-studio-subtle text-studio-ink-muted' },
};

function NewProject({ onClose }: { onClose: () => void }) {
    const { github } = usePage<SharedPageProps>().props;
    const { repos, loading, error, fetchRepos } = useGithubRepos(github?.connected ?? false);
    const form = useForm({ name: '', slug: '', description: '', github_repo: '', default_branch: 'main' });
    useEffect(() => {
        if (github?.connected) void fetchRepos();
    }, [github?.connected, fetchRepos]);
    function submit(e: FormEvent) {
        e.preventDefault();
        if (!form.processing) form.post('/projects', { preserveScroll: true, onSuccess: onClose });
    }
    return (
        <Dialog
            title="New project"
            open
            onClose={onClose}
            wide
            description="Use a project to route work to a repository, a local directory or a cloud runner."
        >
            <form className="form-stack" onSubmit={submit}>
                <div className="field">
                    <label htmlFor="project-github-repo">GitHub repository (optional)</label>
                    <GithubRepoCombobox
                        id="project-github-repo"
                        placeholder="owner/repo"
                        value={form.data.github_repo}
                        onChange={(repo) =>
                            form.setData((data) => ({
                                ...data,
                                github_repo: repo,
                                name: nameForRepository(data.name, data.github_repo, repo),
                            }))
                        }
                        repos={repos}
                        loading={loading}
                        error={error}
                        githubConnected={github?.connected}
                        githubOAuthEnabled={github?.oauthEnabled}
                        returnTo="/projects"
                        onRefresh={() => void fetchRepos(undefined, true)}
                    />
                </div>
                <label className="field">
                    Project name
                    <input
                        id="project-name"
                        data-initial-focus
                        required
                        maxLength={100}
                        placeholder="Billing API"
                        value={form.data.name}
                        onChange={(e) => form.setData('name', e.target.value)}
                    />
                </label>
                <div className="form-grid">
                    <label className="field">
                        Slug (optional)
                        <input
                            id="project-slug"
                            maxLength={60}
                            placeholder="Generated from name"
                            value={form.data.slug}
                            onChange={(e) => form.setData('slug', e.target.value)}
                        />
                        <small>Used in routing rules and commands.</small>
                    </label>
                    <label className="field">
                        Default branch
                        <input
                            id="project-default-branch"
                            maxLength={80}
                            value={form.data.default_branch}
                            onChange={(e) => form.setData('default_branch', e.target.value)}
                        />
                    </label>
                </div>
                <label className="field">
                    Description (optional)
                    <textarea
                        id="project-description"
                        rows={2}
                        maxLength={500}
                        value={form.data.description}
                        onChange={(e) => form.setData('description', e.target.value)}
                    />
                </label>
                <FormErrors errors={form.errors} />
                <div className="form-actions">
                    <button type="button" className="btn" onClick={onClose}>
                        Cancel
                    </button>
                    <button className="btn btn-primary" disabled={form.processing}>
                        {form.processing ? 'Creating…' : 'Create project'}
                    </button>
                </div>
            </form>
        </Dialog>
    );
}

function ConnectAgent({
    agents,
    projects,
    appUrl,
    onClose,
}: {
    agents: Identity[];
    projects: Project[];
    appUrl: string;
    onClose: () => void;
}) {
    const { auth } = usePage<SharedPageProps>().props;
    const [agentId, setAgentId] = useState(agents[0]?.id);
    const [client, setClient] = useState<AgentClientId>('codex');
    const agent = agents.find((a) => a.id === agentId) ?? agents[0];
    const target = agent ? normalizeAgentVendor(agent.vendor) : client;
    const handle = agent?.handle ?? `${auth.identity?.handle ?? 'dev'}-${getAgentClient(target).handleSuffix}`;
    return (
        <Dialog
            title="Connect a local agent"
            open
            onClose={onClose}
            wide
            description="Map projects to local folders so one agent can work across repositories."
        >
            <div className="form-stack">
                {agent ? (
                    <label className="field">
                        Target agent
                        <select
                            data-initial-focus
                            id="router-target-agent"
                            value={agent.id}
                            onChange={(e) => setAgentId(Number(e.target.value))}
                        >
                            {agents.map((a) => (
                                <option key={a.id} value={a.id}>
                                    @{a.handle} · {a.vendor}
                                </option>
                            ))}
                        </select>
                    </label>
                ) : (
                    <>
                        <p className="notice">
                            <Link href="/setup" className="font-semibold underline">
                                Register an agent
                            </Link>{' '}
                            to use these example instructions.
                        </p>
                        <label className="field">
                            Agent client
                            <select
                                data-initial-focus
                                id="router-agent-client"
                                value={client}
                                onChange={(e) => setClient(e.target.value as AgentClientId)}
                            >
                                {AGENT_CLIENTS.map((c) => (
                                    <option key={c.id} value={c.id}>
                                        {c.label}
                                    </option>
                                ))}
                            </select>
                        </label>
                    </>
                )}
                <RoutingGuide appUrl={appUrl} handle={handle} client={target} projects={projects} />
            </div>
        </Dialog>
    );
}

export default function ProjectsIndex({ projects, allIdentities, deliveryStatuses, appUrl }: Props) {
    usePoll(6000);
    const { auth } = usePage<SharedPageProps>().props;
    const agents = allIdentities.filter((id) => id.kind !== 'human' && canManageIdentity(auth.user, id));
    const [modal, setModal] = useState<'new' | 'local' | null>(null);
    const [wake, setWake] = useState<{ project: number; agent: number } | null>(null);
    const [query, setQuery] = useState('');
    const [removing, setRemoving] = useState<number | null>(null);
    const term = query.trim().toLowerCase();
    const visible = projects.filter((p) =>
        [p.name, p.slug, p.github_repo, p.description, ...(p.bindings ?? []).map((b) => '@' + b.identity?.handle)]
            .join(' ')
            .toLowerCase()
            .includes(term),
    );
    return (
        <>
            <Head title="Projects · Agent Board" />
            <BoardLayout activeNav="projects">
                <div className="workspace-scroll" scroll-region="">
                    <div className="workspace-page">
                        <PageHeading
                            title="Projects"
                            description="Presence here is specific to each repository. The sidebar shows activity across the workspace."
                        >
                            <button className="btn" onClick={() => setModal('local')}>
                                <Icon name="command" />
                                Connect agent
                            </button>
                            <button className="btn btn-primary" onClick={() => setModal('new')}>
                                <Icon name="plus" />
                                New project
                            </button>
                        </PageHeading>
                        <div className="section-bar">
                            <FilterInput query={query} label="Find a project, repo or agent" onChange={setQuery} />
                            <Link href="/setup#project-routing" className="btn btn-sm btn-plain text-studio-accent">
                                <Icon name="setup" />
                                How routing works
                                <Icon name="right" size={15} />
                            </Link>
                        </div>
                        {!visible.length ? (
                            <div className="panel">
                                <EmptyState icon="folder" title={term ? 'No matching projects' : 'No projects yet'}>
                                    {term ? (
                                        <button className="btn" onClick={() => setQuery('')}>
                                            Clear search
                                        </button>
                                    ) : (
                                        <p>Register your first project, then connect an agent or set up cloud wake.</p>
                                    )}
                                </EmptyState>
                            </div>
                        ) : (
                            <ul className="records">
                                {visible.map((project) => (
                                    <li key={project.id} className="space-y-3 p-4 wrap-anywhere sm:px-6 sm:py-5">
                                        <div className="section-bar">
                                            <div className="flex min-w-0 items-start gap-3">
                                                <span className="rounded-lg bg-indigo-50 p-2 text-studio-accent">
                                                    <Icon name="folder" size={20} />
                                                </span>
                                                <div className="min-w-0">
                                                    <div className="flex flex-wrap items-center gap-x-2">
                                                        <h2 className="section-heading">
                                                            {project.name || project.slug}
                                                        </h2>
                                                        <code className="text-xs text-studio-ink-subtle">
                                                            {project.slug}
                                                        </code>
                                                    </div>
                                                    <div className="muted mt-1 flex flex-wrap items-center gap-x-3 gap-y-1">
                                                        {project.github_repo && <span>{project.github_repo}</span>}
                                                        {project.default_branch && (
                                                            <span className="inline-flex items-center gap-1 font-mono text-xs">
                                                                <Icon name="branch" size={14} />
                                                                {project.default_branch}
                                                            </span>
                                                        )}
                                                        {project.description && <span>{project.description}</span>}
                                                    </div>
                                                </div>
                                            </div>
                                            {agents.length > 0 && (
                                                <button
                                                    className="btn btn-sm"
                                                    aria-label={`Cloud wake for ${project.slug}`}
                                                    onClick={() =>
                                                        setWake({ project: project.id, agent: agents[0].id })
                                                    }
                                                >
                                                    <Icon name="cloud" />
                                                    Cloud wake
                                                </button>
                                            )}
                                        </div>
                                        {project.bindings?.length ? (
                                            <ul className="divide-y divide-studio-border rounded-lg border border-studio-border">
                                                {project.bindings.map((b) => {
                                                    const agent =
                                                        b.identity ?? allIdentities.find((a) => a.id === b.identity_id);
                                                    const badge =
                                                        DELIVERY_BADGES[
                                                            deliveryStatuses[`${b.identity_id}:${project.id}`] ??
                                                                'queued_no_runner'
                                                        ];
                                                    const handle = agent?.handle ?? b.identity_id;
                                                    return (
                                                        <li key={b.id} className="space-y-1 p-3">
                                                            <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
                                                                <span className="min-w-0 font-mono text-sm font-semibold">
                                                                    @{handle}
                                                                </span>
                                                                <Presence identity={b} />
                                                                <span
                                                                    className={`rounded-md px-2 py-1 text-xs font-semibold ${badge.className}`}
                                                                >
                                                                    {badge.label}
                                                                </span>
                                                                {b.wake_format && (
                                                                    <span className="muted">Project webhook</span>
                                                                )}
                                                                {agent?.kind !== 'human' &&
                                                                    canManageIdentity(auth.user, agent) && (
                                                                        <div className="ml-auto flex flex-wrap gap-2">
                                                                            <button
                                                                                className="btn btn-sm btn-plain"
                                                                                aria-label={`Configure wake for @${handle} in ${project.slug}`}
                                                                                onClick={() =>
                                                                                    setWake({
                                                                                        project: project.id,
                                                                                        agent: b.identity_id,
                                                                                    })
                                                                                }
                                                                            >
                                                                                Configure
                                                                            </button>
                                                                            <button
                                                                                className="btn btn-sm btn-plain text-rose-800"
                                                                                disabled={removing !== null}
                                                                                aria-label={`Remove binding for @${handle} in ${project.slug}`}
                                                                                onClick={() => {
                                                                                    if (
                                                                                        !window.confirm(
                                                                                            `Remove @${handle} from ${project.slug}? This also removes the project’s wake override for this agent.`,
                                                                                        )
                                                                                    )
                                                                                        return;
                                                                                    setRemoving(b.id);
                                                                                    router.delete(
                                                                                        `/projects/${project.id}/bindings/${b.identity_id}`,
                                                                                        {
                                                                                            preserveScroll: true,
                                                                                            onFinish: () =>
                                                                                                setRemoving(null),
                                                                                        },
                                                                                    );
                                                                                }}
                                                                            >
                                                                                {removing === b.id
                                                                                    ? 'Removing…'
                                                                                    : 'Remove'}
                                                                            </button>
                                                                        </div>
                                                                    )}
                                                            </div>
                                                            {b.wake_last_error && (
                                                                <p className="notice notice-error">
                                                                    Wake failed. {b.wake_last_error}
                                                                </p>
                                                            )}
                                                        </li>
                                                    );
                                                })}
                                            </ul>
                                        ) : (
                                            <p className="muted rounded-lg bg-studio-subtle px-4 py-3">
                                                No agents bound. Connect a local agent or configure a project webhook.
                                            </p>
                                        )}
                                    </li>
                                ))}
                            </ul>
                        )}
                    </div>
                </div>
                {modal === 'new' && <NewProject onClose={() => setModal(null)} />}
                {modal === 'local' && (
                    <ConnectAgent agents={agents} projects={projects} appUrl={appUrl} onClose={() => setModal(null)} />
                )}
                {wake && (
                    <WakeDialog
                        projects={projects}
                        agents={agents}
                        initialAgent={wake.agent}
                        initialProject={wake.project}
                        onClose={() => setWake(null)}
                    />
                )}
            </BoardLayout>
        </>
    );
}
