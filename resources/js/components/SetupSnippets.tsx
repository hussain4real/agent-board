import { useId, useState } from 'react';
import type { ReactNode } from 'react';

import { buildProjectRoutingSetupPrompt, buildProjectsConfigSnippet, getAgentClient } from '../lib/onboarding';
import type { AgentClientId } from '../lib/onboarding';
import type { Project } from '../types/board';
import { CopyButton } from './CopyButton';

export function CodeSample({
    title,
    text,
    hint,
    wrap = false,
    label = 'Copy',
}: {
    title: string;
    text: string;
    hint?: ReactNode;
    wrap?: boolean;
    label?: string;
}) {
    const id = useId();
    return (
        <div className="min-w-0 space-y-2">
            <div className="section-bar">
                <span id={id} className="min-w-0 flex-1 text-sm font-semibold wrap-anywhere">
                    {title}
                </span>
                <CopyButton text={text} label={label} />
            </div>
            {hint && <p className="muted wrap-anywhere">{hint}</p>}
            <pre
                tabIndex={0}
                role="region"
                aria-labelledby={id}
                className={`code-sample ${wrap ? 'whitespace-pre-wrap wrap-anywhere' : ''}`}
            >
                {text}
            </pre>
        </div>
    );
}

export function SetupTabs({
    label,
    prompt,
    manual,
    manualLabel = 'Manual setup',
}: {
    label: string;
    prompt: ReactNode;
    manual: ReactNode;
    manualLabel?: string;
}) {
    const id = useId();
    const [active, setActive] = useState(0);
    return (
        <div className="min-w-0 space-y-4">
            <div className="segments" role="tablist" aria-label={label}>
                {['Agent prompt', manualLabel].map((name, index) => (
                    <button
                        type="button"
                        key={name}
                        role="tab"
                        id={`${id}-tab-${index}`}
                        aria-selected={active === index}
                        tabIndex={active === index ? 0 : -1}
                        aria-controls={`${id}-panel`}
                        onClick={() => setActive(index)}
                        onKeyDown={(e) => {
                            if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(e.key)) return;
                            e.preventDefault();
                            const next = e.key === 'Home' ? 0 : e.key === 'End' ? 1 : 1 - index;
                            setActive(next);
                            document.getElementById(`${id}-tab-${next}`)?.focus();
                        }}
                    >
                        {name}
                    </button>
                ))}
            </div>
            <div role="tabpanel" id={`${id}-panel`} aria-labelledby={`${id}-tab-${active}`} className="space-y-5">
                {active === 0 ? prompt : manual}
            </div>
        </div>
    );
}

interface RoutingGuideProps {
    projects: Project[];
    client: AgentClientId;
    appUrl: string;
    handle: string;
    token?: string;
}

export function RoutingGuide({ projects, client, appUrl, handle, token = '<YOUR_AGENT_TOKEN>' }: RoutingGuideProps) {
    const meta = getAgentClient(client);
    const sample = projects[0]?.slug ?? 'billing-api';
    const command = `AGENT_BOARD_URL=${appUrl.replace(/\/+$/, '')} \\\nAGENT_BOARD_TOKEN=${token} \\\nboard bridge --projects ~/.config/agent-board/projects.json`;
    return (
        <div className="space-y-5">
            <SetupTabs
                label="Project routing instructions"
                manualLabel="Manual JSON"
                prompt={
                    <CodeSample
                        title={`Route projects for @${handle}`}
                        label="Copy prompt"
                        wrap
                        hint={`Paste into ${meta.label} to map repositories, configure the bridge and verify each route. Review the proposed paths before starting it.`}
                        text={buildProjectRoutingSetupPrompt({ client, appUrl, handle, token, projects })}
                    />
                }
                manual={
                    <>
                        <CodeSample
                            title="~/.config/agent-board/projects.json"
                            label="Copy JSON"
                            hint={
                                <>
                                    {!projects.length && 'These are example projects. '}Merge with existing routes. Set{' '}
                                    <code>dir</code> to each local repository. Omit cloud-only projects. Use{' '}
                                    <code>worktree: true</code> for an isolated checkout.
                                    {client === 'antigravity' && ' Add the Antigravity project_id for each folder.'}
                                </>
                            }
                            text={buildProjectsConfigSnippet({ client, projects })}
                        />
                        <CodeSample
                            title="Start the local bridge"
                            wrap
                            hint={`Use the token for @${handle}. Give each additional agent its own configuration file. Check Projects for a local router or a live session.`}
                            text={command}
                        />
                    </>
                }
            />
            <details>
                <summary className="py-2 text-sm font-semibold text-studio-accent">Test a delegation</summary>
                <CodeSample
                    title="Send from a test thread"
                    wrap
                    hint="This prompt asks your agent to send a real request. Use a test channel and a project you control."
                    text={`Call board_list_projects to confirm "${sample}" is listed. In this test thread, call board_delegate for @${handle} on project "${sample}" and ask them to confirm the project name.`}
                />
            </details>
        </div>
    );
}
