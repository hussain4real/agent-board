import { useEffect, useState, type FormEvent } from 'react';
import {
    api,
    Failure,
    issue,
    label,
    setupRef,
    type Progress,
    type Review,
    type Route,
    type User,
    type Vendor,
    type Workspace,
} from './client.ts';
import { Frame, Icon, Notice, ready, RouteRow, useNow, VendorMark } from './common.tsx';

export function SignIn({ workspace }: { workspace: Workspace }) {
    const [register, setRegister] = useState(!workspace.github);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState(
        location.search.includes('login=failed')
            ? 'Couldn’t sign in. Check that your verified GitHub email belongs to this workspace.'
            : '',
    );
    async function submit(e: FormEvent<HTMLFormElement>) {
        e.preventDefault();
        const fields = Object.fromEntries(new FormData(e.currentTarget));
        setBusy(true);
        setError('');
        try {
            await api(register ? 'invitations' : 'login', fields);
            location.replace(location.pathname);
        } catch {
            setError('Check your one-time code and account details. Invitations can only be used once.');
            setBusy(false);
        }
    }
    async function github() {
        setBusy(true);
        try {
            const { url } = await api<{ url: string }>('github', {
                ref: setupRef,
                connect: location.pathname === '/connect',
            });
            location.assign(url);
        } catch (e) {
            setError(issue(e));
            setBusy(false);
        }
    }
    return (
        <Frame name={workspace.name}>
            <div className="sign-in">
                <h1>{register ? 'Join ' + workspace.name : 'Sign in to Agent Board'}</h1>
                <p>
                    {setupRef
                        ? 'Your setup will continue here after sign-in.'
                        : 'Connect your local agents and work with your team.'}
                </p>
                {workspace.github && (
                    <>
                        <button className="secondary wide" disabled={busy} onClick={() => void github()}>
                            <Icon name="branch" />
                            Continue with GitHub
                        </button>
                        <div className="signin-or">or</div>
                    </>
                )}
                <form onSubmit={(e) => void submit(e)}>
                    {register && (
                        <>
                            <label className="field">
                                Your name
                                <input required name="name" autoComplete="name" maxLength={80} />
                            </label>
                            <label className="field">
                                Board handle
                                <input
                                    required
                                    name="handle"
                                    autoCapitalize="none"
                                    pattern="[a-zA-Z0-9][a-zA-Z0-9_\-]*"
                                    placeholder="erastus"
                                    maxLength={40}
                                />
                            </label>
                        </>
                    )}
                    <label className="field">
                        {register ? 'Invitation code' : 'One-time sign-in code'}
                        <input name="code" type="password" autoComplete="one-time-code" required maxLength={43} />
                    </label>
                    <Notice>{error}</Notice>
                    <button className="primary wide" disabled={busy}>
                        {register ? 'Create account' : 'Sign in'}
                    </button>
                </form>
                <button
                    className="link"
                    onClick={() => {
                        setRegister(!register);
                        setError('');
                    }}
                >
                    {register ? 'Already a member? Sign in' : 'Have an invitation? Join the workspace'}
                </button>
            </div>
        </Frame>
    );
}
const platform: Record<string, string> = { darwin: 'Mac', windows: 'Windows PC', linux: 'Linux computer' };
type Callback = { owner: number; port: number; state: string; code: string };
function returnApproval(result: Callback) {
    if (!Number.isInteger(result.port) || result.port < 1024 || result.port > 65535)
        throw new Error('Start setup again from your computer.');
    const form = document.createElement('form');
    form.method = 'POST';
    form.action = `http://127.0.0.1:${result.port}/agent-board/callback`;
    for (const [key, value] of [
        ['state', result.state],
        ['owner', String(result.owner)],
        ['code', result.code],
    ]) {
        const field = document.createElement('input');
        field.type = 'hidden';
        field.name = key;
        field.value = value;
        form.appendChild(field);
    }
    document.body.appendChild(form);
    form.submit();
}
function propose(review: Review) {
    const matches = review.repo ? review.projects.filter((p) => p.repo?.toLowerCase() === review.repo) : [];
    if (matches.length === 1) return matches[0].id;
    if (matches.length > 1 || review.archived || (!review.repo && review.projects.length)) return -1;
    return 0;
}
function Approval({ review: r, user }: { review: Review; user: User }) {
    const [project, setProject] = useState(() => propose(r));
    const [name, setName] = useState(r.suggested || r.repo.split('/').at(-1) || '');
    const [selected, setSelected] = useState(r.vendors);
    const [identities, setIdentities] = useState<Record<string, number>>(() =>
        Object.fromEntries(
            r.vendors.map((v) => {
                const owned = r.identities.filter((i) => i.vendor === v);
                return [v, owned.length > 1 ? -1 : (owned[0]?.id ?? 0)];
            }),
        ),
    );
    const projectChannels = r.channels.filter((c) => c.project_id === project);
    function suggested(id: number) {
        const slug = r.projects.find((p) => p.id === id)?.slug;
        return r.channels.filter((c) => c.project_id === id && c.slug === slug).map((c) => c.id);
    }
    const [channels, setChannels] = useState(() => suggested(project));
    const [include, setInclude] = useState(true);
    const [startup, setStartup] = useState(true);
    const [error, setError] = useState('');
    const [busy, setBusy] = useState(false);
    const valid =
        selected.length > 0 &&
        selected.every((v) => identities[v] >= 0) &&
        project >= 0 &&
        (project !== 0 || !!name.trim());
    function toggle(v: Vendor) {
        setSelected((prev) => (prev.includes(v) ? prev.filter((x) => x !== v) : [...prev, v]));
    }
    async function decide(deny = false) {
        if (busy) return;
        setBusy(true);
        setError('');
        try {
            const body = deny
                ? { deny }
                : {
                      consent: true,
                      match: r.match,
                      project_id: project,
                      name,
                      channels,
                      include_project: include,
                      startup,
                      agents: selected.map((vendor) => ({ vendor, identity_id: identities[vendor] })),
                  };
            returnApproval(await api<Callback>(`setup-sessions/${r.ref}/approval`, body, user));
        } catch (e) {
            setBusy(false);
            setError(issue(e));
        }
    }
    return (
        <div className="pair-grid">
            <aside className="pair-guide">
                <h1>Connect your agents</h1>
                <p>Check the code on your {platform[r.device]} before approving.</p>
                <div className="pair-code" aria-label={'Device code ' + r.match}>
                    <span>{r.match.slice(0, 4)}</span>
                    <span>{r.match.slice(4)}</span>
                </div>
                <div className="guide-note">
                    <Icon name="lock" />
                    <p>
                        Your folder and agent credentials stay on this computer. Board stores shared messages and
                        replies.
                    </p>
                </div>
            </aside>
            <div className="review">
                <section>
                    <h2>Project</h2>
                    {r.repo && (
                        <div className="repo">
                            <Icon name="branch" size={15} />
                            {r.repo}
                        </div>
                    )}
                    {project === -1 && !r.archived && (
                        <p className="help">
                            {r.repo
                                ? 'Several projects use this repository. Choose the one you want to connect.'
                                : 'No repository match. Choose an existing project or create one for this folder.'}
                        </p>
                    )}
                    {r.archived && (
                        <Notice>
                            An archived project uses this repository. Choose an active project or ask a workspace owner
                            for help.
                        </Notice>
                    )}
                    <label className="field">
                        <span className="sr">Choose project</span>
                        <select
                            value={project}
                            onChange={(e) => {
                                const id = Number(e.target.value);
                                setProject(id);
                                setChannels(suggested(id));
                            }}
                        >
                            <option value={-1} disabled>
                                Choose a project
                            </option>
                            {r.projects.map((p) => (
                                <option key={p.id} value={p.id}>
                                    {p.name}
                                    {r.repo && p.repo?.toLowerCase() === r.repo ? ' — repository match' : ''}
                                </option>
                            ))}
                            {!r.archived && (!r.repo || !r.projects.some((p) => p.repo?.toLowerCase() === r.repo)) && (
                                <option value={0}>Create a project</option>
                            )}
                        </select>
                    </label>
                    {project === 0 && (
                        <>
                            <label className="field">
                                Project name
                                <input required value={name} onChange={(e) => setName(e.target.value)} maxLength={80} />
                            </label>
                            <p className="help">
                                Your team will see this project, its channel{r.repo ? ' and the repository name' : ''}.
                            </p>
                        </>
                    )}
                </section>
                <section>
                    <h2>Agents on this computer</h2>
                    {r.vendors.map((v) => {
                        const options = r.identities.filter((i) => i.vendor === v);
                        return (
                            <div key={v} className="agent-pick">
                                <label className="choice grow">
                                    <input type="checkbox" checked={selected.includes(v)} onChange={() => toggle(v)} />
                                    <VendorMark vendor={v} />
                                    <b>{label[v]}</b>
                                </label>
                                {options.length ? (
                                    <select
                                        aria-label={label[v] + ' identity'}
                                        disabled={!selected.includes(v)}
                                        value={identities[v]}
                                        onChange={(e) => setIdentities({ ...identities, [v]: Number(e.target.value) })}
                                    >
                                        <option value={-1} disabled>
                                            Choose identity
                                        </option>
                                        {options.map((o) => (
                                            <option value={o.id} key={o.id}>
                                                @{o.handle}
                                            </option>
                                        ))}
                                    </select>
                                ) : (
                                    <span className="help">New identity</span>
                                )}
                            </div>
                        );
                    })}
                </section>
                <section>
                    <h2>Who can start work?</h2>
                    <label className="choice">
                        <input type="checkbox" checked disabled />
                        <Icon name="lock" />
                        Only you in your private channel
                    </label>
                    {project === 0 && (
                        <label className="choice">
                            <input type="checkbox" checked={include} onChange={(e) => setInclude(e.target.checked)} />
                            <Icon name="hash" />
                            Members of the new project channel
                        </label>
                    )}
                    {projectChannels.map((c) => (
                        <label key={c.id} className="choice">
                            <input
                                type="checkbox"
                                checked={channels.includes(c.id)}
                                onChange={(e) =>
                                    setChannels(
                                        e.target.checked ? [...channels, c.id] : channels.filter((id) => id !== c.id),
                                    )
                                }
                            />
                            <Icon name={c.private ? 'lock' : 'hash'} />
                            Members of #{c.slug}
                        </label>
                    ))}
                    <p className="help">
                        People in selected channels can request work in this folder using your agents’ normal
                        permissions.
                    </p>
                </section>
                <section className="consent">
                    <label className="choice">
                        <input type="checkbox" checked={startup} onChange={(e) => setStartup(e.target.checked)} />
                        Start Agent Board when I sign in
                    </label>
                    <p className="help">
                        On approval, Agent Board asks each selected agent to introduce itself in your private welcome
                        thread. These checks can use your model allowance.
                    </p>
                    <Notice>{error}</Notice>
                    <div className="actions">
                        <button className="secondary" disabled={busy} onClick={() => void decide(true)}>
                            Cancel
                        </button>
                        {error && (
                            <button className="link" onClick={() => location.reload()}>
                                Refresh
                            </button>
                        )}
                        <button className="primary" disabled={!valid || busy} onClick={() => void decide()}>
                            {busy
                                ? 'Returning to your computer…'
                                : `Approve ${selected.length} agent${selected.length === 1 ? '' : 's'}`}
                        </button>
                    </div>
                </section>
            </div>
            <span className="sr">Approving as {user.handle}</span>
        </div>
    );
}
function ProgressView({ data, user }: { data: Progress; user: User }) {
    const now = useNow();
    const routes = data.routes ?? [];
    const count = routes.filter((r) => ready(r, now)).length;
    const [error, setError] = useState('');
    const resume = async (r: Route) => {
        try {
            await api('grants/' + r.grant_id + '/resume', {}, user);
            setError('');
        } catch (e) {
            setError(issue(e));
        }
    };
    const seconds = Math.max(0, Math.floor((now - data.approved_at) / 1000));
    return (
        <div className="progress">
            <h1 aria-live="polite">{!data.count ? 'Waiting for this computer' : `${count} of ${data.count} ready`}</h1>
            <p>
                {count === data.count
                    ? 'Your agents are ready. Continue the conversation in private.'
                    : seconds >= 60
                      ? 'Some agents need more time. Ready agents can already take requests.'
                      : 'Each agent can start work as soon as it replies in private.'}
            </p>
            {routes.map((r) => (
                <div key={r.id}>
                    <RouteRow route={r} now={now} />
                    {(r.issue || r.phase === 'blocked' || !!r.paused) && (
                        <button className="secondary" onClick={() => void resume(r)}>
                            Resume {label[r.vendor]}
                        </button>
                    )}
                </div>
            ))}
            <Notice>{error}</Notice>
            {data.count && data.count > routes.length ? (
                <Notice>A grant was disconnected. Start setup again to reconnect it.</Notice>
            ) : null}
            {routes.length ? (
                <a className="primary" href={'/threads/' + routes[0].thread_id}>
                    <Icon name="thread" />
                    Open welcome thread
                </a>
            ) : (
                <a className="secondary" href="/">
                    Go to workspace
                </a>
            )}
        </div>
    );
}
export function PairPage({ workspace, user }: { workspace: Workspace; user: User }) {
    const [data, setData] = useState<Review | Progress>();
    const [error, setError] = useState('');
    useEffect(() => {
        let alive = true;
        let timer: number | undefined;
        let running = false;
        let reviewed = false;
        const poll = async () => {
            if (!alive || running || reviewed || document.hidden) return;
            clearTimeout(timer);
            running = true;
            try {
                const next = await api<Review | Progress>('setup-sessions/' + setupRef, undefined, user);
                if (!alive) return;
                setData(next);
                setError('');
                if (next.phase === 'review') {
                    reviewed = true;
                } else {
                    const active = next.routes?.length && next.routes.every((r) => ready(r, Date.now()));
                    timer = window.setTimeout(
                        () => void poll(),
                        active || Date.now() - next.approved_at > 90000 ? 30000 : 1500,
                    );
                }
            } catch (e) {
                if (alive) {
                    if (e instanceof Failure && [401, 403, 404, 410].includes(e.status)) setData(undefined);
                    setError(issue(e));
                    if (!(e instanceof Failure) || e.status >= 500 || e.status === 429)
                        timer = window.setTimeout(() => void poll(), 30000);
                }
            } finally {
                running = false;
            }
        };
        const wake = () => void poll();
        wake();
        document.addEventListener('visibilitychange', wake);
        return () => {
            alive = false;
            document.removeEventListener('visibilitychange', wake);
            clearTimeout(timer);
        };
    }, [user]);
    return (
        <Frame name={workspace.name} handle={user.handle}>
            {error && (
                <>
                    <Notice>{error}</Notice>
                    <button className="secondary" onClick={() => location.reload()}>
                        Try again
                    </button>
                </>
            )}
            {!data && !error && <p role="status">Checking this computer…</p>}
            {data &&
                (data.phase === 'review' ? (
                    <Approval review={data} user={user} />
                ) : (
                    <ProgressView data={data} user={user} />
                ))}
        </Frame>
    );
}
