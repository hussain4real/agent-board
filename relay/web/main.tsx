import { useCallback, useEffect, useRef, useState } from 'react';
import { createRoot } from 'react-dom/client';
import {
    api,
    desktop,
    Failure,
    issue,
    local,
    setupRef,
    type Account,
    type BoardData,
    type Command,
    type LocalState,
    type Message,
    type Operation,
    type Sync,
    type User,
    type Workspace,
} from './client.ts';
import { PairPage, SignIn } from './approval.tsx';
import { Frame, Notice } from './common.tsx';
import { LocalConnect } from './connect.tsx';
import { WorkspaceView } from './workspace.tsx';
import './style.css';

function Hosted({ workspace, user }: { workspace: Workspace; user: User }) {
    const [data, setData] = useState<BoardData>();
    const [error, setError] = useState('');
    const cursor = useRef({ cursor: 0, revision: 0, directory: 0, snapshot_floor: 0 });
    const queue = useRef<Promise<unknown>>(Promise.resolve());
    const sync = useCallback(
        (operation?: Operation) => {
            async function update() {
                let page = 0,
                    more = true,
                    accepted = !operation;
                try {
                    while (more && page < 30) {
                        const result = await api<Sync>(
                            'sync',
                            {
                                ...cursor.current,
                                compact: true,
                                operations: !page && operation ? [operation] : [],
                            },
                            user,
                        );
                        if (operation && !page) accepted = result.accepted[0]?.status === 'accepted';
                        cursor.current = {
                            cursor: result.cursor,
                            revision: result.revision,
                            directory: result.directory,
                            snapshot_floor: result.snapshot_floor,
                        };
                        setData((previous) => {
                            const rows = new Map<number, Message>(
                                result.reset ? [] : previous?.messages.map((m) => [m.id, m]),
                            );
                            for (const m of result.changes) {
                                if (m.deleted) rows.delete(m.id);
                                else rows.set(m.id, m);
                            }
                            return {
                                ...result,
                                channels: result.compact && previous ? previous.channels : result.channels,
                                identities: result.compact && previous ? previous.identities : result.identities,
                                messages: [...rows.values()].sort((a, b) => a.id - b.id),
                            };
                        });
                        page++;
                        more = result.more;
                    }
                    setError(accepted ? '' : 'This changed while you were editing. Review the latest conversation.');
                    return accepted;
                } catch (e) {
                    if (e instanceof Failure && e.status === 401) location.reload();
                    setError(issue(e));
                    return false;
                }
            }
            const next = queue.current.then(update);
            queue.current = next;
            return next;
        },
        [user],
    );
    useEffect(() => {
        void sync();
        const poll = () => {
            if (!document.hidden) void sync();
        };
        const timer = setInterval(poll, 30000);
        document.addEventListener('visibilitychange', poll);
        return () => {
            clearInterval(timer);
            document.removeEventListener('visibilitychange', poll);
        };
    }, [sync]);
    if (!data) return <Waiting error={error} />;
    return (
        <WorkspaceView
            data={data}
            name={workspace.name}
            handle={user.handle}
            error={error}
            send={sync}
            control={(r, action) =>
                void api('grants/' + r.grant_id + '/' + action, {}, user)
                    .then(() => sync())
                    .catch((e) => setError(issue(e)))
            }
            leave={() =>
                void api('logout', {}, user)
                    .then(() => location.replace('/'))
                    .catch((e) => setError(issue(e)))
            }
            sync={() => void sync()}
        />
    );
}
function Waiting({ error }: { error: string }) {
    return (
        <Frame>
            {error ? (
                <>
                    <Notice>{error}</Notice>
                    <button className="secondary" onClick={() => location.reload()}>
                        Try again
                    </button>
                </>
            ) : (
                <p role="status">Opening Agent Board…</p>
            )}
        </Frame>
    );
}
function Browser() {
    const [workspace, setWorkspace] = useState<Workspace>();
    const [user, setUser] = useState<User | null>();
    const [error, setError] = useState('');
    useEffect(() => {
        void Promise.all([
            api<Workspace>('capabilities'),
            api<User>('account').catch((e) => {
                if (e instanceof Failure && e.status === 401) return null;
                throw e;
            }),
        ])
            .then(([info, me]) => {
                setWorkspace(info);
                setUser(me);
            })
            .catch((e) => setError(issue(e)));
    }, []);
    if (!workspace || user === undefined) return <Waiting error={error} />;
    if (!user) return <SignIn workspace={workspace} />;
    if (setupRef) return <PairPage workspace={workspace} user={user} />;
    return <Hosted workspace={workspace} user={user} />;
}

function Desktop() {
    const [state, setState] = useState<LocalState>();
    const [key, setKey] = useState('');
    const [error, setError] = useState('');
    const [connecting, setConnecting] = useState(false);
    const [closed, setClosed] = useState(false);
    const serial = useRef(Promise.resolve());
    const last = useRef('');
    const counter = useRef(0);
    const cached = useRef<Account[]>([]);
    const refresh = useCallback(async () => {
        const id = ++counter.current;
        try {
            const previous = cached.current;
            const { state: next } = await local({
                action: 'status',
                history: Object.fromEntries(previous.map((a) => [a.key, a.history])),
            });
            if (next && id === counter.current) {
                if (next.phase === 'connected' && last.current !== 'connected') setConnecting(false);
                last.current = next.phase;
                for (const account of next.accounts) {
                    account.messages ??=
                        previous.find((a) => a.key === account.key && a.history === account.history)?.messages ?? [];
                }
                cached.current = next.accounts;
                setState(next);
            }
        } catch (e) {
            setError(issue(e));
        }
    }, []);
    useEffect(() => {
        if (closed) return;
        void refresh();
        const timer = setInterval(() => void refresh(), 1500);
        return () => clearInterval(timer);
    }, [closed, refresh]);
    if (closed)
        return (
            <Frame>
                <h1>Agent Board closed</h1>
                <p>Open it again to resume local work.</p>
            </Frame>
        );
    if (!state) return <Waiting error={error} />;
    const accounts = state.accounts.filter((a) => !a.disconnected);
    const active = accounts.find((a) => a.key === key) ?? accounts[0];
    if (!active || connecting || state.phase === 'approving' || state.phase === 'preparing') {
        return (
            <LocalConnect
                state={state}
                back={active ? () => setConnecting(false) : undefined}
                refresh={() => void refresh()}
            />
        );
    }
    const act = async (command: Command) => {
        try {
            await local({ ...command, key: active.key });
            setError('');
            await refresh();
            return true;
        } catch (e) {
            setError(issue(e));
            return false;
        }
    };
    function write(command: Command) {
        const result = serial.current.then(() => act(command));
        serial.current = result.then(() => {});
        return result;
    }
    const handle = (a: Account) => a.identities.find((i) => i.id === a.actor)?.handle ?? 'me';
    return (
        <>
            {accounts.length > 1 && (
                <select
                    className="profiles"
                    aria-label="Choose workspace"
                    value={active.key}
                    onChange={(e) => setKey(e.target.value)}
                >
                    {accounts.map((a) => (
                        <option key={a.key} value={a.key}>
                            {a.origin} · @{handle(a)}
                        </option>
                    ))}
                </select>
            )}
            <WorkspaceView
                key={active.key}
                data={active}
                account={active}
                handle={handle(active)}
                name={new URL(active.origin).host}
                error={
                    error ||
                    (state.issue ? state.issue + ' Open Connect agents to continue.' : '') ||
                    (state.startup_issue ? 'Sign-in startup needs attention. Toggle it in My agents to try again.' : '')
                }
                pending={active.pending}
                send={(operation) => write({ action: 'send', operation })}
                draft={(draft) => void write({ action: 'draft', draft })}
                discard={(operation) => void write({ action: 'discard', operation })}
                control={(route, action) => void act({ action, grant_id: route.grant_id })}
                startup={(on) => void act({ action: 'startup', on })}
                setup={() => setConnecting(true)}
                sync={() => void act({ action: 'sync' })}
                leave={() =>
                    void serial.current
                        .then(() => local({ action: 'quit' }))
                        .then(() => setClosed(true))
                        .catch((e) => setError(issue(e)))
                }
            />
        </>
    );
}
createRoot(document.getElementById('root')!).render(desktop ? <Desktop /> : <Browser />);
