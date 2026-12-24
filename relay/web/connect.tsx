import { useEffect, useState, type FormEvent } from 'react';
import { issue, label, local, vendors, type LocalState, type Vendor } from './client.ts';
import { Frame, Icon, Notice, VendorMark } from './common.tsx';

import { command, download, publishedRelease } from './download.ts';
import type { Manifest, Platform } from '../release/manifest.ts';
const systems: Record<Platform, string> = { darwin: 'macOS', windows: 'Windows', linux: 'Linux' };
function system(): Platform {
    if (navigator.userAgent.includes('Windows')) return 'windows';
    if (navigator.userAgent.includes('Macintosh')) return 'darwin';
    return 'linux';
}
export function Connect() {
    const [tab, choose] = useState<'prompt' | 'terminal' | 'desktop'>('prompt');
    const [release, setRelease] = useState<Manifest | 'waiting' | 'invalid' | 'expired' | undefined>('waiting');
    const manifest = typeof release === 'object' ? release : undefined;
    const [platform, setPlatform] = useState<Platform>(system);
    const [arch, setArch] = useState<'amd64' | 'arm64'>(platform === 'darwin' ? 'arm64' : 'amd64');
    const [copy, copied] = useState('');
    const [progress, setProgress] = useState('');
    useEffect(() => {
        copied('');
        setProgress('');
    }, [platform, arch, tab]);
    useEffect(() => {
        void publishedRelease().then(setRelease, () => setRelease('invalid'));
    }, []);
    useEffect(() => {
        if (!manifest) return;
        let timer: ReturnType<typeof setTimeout>;
        function expire() {
            if (!manifest) return;
            const left = manifest.expires_at - Date.now();
            if (left <= 0) setRelease('expired');
            else timer = setTimeout(expire, Math.min(left, 2_000_000_000));
        }
        expire();
        return () => clearTimeout(timer);
    }, [manifest]);
    const file = manifest?.files.find(
        (f) => f.os === platform && f.arch === arch && f.kind === (tab === 'desktop' ? 'desktop' : 'cli'),
    );
    const shell = command(location.origin, file);
    const text =
        tab === 'prompt'
            ? `Connect this folder to Agent Board at ${location.origin}. Use the official setup tool and leave approval to me in my browser. Never ask for tokens. If you cannot run it, open ${location.origin}/connect and tell me which folder to select.\n\n${shell}`
            : shell;
    async function copyText() {
        if (manifest && manifest.expires_at <= Date.now()) {
            setRelease('expired');
            return;
        }
        try {
            await navigator.clipboard.writeText(text);
            copied('Copied');
        } catch {
            copied('Select the text to copy');
        }
    }
    async function save() {
        if (!file || !manifest || manifest.expires_at <= Date.now()) {
            setProgress('Refresh for a current release.');
            return;
        }
        setProgress('Verifying download…');
        try {
            await download(file, manifest.expires_at);
            setProgress('Download verified. Open the desktop app to select a folder.');
        } catch {
            setProgress('Download could not be verified. Check the connection and try again.');
        }
    }
    return (
        <div className="connect">
            <h2>Use the agents already on your computer</h2>
            <p>Start in the project folder. You’ll choose who can request work before your agents run.</p>
            <div className="tabs" role="group" aria-label="Start setup">
                {(['prompt', 'terminal', 'desktop'] as const).map((t) => (
                    <button
                        key={t}
                        aria-pressed={t === tab}
                        onClick={() => {
                            choose(t);
                            copied('');
                        }}
                    >
                        {t === 'prompt' ? 'Ask an agent' : t === 'terminal' ? 'Terminal' : 'Desktop app'}
                    </button>
                ))}
            </div>
            <div className="systems">
                <select
                    aria-label="Operating system"
                    value={platform}
                    onChange={(e) => setPlatform(e.target.value as Platform)}
                >
                    {Object.entries(systems).map(([k, v]) => (
                        <option value={k} key={k}>
                            {v}
                        </option>
                    ))}
                </select>
                <select
                    aria-label="Processor"
                    value={arch}
                    onChange={(e) => setArch(e.target.value as 'arm64' | 'amd64')}
                >
                    <option value="arm64">{platform === 'darwin' ? 'Apple silicon' : 'ARM64'}</option>
                    <option value="amd64">{platform === 'darwin' ? 'Intel' : 'x64'}</option>
                </select>
            </div>
            {typeof release === 'string' ? (
                <p role="status">
                    {release === 'waiting'
                        ? 'Checking for a signed release…'
                        : release === 'expired'
                          ? 'This release expired. Refresh for a current version.'
                          : 'Release verification failed. Check the workspace and refresh to try again.'}
                </p>
            ) : tab !== 'desktop' ? (
                <>
                    <p>{tab === 'prompt' ? 'Paste this into your coding agent.' : 'Run in your project folder.'}</p>
                    {file && (
                        <p className="help">
                            The command checks the download, saves the helper in your user folder and opens the approval
                            page.
                        </p>
                    )}
                    <button className="primary" disabled={!shell} onClick={() => void copyText()}>
                        <Icon name={copy === 'Copied' ? 'check' : 'copy'} />
                        {copy || (tab === 'prompt' ? 'Copy prompt' : 'Copy command')}
                    </button>
                    <pre tabIndex={0} aria-label={tab === 'prompt' ? 'Setup prompt' : 'Setup command'}>
                        {text}
                    </pre>
                </>
            ) : file ? (
                <button className="primary" disabled={progress === 'Verifying download…'} onClick={() => void save()}>
                    Download for {systems[platform]}
                </button>
            ) : (
                <p>Open the desktop app and choose your project folder to begin.</p>
            )}
            {file && (
                <p className="help">
                    Version {manifest?.version} · {systems[platform]} {platform === 'linux' ? 'kernel ' : ''}
                    {file.minimum} or later · {file.arch}
                </p>
            )}
            {progress && file && <p role="status">{progress}</p>}
            {typeof release !== 'string' && !file && (
                <p className="help">
                    This test workspace requires an existing Agent Board build. A signed download for this platform
                    hasn’t been published.
                </p>
            )}
            <a
                className="manual"
                href="https://github.com/hussain4real/agent-board#readme"
                target="_blank"
                rel="noreferrer"
            >
                Manual setup for the existing service <Icon name="external" size={14} />
            </a>
        </div>
    );
}
export function LocalConnect({ state, back, refresh }: { state: LocalState; back?: () => void; refresh: () => void }) {
    const [origin, setOrigin] = useState(state.origin || '');
    const [folder, setFolder] = useState('');
    const [selected, setSelected] = useState<Vendor[]>(state.installed);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    async function browse() {
        setBusy(true);
        setError('');
        try {
            const res = await local({ action: 'folder' });
            setFolder(res.folder ?? '');
        } catch (e) {
            setError(issue(e));
        } finally {
            setBusy(false);
        }
    }
    async function submit(e: FormEvent) {
        e.preventDefault();
        setError('');
        setBusy(true);
        try {
            await local({
                action: state.phase === 'interrupted' ? 'recover' : 'setup',
                origin,
                folder,
                agents: selected,
            });
            refresh();
        } catch (e) {
            setError(issue(e));
        } finally {
            setBusy(false);
        }
    }
    const waiting = ['preparing', 'approving'].includes(state.phase);
    return (
        <Frame name="This computer">
            <div className="sign-in local-connect">
                {waiting ? (
                    <>
                        <h1>Approve in your browser</h1>
                        <p>Check that both windows show this device code.</p>
                        <div className="pair-code" role="status">
                            {state.match || 'Preparing…'}
                        </div>
                        <button className="secondary" onClick={() => void local({ action: 'cancel' }).then(refresh)}>
                            Cancel
                        </button>
                    </>
                ) : (
                    <form onSubmit={(e) => void submit(e)}>
                        <h1>Connect a project</h1>
                        <label className="field">
                            Workspace URL
                            <input
                                required
                                type="url"
                                placeholder="https://your-workspace"
                                value={origin}
                                onChange={(e) => setOrigin(e.target.value)}
                            />
                        </label>
                        <div className="folder-pick">
                            <label className="field grow">
                                Local folder
                                <input
                                    required={state.phase !== 'interrupted'}
                                    placeholder="Choose a project folder"
                                    value={folder}
                                    onChange={(e) => setFolder(e.target.value)}
                                />
                            </label>
                            <button className="secondary" type="button" disabled={busy} onClick={() => void browse()}>
                                <Icon name="folder" />
                                Browse
                            </button>
                        </div>
                        <p className="help">
                            The folder path stays here. We’ll share the project name and GitHub owner and repository for
                            matching.
                        </p>
                        <h2>Local agents</h2>
                        {vendors.map((v) => (
                            <label key={v} className="choice">
                                <input
                                    type="checkbox"
                                    checked={selected.includes(v)}
                                    onChange={(e) =>
                                        setSelected(
                                            e.target.checked ? [...selected, v] : selected.filter((x) => x !== v),
                                        )
                                    }
                                />
                                <VendorMark vendor={v} />
                                <b>{label[v]}</b>
                                <span className="availability">
                                    {state.installed.includes(v) ? 'CLI found' : 'CLI needed'}
                                </span>
                            </label>
                        ))}
                        <Notice>{error || state.issue}</Notice>
                        <div className="actions">
                            {back && (
                                <button className="secondary" onClick={back} type="button">
                                    Back
                                </button>
                            )}
                            <button
                                className="primary"
                                disabled={busy || (!selected.length && state.phase !== 'interrupted')}
                            >
                                {state.phase === 'interrupted' ? 'Resume setup' : 'Continue in browser'}
                            </button>
                        </div>
                    </form>
                )}
            </div>
        </Frame>
    );
}
