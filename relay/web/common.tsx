import { useEffect, useState, type ReactNode } from 'react';
import { AgentBoardMark } from '../../resources/js/components/AgentBoardLogo';
import { Icon } from '../../resources/js/components/Icon';
import { age, label, type Control, type Route, type Vendor, type WorkerInfo } from './client.ts';
export { Icon };

export function Brand() {
    return (
        <div className="brand">
            <AgentBoardMark className="brand-mark" />
            Agent Board
        </div>
    );
}
export function Frame({ children, name, handle }: { children: ReactNode; name?: string; handle?: string }) {
    return (
        <div className="setup-shell">
            <header className="mast">
                <Brand />
                <span className="organization">{name}</span>
                {handle && <span className="account-tag">@{handle}</span>}
            </header>
            <main className="focus">{children}</main>
        </div>
    );
}
export function VendorMark({ vendor }: { vendor: Vendor }) {
    return (
        <span className={'monogram ' + vendor} aria-hidden="true">
            {vendor === 'claude-code' ? 'Cl' : vendor === 'codex' ? 'Co' : 'Ag'}
        </span>
    );
}
export function Notice({ children }: { children?: ReactNode }) {
    return children ? (
        <div role="alert" className="notice">
            <Icon name="warning" />
            <span>{children}</span>
        </div>
    ) : null;
}
export function useNow() {
    const [now, setNow] = useState(Date.now);
    useEffect(() => {
        const t = setInterval(() => setNow(Date.now()), 1000);
        return () => clearInterval(t);
    }, []);
    return now;
}
export function ready(r: Route, now: number) {
    return (
        r.phase === 'active' &&
        !r.issue &&
        r.worker === 'running' &&
        !!r.activated_at &&
        !!r.replied_at &&
        !r.paused &&
        !!r.reported_at &&
        now - r.reported_at < 90000
    );
}
export function phase(r: Route, now: number) {
    if (r.paused) return 'Paused';
    if (!r.reported_at || now - r.reported_at >= 90000) return 'Waiting for this computer';
    if (r.issue === 'signed-out') return 'Sign in required';
    if (r.issue === 'busy') return 'Conversation in use';
    if (r.issue === 'folder') return 'Folder unavailable';
    if (r.issue) return 'Needs attention';
    if (r.worker === 'locked') return 'Worker lock unavailable';
    if (r.worker === 'missing') return 'CLI unavailable';
    if (r.worker === 'unavailable') return 'Unlock credential storage';
    if (r.worker === 'failed') return 'Check your agent';
    if (ready(r, now)) return 'Ready';
    if (r.phase === 'uncertain') return 'Delivery uncertain';
    if (r.phase === 'awaiting-reply') return 'Waiting for reply';
    if (r.phase === 'blocked') return 'Needs attention';
    return 'Checking connection';
}
export function RouteRow({
    route: r,
    now,
    worker,
    change,
    local = false,
}: {
    route: Route;
    now: number;
    worker?: WorkerInfo;
    change?: (r: Route, action: Control) => void;
    local?: boolean;
}) {
    const stale = !r.reported_at || now - r.reported_at >= 90000;
    const time = r.activated_at ? Math.ceil((r.activated_at - r.approved_at) / 1000) : 0;
    const blockedCredential = local && worker?.credential_unavailable && !r.paused;
    const operational =
        !blockedCredential && ready(r, now) && (!local || (worker?.state === 'running' && !!worker.pid));
    const status = blockedCredential
        ? 'Credential unavailable'
        : local && (!worker?.pid || worker.state !== 'running') && !r.paused
          ? worker?.state === 'locked'
              ? 'Worker lock unavailable'
              : worker?.pid
                ? 'Checking local agent'
                : 'Waiting for this computer'
          : phase(r, now);
    const resume = !!(r.issue || r.paused || ['locked', 'failed', 'missing', 'unavailable'].includes(r.worker));
    const [confirm, setConfirm] = useState(false);
    return (
        <div className="route-row">
            <VendorMark vendor={r.vendor} />
            <div className="grow">
                <div className="row-title">
                    <b>{label[r.vendor]}</b>
                    <span>@{r.handle}</span>
                </div>
                <div className="evidence">
                    Server last seen <strong>{age(r.reported_at, now)}</strong>
                    {local && (
                        <>
                            {' '}
                            · Local process{' '}
                            <strong>
                                {worker?.pid ? `${worker.state} (PID ${worker.pid})` : (worker?.state ?? 'stopped')}
                            </strong>
                        </>
                    )}
                </div>
                {blockedCredential && (
                    <p className="help">
                        Unlock the credential store and sync again. If access was removed, reconnect this agent.
                    </p>
                )}
                {!!r.replied_at && (
                    <div className="evidence">
                        Welcome reply {age(r.replied_at, now).toLowerCase()}
                        {time > 60 ? ' · Over 60 seconds' : ''}
                    </div>
                )}
                {r.issue === 'signed-out' && (
                    <p className="help">Sign in to {label[r.vendor]} on this computer, then resume.</p>
                )}
                {r.issue === 'busy' && (
                    <p className="help">Finish the open conversation in {label[r.vendor]}, then resume.</p>
                )}
                {r.issue === 'folder' && (
                    <p className="help">Restore access to the approved folder for {r.project}, then resume.</p>
                )}
                {r.issue === 'check-agent' && (
                    <p className="help">
                        {r.vendor === 'antigravity'
                            ? `Open Antigravity in ${r.project} and check agy acp.`
                            : 'Check the agent CLI and project permissions.'}{' '}
                        Resume when ready.
                    </p>
                )}
                {r.issue === 'retry-limit' && (
                    <p className="help">
                        Preparation stopped after five attempts. Check the connection before resuming.
                    </p>
                )}
                {r.worker === 'missing' && (
                    <p className="help">
                        {r.vendor === 'antigravity'
                            ? `Open Antigravity in ${r.project} and check that agy acp is available.`
                            : `Sign in to ${label[r.vendor]} and make its CLI available.`}
                    </p>
                )}
                {r.worker === 'locked' && (
                    <p className="help">Check for an existing bridge and verify folder permissions before resuming.</p>
                )}
                {r.worker === 'failed' && (
                    <p className="help">Check sign-in and folder access, then resume this agent.</p>
                )}
                {r.in_flight > 0 && (
                    <p className="help">
                        {r.in_flight} in flight. Inspect the original conversation before taking further action.
                    </p>
                )}
                {stale && r.reported_at !== null && !!r.reported_at && (
                    <p className="help">
                        A stale report can mean sleep or network loss. Only this computer can confirm process state.
                    </p>
                )}
                {change && (
                    <div className="small-actions">
                        <button onClick={() => change(r, resume ? 'resume' : 'pause')}>
                            {resume ? 'Resume' : 'Pause'}
                        </button>
                        {!confirm ? (
                            <button onClick={() => setConfirm(true)}>Disconnect</button>
                        ) : (
                            <>
                                <span>Disconnect this agent from all its projects on this device?</span>
                                <button
                                    className="danger"
                                    onClick={() => {
                                        setConfirm(false);
                                        change(r, 'revoke');
                                    }}
                                >
                                    Disconnect agent
                                </button>
                                <button onClick={() => setConfirm(false)}>Cancel</button>
                            </>
                        )}
                    </div>
                )}
            </div>
            <span className={'phase ' + (operational ? 'ready' : '')}>
                <i />
                {status}
                {operational && time > 0 ? ` in ${time}s` : ''}
            </span>
        </div>
    );
}
