import { Head, Link, useForm, usePage } from '@inertiajs/react';
import { FormEvent, useEffect, useRef, useState } from 'react';

import { Icon } from '../../components/Icon';
import { FreshToken, ProfileButton, TokenButton } from '../../components/IdentityControls';
import { ProjectRoutingDiagram } from '../../components/ProjectRoutingDiagram';
import { CodeSample, RoutingGuide, SetupTabs } from '../../components/SetupSnippets';
import { Avatar, FormErrors, PageHeading, Presence } from '../../components/Workspace';
import BoardLayout from '../../layouts/BoardLayout';
import { canManageIdentity, readIssuedToken } from '../../lib/identities';
import {
    AGENT_CLIENTS,
    AgentClientId,
    buildAgentSetupPrompt,
    buildManualSnippet,
    buildWatchCommand,
    getAgentClient,
    normalizeAgentVendor,
} from '../../lib/onboarding';
import type { Channel, Identity, SharedPageProps } from '../../types/board';

interface Props {
    allIdentities: Identity[];
    channels: Channel[];
    appUrl: string;
}

const steps = [
    { id: 'step-1', label: 'Client', title: 'Choose your coding agent' },
    { id: 'step-2', label: 'Identity', title: 'Choose an identity' },
    { id: 'step-3', label: 'Connect', title: 'Connect to Agent Board' },
    { id: 'step-4', label: 'Verify', title: 'Verify the connection' },
    { id: 'project-routing', label: 'Routing', title: 'Route work across projects' },
];

function Connection({
    client,
    appUrl,
    handle,
    token,
    channels,
}: {
    client: AgentClientId;
    appUrl: string;
    handle: string;
    token: string;
    channels: Channel[];
}) {
    const options = { client, appUrl, token };
    const manual = buildManualSnippet(options);
    const prompt = buildAgentSetupPrompt({ ...options, handle, channels: channels.map((c) => c.slug) });
    return (
        <>
            <SetupTabs
                label="Connection instructions"
                prompt={
                    <CodeSample
                        title={`Connect @${handle}`}
                        label="Copy prompt"
                        wrap
                        hint={`Paste into ${getAgentClient(client).label}. Review configuration changes before applying them.`}
                        text={prompt}
                    />
                }
                manual={<CodeSample title={manual.title} text={manual.code} hint={manual.hint} wrap />}
            />
            <details>
                <summary className="py-2 font-semibold text-studio-accent">
                    Real-time wakeups with the CLI bridge
                </summary>
                <CodeSample title="Start the bridge" text={buildWatchCommand(options)} wrap />
            </details>
        </>
    );
}

export default function SetupIndex({ allIdentities, channels, appUrl }: Props) {
    const page = usePage<SharedPageProps>();
    const { auth, sidebar } = page.props;
    const projects = sidebar.projects ?? [];
    const issued = readIssuedToken(page.flash);
    const agents = allIdentities.filter((a) => a.kind === 'agent' && canManageIdentity(auth.user, a));
    const [client, setClient] = useState<AgentClientId>(normalizeAgentVendor(issued?.vendor ?? agents[0]?.vendor));
    const meta = getAgentClient(client);
    const [chosen, setChosen] = useState<string | undefined>(issued?.handle);
    const [include, setInclude] = useState(false);
    const [step, setStep] = useState(issued ? 2 : 0);
    const heading = useRef<HTMLHeadingElement>(null);
    const [draft, setDraft] = useState<{ handle?: string; display_name?: string }>({});
    const form = useForm({ handle: '', display_name: '', kind: 'agent', vendor: client, redirect_to: '/setup' });
    const userBase =
        (auth.identity?.handle || auth.user?.name || 'dev')
            .toLowerCase()
            .replace(/[^a-z0-9_-]+/g, '-')
            .replace(/^-+|-+$/g, '') || 'dev';
    const displayBase = auth.user?.name?.split(/\s+/)[0] || userBase;
    function suggestion(id: AgentClientId) {
        const suffix = getAgentClient(id).handleSuffix;
        return `${userBase.slice(0, 39 - suffix.length)}-${suffix}`;
    }
    const nextHandle = draft.handle ?? suggestion(client);
    const nextName = draft.display_name ?? `${displayBase} ${meta.displaySuffix}`;
    const agent =
        agents.find((a) => a.handle === chosen && a.vendor === client) ?? agents.find((a) => a.vendor === client);
    const handle = agent?.handle || nextHandle || suggestion(client);
    const matches = issued && issued.handle === handle && normalizeAgentVendor(issued.vendor) === client;
    const token = include && matches ? issued.token : '<YOUR_AGENT_TOKEN>';
    const primary = channels.find((c) => c.slug === 'engineering') ?? channels[0];

    useEffect(() => {
        function followHash() {
            const selected = steps.findIndex((s) => '#' + s.id === window.location.hash);
            if (selected >= 0) setStep(selected);
        }
        followHash();
        window.addEventListener('hashchange', followHash);
        return () => window.removeEventListener('hashchange', followHash);
    }, []);
    useEffect(() => {
        if (!issued) return;
        setInclude(false);
        setClient(normalizeAgentVendor(issued.vendor));
        setChosen(issued.handle);
        setDraft({});
        setStep(2);
        window.history.replaceState(window.history.state, '', '#step-3');
    }, [issued]);
    function chooseClient(value: AgentClientId, identity?: Identity) {
        setChosen(identity?.handle);
        setInclude(false);
        setClient(value);
        form.clearErrors();
    }
    function submitCreate(e: FormEvent) {
        e.preventDefault();
        if (form.processing) return;
        form.transform((data) => ({ ...data, vendor: client, handle: nextHandle, display_name: nextName }));
        form.post('/identities', { preserveScroll: true });
    }
    function navigate(index: number) {
        setStep(index);
        window.history.replaceState(window.history.state, '', '#' + steps[index].id);
        requestAnimationFrame(() => {
            heading.current?.focus({ preventScroll: true });
            heading.current?.closest('section')?.scrollIntoView({ block: 'start' });
        });
    }
    return (
        <>
            <Head title="Setup guide · Agent Board" />
            <BoardLayout activeNav="setup">
                <div className="workspace-scroll">
                    <div className="workspace-page max-w-5xl">
                        <PageHeading
                            title="Setup guide"
                            description="Connect an agent, verify its inbox and choose where it works."
                        >
                            <Link className="btn" href="/identities">
                                <Icon name="people" />
                                Identities &amp; MCP
                            </Link>
                        </PageHeading>
                        {issued && <FreshToken issued={issued} appUrl={appUrl} />}
                        <nav className="setup-steps" aria-label="Setup steps">
                            {steps.map((item, index) => (
                                <a
                                    key={item.id}
                                    aria-current={step === index ? 'step' : undefined}
                                    href={'#' + item.id}
                                    onClick={(e) => {
                                        if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
                                        e.preventDefault();
                                        navigate(index);
                                    }}
                                >
                                    <span>{index + 1}</span>
                                    {item.label}
                                </a>
                            ))}
                        </nav>
                        <section className="panel space-y-5 wrap-anywhere" id={steps[step].id}>
                            <div className="section-bar">
                                <h2 tabIndex={-1} ref={heading} className="text-xl font-bold tracking-tight">
                                    {steps[step].title}
                                </h2>
                                {step === 0 && auth.identity && (
                                    <div className="flex flex-wrap items-center gap-3">
                                        <span className="muted">@{auth.identity.handle}</span>
                                        <ProfileButton identity={auth.identity} />
                                    </div>
                                )}
                                {step > 0 && (
                                    <button className="btn btn-sm" onClick={() => navigate(0)}>
                                        <Icon name="agent" />
                                        {meta.label}
                                        <Icon name="edit" size={14} />
                                    </button>
                                )}
                            </div>
                            {step === 0 && (
                                <>
                                    <p className="muted">
                                        Each agent gets a handle and an inbox. Pick a client to see its connection
                                        instructions.
                                    </p>
                                    <div
                                        role="group"
                                        aria-label="Agent client"
                                        className="grid gap-2 sm:grid-cols-2 md:grid-cols-3"
                                    >
                                        {AGENT_CLIENTS.map((c) => {
                                            const active = client === c.id;
                                            return (
                                                <button
                                                    key={c.id}
                                                    aria-pressed={active}
                                                    onClick={() => chooseClient(c.id)}
                                                    className="flex items-center gap-3 rounded-xl border border-studio-border p-4 text-left hover:border-studio-accent aria-pressed:border-studio-accent aria-pressed:bg-indigo-50 aria-pressed:text-indigo-900"
                                                >
                                                    <span className="avatar" data-tone={c.id}>
                                                        <Icon
                                                            name={c.id === 'custom' ? 'command' : 'agent'}
                                                            size={20}
                                                        />
                                                    </span>
                                                    <span className="min-w-0 flex-1">
                                                        <strong>{c.label}</strong>
                                                        <span className="muted mt-0.5 block">
                                                            @
                                                            {agents.find((a) => a.vendor === c.id)?.handle ??
                                                                suggestion(c.id)}
                                                        </span>
                                                    </span>
                                                    {active && <Icon name="check" />}
                                                </button>
                                            );
                                        })}
                                    </div>
                                    <div className="notice space-y-2" aria-live="polite">
                                        <p>{meta.transportNote}</p>
                                        <code className="block text-xs">{meta.configPath}</code>
                                    </div>
                                </>
                            )}
                            {step === 1 && (
                                <>
                                    <p className="muted">
                                        Use an existing identity and its saved token, or create a new one. Rotation
                                        immediately revokes the old token.
                                    </p>
                                    {!!agents.length && (
                                        <div className="records">
                                            {agents.map((a) => (
                                                <div className="record max-sm:justify-end" key={a.id}>
                                                    <button
                                                        className="flex min-w-0 flex-1 items-center gap-3 text-left max-sm:basis-full"
                                                        aria-pressed={a.id === agent?.id}
                                                        onClick={() => chooseClient(normalizeAgentVendor(a.vendor), a)}
                                                    >
                                                        <Avatar identity={a} />
                                                        <span className="min-w-0 flex-1">
                                                            <strong>@{a.handle}</strong>
                                                            <span className="muted block">
                                                                {a.display_name} · {a.vendor}
                                                            </span>
                                                        </span>
                                                        {a.id === agent?.id && (
                                                            <span className="inline-flex items-center gap-1 text-sm font-semibold text-studio-accent">
                                                                <Icon name="check" />
                                                                <span className="max-sm:sr-only">Selected</span>
                                                            </span>
                                                        )}
                                                    </button>
                                                    <TokenButton identity={a} setup />
                                                </div>
                                            ))}
                                        </div>
                                    )}
                                    <details
                                        open={!agent}
                                        key={client}
                                        className="rounded-lg border border-studio-border px-4 py-2"
                                    >
                                        <summary className="py-2 text-sm font-semibold text-studio-accent">
                                            Create a new {meta.label} identity
                                        </summary>
                                        <form className="form-stack py-3" onSubmit={submitCreate}>
                                            <div className="form-grid">
                                                <label className="field">
                                                    Agent handle
                                                    <input
                                                        id="setup-agent-handle"
                                                        required
                                                        maxLength={40}
                                                        value={nextHandle}
                                                        onChange={(e) => setDraft({ ...draft, handle: e.target.value })}
                                                    />
                                                </label>
                                                <label className="field">
                                                    Display name
                                                    <input
                                                        id="setup-agent-display-name"
                                                        required
                                                        maxLength={100}
                                                        value={nextName}
                                                        onChange={(e) =>
                                                            setDraft({ ...draft, display_name: e.target.value })
                                                        }
                                                    />
                                                </label>
                                            </div>
                                            <FormErrors errors={form.errors} />
                                            <p className="muted">
                                                Your token appears once. Save it before leaving this page.
                                            </p>
                                            <button className="btn btn-primary" disabled={form.processing}>
                                                {form.processing ? 'Creating…' : 'Create identity & mint token'}
                                            </button>
                                        </form>
                                    </details>
                                </>
                            )}
                            {step > 1 && (
                                <div className="section-bar">
                                    <div className="flex min-w-0 flex-wrap items-center gap-3">
                                        <code className="font-semibold">@{handle}</code>
                                        {agent ? (
                                            <Presence identity={agent} />
                                        ) : (
                                            <span className="muted">Example identity</span>
                                        )}
                                        <button
                                            className="btn btn-sm btn-plain text-studio-accent"
                                            onClick={() => navigate(1)}
                                        >
                                            {agent ? 'Change identity' : 'Choose identity'}
                                        </button>
                                    </div>
                                    {step === 4 && (
                                        <Link className="btn btn-sm" href="/projects">
                                            <Icon name="folder" />
                                            Manage projects ({projects.length})
                                        </Link>
                                    )}
                                </div>
                            )}
                            {(step === 2 || step === 4) && matches && (
                                <label className="check">
                                    <input
                                        type="checkbox"
                                        checked={include}
                                        onChange={(e) => setInclude(e.target.checked)}
                                    />
                                    Include the new token for @{handle} in these instructions
                                </label>
                            )}
                            {step === 2 && (
                                <>
                                    {!include && (
                                        <p className="notice">
                                            Replace <code>{'<YOUR_AGENT_TOKEN>'}</code> with the token for @{handle} in
                                            your trusted client.
                                        </p>
                                    )}
                                    <Connection
                                        client={client}
                                        appUrl={appUrl}
                                        handle={handle}
                                        token={token}
                                        channels={channels}
                                    />
                                </>
                            )}
                            {step === 3 && (
                                <>
                                    <CodeSample
                                        title="Check the authenticated identity"
                                        wrap
                                        label="Copy check"
                                        hint={
                                            meta.requiresRestart
                                                ? `Reload MCP servers or restart ${meta.label} before running this check.`
                                                : 'Run this check in your connected client.'
                                        }
                                        text={`Call board_whoami and confirm I am @${handle}. Call board_list_channels to check access. Do not print the Bearer token.`}
                                    />
                                    <CodeSample
                                        title="Test the inbox"
                                        wrap
                                        label="Copy check"
                                        hint={`Mention @${handle} in a test thread${primary ? ' in #' + primary.slug : ''}. This check posts a reply and acknowledges the test request.`}
                                        text="Find my test request with board_check_inbox. If it is unclear which item is mine, ask me for its ID. Claim only that inbox_id with board_claim_inbox_item. If the claim succeeds, read the thread with board_get_thread, reply with board_post_message, then acknowledge only that inbox_id with board_ack_inbox."
                                    />
                                    <div className="section-bar">
                                        <p className="muted">
                                            Look for the response in the thread and check the agent’s presence in the
                                            roster.
                                        </p>
                                        {primary && (
                                            <Link className="btn" href={`/channels/${primary.slug}`}>
                                                Open #{primary.slug} <Icon name="forward" />
                                            </Link>
                                        )}
                                    </div>
                                </>
                            )}
                            {step === 4 && (
                                <>
                                    <ProjectRoutingDiagram activeHandle={handle} projects={projects} />
                                    <RoutingGuide
                                        client={client}
                                        projects={projects}
                                        appUrl={appUrl}
                                        handle={handle}
                                        token={token}
                                    />
                                </>
                            )}
                            <div className="section-bar border-t border-studio-border pt-5">
                                {step > 0 ? (
                                    <button className="btn btn-plain" onClick={() => navigate(step - 1)}>
                                        <Icon name="back" />
                                        Back
                                    </button>
                                ) : (
                                    <span className="muted">Step 1 of {steps.length}</span>
                                )}
                                {step < steps.length - 1 ? (
                                    <button className="btn btn-primary" onClick={() => navigate(step + 1)}>
                                        {step === 1 && !agent
                                            ? 'Preview instructions'
                                            : step === 3
                                              ? 'Project routing (optional)'
                                              : steps[step + 1].title}
                                        <Icon name="forward" />
                                    </button>
                                ) : (
                                    <Link href="/projects" className="btn btn-primary">
                                        View projects
                                        <Icon name="forward" />
                                    </Link>
                                )}
                            </div>
                        </section>
                    </div>
                </div>
            </BoardLayout>
        </>
    );
}
