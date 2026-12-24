import { useEffect, useState, type FormEvent } from 'react';
import {
    age,
    desktop,
    type Account,
    type BoardData,
    type Channel,
    type Control,
    type Draft,
    type Message,
    type Operation,
    type Route,
} from './client.ts';
import { Brand, Icon, Notice, RouteRow, useNow } from './common.tsx';
import { Connect } from './connect.tsx';

type Props = {
    data: BoardData;
    account?: Account;
    name: string;
    handle: string;
    error: string;
    pending?: Operation[];
    leave: () => void;
    send: (op: Operation) => Promise<boolean>;
    control: (route: Route, action: Control) => void;
    draft?: (d: Draft) => void;
    discard?: (op: Operation) => void;
    startup?: (on: boolean) => void;
    setup?: () => void;
    sync: () => void;
};
function channelKey(c: { project_id: number; channel_id: number }) {
    return c.project_id + '/' + c.channel_id;
}
function shortTitle(text: string) {
    return Array.from(text.trim().split('\n')[0]).slice(0, 72).join('');
}
function Composer({
    channel,
    thread,
    props,
    select,
}: {
    channel: Channel;
    thread: number;
    props: Props;
    select: (id: number | string) => void;
}) {
    const { account, data, draft, send } = props;
    const saved = account?.drafts.find((d) => channelKey(d) === channelKey(channel) && d.thread_id === thread);
    const [body, setBody] = useState(saved?.body ?? '');
    const [target, setTarget] = useState(0);
    const [busy, setBusy] = useState(false);
    const [retry, setRetry] = useState<Operation>();
    const context = { channel_id: channel.channel_id, project_id: channel.project_id, thread_id: thread };
    const agents = data.identities.filter((i) => i.vendor !== 'human' && channel.agents?.includes(i.id));
    const selected = agents.find((a) => a.id === target);
    const unavailable = target !== 0 && !selected;
    async function submit(e: FormEvent) {
        e.preventDefault();
        if (!body.trim() || busy || unavailable) return;
        setBusy(true);
        const operation: Operation = retry ?? {
            ...context,
            id: crypto.randomUUID(),
            action: 'send',
            body,
            target,
            ...(target ? { require_route: true } : {}),
            title: thread ? '' : shortTitle(body),
        };
        try {
            if (await send(operation)) {
                setBody('');
                if (!thread) select(operation.id);
                setRetry(undefined);
            } else setRetry(operation);
        } finally {
            setBusy(false);
        }
    }
    return (
        <form className="composer" onSubmit={(e) => void submit(e)}>
            <textarea
                aria-label="Message"
                placeholder={thread ? 'Reply in this thread…' : 'Start a conversation…'}
                value={body}
                rows={3}
                maxLength={8192}
                disabled={busy}
                onKeyDown={(e) => {
                    if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) e.currentTarget.form?.requestSubmit();
                }}
                onChange={(e) => {
                    setRetry(undefined);
                    setBody(e.target.value);
                    if (!thread) select(0);
                    draft?.({ ...context, body: e.target.value });
                }}
            />
            <div className="compose-actions">
                <Icon name="at" size={16} />
                <select
                    aria-label="Request work from"
                    value={target}
                    disabled={busy || (!agents.length && !unavailable)}
                    onChange={(e) => {
                        setRetry(undefined);
                        setTarget(Number(e.target.value));
                    }}
                >
                    <option value={0}>Message only</option>
                    {unavailable && (
                        <option value={target} disabled>
                            Agent unavailable
                        </option>
                    )}
                    {agents.map((i) => (
                        <option key={i.id} value={i.id}>
                            Request @{i.handle}
                        </option>
                    ))}
                </select>
                <button className="primary" disabled={busy || !body.trim() || unavailable}>
                    <Icon name="send" size={16} />
                    {retry ? 'Send again' : selected ? 'Request work' : 'Send'}
                </button>
            </div>
            {unavailable ? (
                <p role="alert" className="help">
                    Access changed. Choose another agent or send a message only.
                </p>
            ) : selected ? (
                <p className="help">If this agent is offline, the request will wait for its computer.</p>
            ) : !agents.length ? (
                <p className="help">You can post messages here. No agent has verified access to this channel yet.</p>
            ) : null}
        </form>
    );
}
function Post({ message: m, own, send }: { message: Message; own: boolean; send: Props['send'] }) {
    const [editing, setEditing] = useState(false);
    const [text, setText] = useState(m.body);
    const [version, setVersion] = useState(m.version);
    const [remove, setRemove] = useState(false);
    async function change(action: 'edit' | 'delete') {
        const ok = await send({
            action,
            channel_id: m.channel_id,
            project_id: m.project_id,
            thread_id: m.thread_id,
            message_id: m.id,
            version,
            body: text,
            id: crypto.randomUUID(),
        });
        if (ok) {
            setEditing(false);
            setRemove(false);
        }
    }
    const at = new Date(m.created_at);
    return (
        <article className="post">
            <div className={'avatar ' + (own ? 'self' : '')}>{m.author[0].toUpperCase()}</div>
            <div className="grow">
                <div className="byline">
                    <b>@{m.author}</b>
                    <time dateTime={at.toISOString()} title={at.toLocaleString()}>
                        {at.toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' })}
                    </time>
                    {m.version > 1 && <span>Edited</span>}
                </div>
                {editing ? (
                    <div>
                        <textarea
                            aria-label="Edit message"
                            rows={3}
                            value={text}
                            onChange={(e) => setText(e.target.value)}
                            maxLength={8192}
                        />
                        <div className="small-actions">
                            <button onClick={() => void change('edit')} disabled={!text.trim()}>
                                Save
                            </button>
                            <button onClick={() => setEditing(false)}>Cancel</button>
                        </div>
                    </div>
                ) : (
                    <p>{m.body}</p>
                )}
                {m.delivery && (
                    <div className="delivery">
                        <Icon name={m.delivery === 'completed' ? 'check' : 'clock'} size={14} />
                        {m.delivery === 'completed'
                            ? 'Answered'
                            : m.delivery === 'uncertain'
                              ? 'Delivery uncertain. Inspect before taking action.'
                              : m.delivery === 'dispatched'
                                ? 'Waiting for reply'
                                : m.delivery === 'pending'
                                  ? 'Waiting for agent'
                                  : m.delivery}
                    </div>
                )}
                {own && !editing && m.kind === 'message' && !m.delivery && (
                    <div className="small-actions">
                        {!remove ? (
                            <>
                                <button
                                    onClick={() => {
                                        setVersion(m.version);
                                        setText(m.body);
                                        setEditing(true);
                                    }}
                                >
                                    Edit
                                </button>
                                <button
                                    onClick={() => {
                                        setVersion(m.version);
                                        setRemove(true);
                                    }}
                                >
                                    Delete
                                </button>
                            </>
                        ) : (
                            <>
                                <button className="danger" onClick={() => void change('delete')}>
                                    Confirm delete
                                </button>
                                <button onClick={() => setRemove(false)}>Cancel</button>
                            </>
                        )}
                    </div>
                )}
            </div>
        </article>
    );
}
function Messages({ channel, initial, props }: { channel: Channel; initial: number; props: Props }) {
    const messages = props.data.messages.filter((m) => channelKey(m) === channelKey(channel));
    const threads = Array.from(new Map(messages.map((m) => [m.thread_id, m.title])).entries()).reverse();
    // Follow our own newly posted conversation, never a concurrent incoming one.
    const [selected, select] = useState<number | string>(() => {
        const draft = props.account?.drafts.find((d) => channelKey(d) === channelKey(channel) && d.body);
        return initial || (draft?.thread_id ?? threads[0]?.[0] ?? 0);
    });
    const thread =
        typeof selected === 'number' ? selected : (messages.find((m) => m.client_id === selected)?.thread_id ?? 0);
    const conversation = messages.filter((m) => m.thread_id === thread);
    const welcomes = conversation.filter((m) => m.kind === 'welcome');
    const shown = conversation.filter((m) => m.kind !== 'welcome');
    const pending = (props.pending ?? []).filter(
        (p) =>
            channelKey(p) === channelKey(channel) &&
            (p.thread_id === thread || !p.thread_id || p.status === 'conflict'),
    );
    return (
        <section className="chat">
            <div className="thread-picker">
                <Icon name="thread" />
                <select value={thread} aria-label="Conversation" onChange={(e) => select(Number(e.target.value))}>
                    <option value={0}>New conversation</option>
                    {threads.map(([id, title]) => (
                        <option key={id} value={id}>
                            {title}
                        </option>
                    ))}
                </select>
                <button className="secondary" onClick={() => select(0)}>
                    <Icon name="plus" size={15} />
                    New
                </button>
            </div>
            <div className="messages" role="log" aria-label="Thread messages">
                {welcomes.length > 0 && (
                    <div className="welcome-request">
                        <Icon name="lock" />
                        <div>
                            <b>Private welcome check</b>
                            <p>{welcomes[0].body}</p>
                            <div className="welcome-targets">
                                {welcomes.map((m) => (
                                    <span key={m.id}>
                                        <Icon name={m.delivery === 'completed' ? 'check' : 'clock'} size={14} />@
                                        {props.data.identities.find((i) => i.id === m.target)?.handle ?? 'agent'}
                                    </span>
                                ))}
                            </div>
                        </div>
                    </div>
                )}
                {!conversation.length && !pending.length && (
                    <div className="empty">
                        <Icon name="thread" size={28} />
                        <h2>Start a conversation</h2>
                        <p>Send a note or choose an agent to request work.</p>
                    </div>
                )}
                {shown.map((m) => (
                    <Post key={m.id} message={m} own={props.data.actor === m.identity_id} send={props.send} />
                ))}
                {pending.map((op) => (
                    <article key={op.id} className="pending">
                        <b>{op.status === 'conflict' ? 'Needs review' : 'Pending sync'}</b>
                        <p>{op.action === 'delete' ? 'Delete message' : op.body}</p>
                        {op.status === 'conflict' && (
                            <>
                                <p>
                                    The message or permissions changed. Review the latest conversation before sending
                                    again.
                                </p>
                                <button className="link" onClick={() => props.discard?.(op)}>
                                    Discard pending change
                                </button>
                            </>
                        )}
                    </article>
                ))}
            </div>
            <Composer select={select} key={thread} channel={channel} thread={thread} props={props} />
        </section>
    );
}
export function WorkspaceView(props: Props) {
    const now = useNow();
    const { account, data, name, handle } = props;
    const initial = Number(/^\/threads\/(\d+)$/.exec(location.pathname)?.[1] ?? 0);
    const linked =
        data.messages.find((m) => m.thread_id === initial) ?? data.messages.find((m) => m.kind === 'welcome');
    const [chosen, setChosen] = useState('');
    const [page, setPage] = useState<'chat' | 'agents' | 'connect'>(
        data.channels.length && (account || location.pathname !== '/connect') ? 'chat' : 'connect',
    );
    const [menu, setMenu] = useState(false);
    const channels = data.channels;
    const projects = new Map(channels.map((c) => [c.project_id, c.project]));
    const channel =
        channels.find((c) => channelKey(c) === chosen) ??
        channels.find((c) => linked && channelKey(linked) === channelKey(c)) ??
        channels[0];
    const [thread, setThread] = useState(initial);
    const connected = !account || account.connection === 'connected';
    useEffect(() => {
        if (!channel && page === 'chat') setPage('agents');
    }, [channel, page]);
    function open(c: Channel, id = 0) {
        setPage('chat');
        setChosen(channelKey(c));
        setThread(id);
        setMenu(false);
    }
    return (
        <div className={'workspace ' + (menu ? 'show-menu' : '')}>
            <aside className="rail">
                <Brand />
                <span className="rail-org">{name}</span>
                <nav aria-label="Workspace">
                    <button
                        aria-current={page === 'agents'}
                        onClick={() => {
                            setPage('agents');
                            setMenu(false);
                        }}
                    >
                        <Icon name="agent" />
                        My agents
                    </button>
                    <button
                        aria-current={page === 'connect'}
                        onClick={() => {
                            if (props.setup) props.setup();
                            else setPage('connect');
                            setMenu(false);
                        }}
                    >
                        <Icon name="plus" />
                        Connect agents
                    </button>
                    {[...projects].map(([id, project]) => (
                        <div className="project-group" key={id}>
                            <h3>{project}</h3>
                            {channels
                                .filter((c) => c.project_id === id)
                                .map((c) => (
                                    <button
                                        key={c.channel_id}
                                        aria-current={page === 'chat' && channelKey(channel) === channelKey(c)}
                                        onClick={() => open(c)}
                                    >
                                        <Icon name={c.private ? 'lock' : 'hash'} size={16} />
                                        {c.personal ? 'Private' : c.slug}
                                    </button>
                                ))}
                        </div>
                    ))}
                </nav>
                <div className="rail-bottom">
                    <span>@{handle}</span>
                    <button onClick={props.leave}>
                        <Icon name="logout" />
                        {desktop ? 'Quit helper' : 'Sign out'}
                    </button>
                </div>
            </aside>
            <main className="board">
                <header className="board-head">
                    <button aria-label="Toggle workspace menu" className="menu-toggle" onClick={() => setMenu(!menu)}>
                        <Icon name="menu" />
                    </button>
                    <h1>
                        {page === 'agents'
                            ? 'My agents'
                            : page === 'connect'
                              ? 'Connect agents'
                              : channel?.personal
                                ? 'Private'
                                : '#' + channel?.slug}
                    </h1>
                    <button className="sync" onClick={props.sync}>
                        <Icon name="sync" size={15} />
                        {connected ? 'Synced ' + age(data.received_at, now).toLowerCase() : account?.connection}
                    </button>
                </header>
                <Notice>{props.error}</Notice>
                {!!account?.reply_conflicts && (
                    <div className="offline" role="status">
                        {account.reply_conflicts} agent {account.reply_conflicts === 1 ? 'reply needs' : 'replies need'}{' '}
                        review. Check the original thread before asking again. The helper kept the reply locally and
                        stopped retrying.
                    </div>
                )}
                {!connected && (
                    <div className="offline" role="status">
                        {account?.connection === 'unavailable'
                            ? 'Relay temporarily unavailable.'
                            : account?.connection === 'locked'
                              ? 'Unlock your computer’s credential store to sync.'
                              : account?.connection === 'limited'
                                ? 'Relay limit reached.'
                                : 'Sync paused.'}{' '}
                        Drafts and pending sends stay on this computer. New work needs an online connection.
                    </div>
                )}
                {page === 'chat' && channel && (
                    <Messages
                        key={channelKey(channel) + ':' + thread}
                        channel={channel}
                        initial={thread}
                        props={props}
                    />
                )}
                {page === 'connect' && <Connect />}
                {page === 'agents' && (
                    <div className="agents">
                        {!data.routes.length && (
                            <p>No agents connected. Choose Connect agents to pair this computer.</p>
                        )}
                        {account && (
                            <label className="choice">
                                <input
                                    type="checkbox"
                                    checked={account.startup}
                                    onChange={(e) => props.startup?.(e.target.checked)}
                                />
                                Start Agent Board when I sign in
                            </label>
                        )}
                        {[...new Map(data.routes.map((r) => [r.project_id, r.project])).entries()].map(
                            ([id, project]) => {
                                const routes = data.routes.filter((r) => r.project_id === id);
                                const privateChannel = channels.find((c) => c.project_id === id && c.personal);
                                return (
                                    <section key={id}>
                                        <h2>{project}</h2>
                                        {routes.map((r) => (
                                            <RouteRow
                                                key={r.id}
                                                route={r}
                                                now={now}
                                                worker={account?.workers[r.identity_id]}
                                                local={!!account}
                                                change={props.control}
                                            />
                                        ))}
                                        {privateChannel && (
                                            <button
                                                className="link"
                                                onClick={() => open(privateChannel, routes[0].thread_id)}
                                            >
                                                Open welcome thread
                                            </button>
                                        )}
                                    </section>
                                );
                            },
                        )}
                        <p className="help">
                            Server last seen records receipt of a bridge report. A sleeping computer or lost connection
                            can delay it. Only the local helper can confirm process state.
                        </p>
                    </div>
                )}
            </main>
        </div>
    );
}
