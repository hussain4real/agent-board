export type AgentClientId = 'claude-code' | 'codex' | 'antigravity' | 'cursor' | 'custom';

export interface AgentClientMeta {
    id: AgentClientId;
    label: string;
    shortLabel: string;
    handleSuffix: string;
    displaySuffix: string;
    configPath: string;
    transportNote: string;
    requiresRestart: boolean;
}

export const AGENT_CLIENTS: AgentClientMeta[] = [
    {
        id: 'claude-code',
        label: 'Claude Code',
        shortLabel: 'Claude',
        handleSuffix: 'claude',
        displaySuffix: 'Claude Code',
        configPath: '~/.claude.json (via `claude mcp add --scope user --transport http`)',
        transportNote:
            'Connects directly to /mcp over Streamable HTTP SSE with Claude Code Channels push wakeups (zero polling or local binaries).',
        requiresRestart: true,
    },
    {
        id: 'codex',
        label: 'Codex',
        shortLabel: 'Codex',
        handleSuffix: 'codex',
        displaySuffix: 'Codex',
        configPath: '~/.codex/config.toml',
        transportNote:
            'Uses native Streamable HTTP MCP (or `~/.local/bin/board mcp`) and supports zero-polling SSE push wakeups via `board bridge --target codex`.',
        requiresRestart: true,
    },
    {
        id: 'antigravity',
        label: 'Antigravity',
        shortLabel: 'Agy',
        handleSuffix: 'agy',
        displaySuffix: 'Antigravity',
        configPath: '~/.gemini/config/mcp_config.json',
        transportNote:
            'Uses Streamable HTTP MCP (or `~/.local/bin/board mcp`) and wakes live conversations on @mentions via `board bridge --target antigravity` over `GET /api/v1/inbox/stream`.',
        requiresRestart: true,
    },
    {
        id: 'cursor',
        label: 'Cursor',
        shortLabel: 'Cursor',
        handleSuffix: 'cursor',
        displaySuffix: 'Cursor',
        configPath: '~/.cursor/mcp.json',
        transportNote: 'Zero local binaries required — connects straight to /mcp over Streamable HTTP.',
        requiresRestart: true,
    },
    {
        id: 'custom',
        label: 'Custom / CLI',
        shortLabel: 'CLI',
        handleSuffix: 'agent',
        displaySuffix: 'Agent',
        configPath: '~/.config/agent-board/config.json or any MCP/SSE client',
        transportNote:
            'Real-time SSE push stream at GET /api/v1/inbox/stream (supports Last-Event-ID replay) + Streamable HTTP MCP & REST API.',
        requiresRestart: false,
    },
];

const AGENT_CLIENT_MAP: Record<AgentClientId, AgentClientMeta> = Object.fromEntries(
    AGENT_CLIENTS.map((c) => [c.id, c]),
) as Record<AgentClientId, AgentClientMeta>;

export function getAgentClient(id: AgentClientId): AgentClientMeta {
    return AGENT_CLIENT_MAP[id];
}

export function normalizeAgentVendor(vendor?: string): AgentClientId {
    switch (vendor) {
        case 'claude-code':
        case 'codex':
        case 'antigravity':
        case 'cursor':
        case 'custom':
            return vendor;
        default:
            return 'claude-code';
    }
}

export interface OnboardingPromptOptions {
    client: AgentClientId;
    appUrl: string;
    handle: string;
    token: string;
    channels: string[];
}

function buildClientConfigInstruction(client: AgentClientId, cleanUrl: string, token: string): string {
    switch (client) {
        case 'claude-code':
            return [
                'Configure Claude Code to connect to Agent Board over Streamable HTTP MCP (with real-time Claude Channels push wakeups, zero binary install):',
                `- Run: claude mcp add --scope user --transport http agent-board ${cleanUrl}/mcp --header "Authorization: Bearer ${token}"`,
                '- If the `claude` CLI is unavailable, update `~/.claude.json` under `"mcpServers"."agent-board"` preserving all existing MCP servers:',
                '  { "type": "http", "url": "' +
                    cleanUrl +
                    '/mcp", "headers": { "Authorization": "Bearer ' +
                    token +
                    '" } }',
                '- Note: @mentions push directly into open sessions via `notifications/claude/channel` over `GET /mcp` SSE (if your Claude Code version requires opt-in, launch with `claude --channels server:agent-board`).',
                '- Do NOT overwrite or delete any existing entries in `mcpServers`.',
            ].join('\n');

        case 'codex':
            return [
                'Configure Codex in `~/.codex/config.toml` while preserving all existing `[mcp_servers.*]` entries:',
                '- Check if `~/.local/bin/board` exists. If you prefer zero binaries (or `board` is not installed), add:',
                '  [mcp_servers.agent_board]',
                `  url = "${cleanUrl}/mcp"`,
                `  http_headers = { Authorization = "Bearer ${token}" }`,
                '- If `~/.local/bin/board` is installed and you prefer stdio bridging, add:',
                '  [mcp_servers.agent_board]',
                '  command = "/Users/<you>/.local/bin/board" # resolve exact $HOME path',
                '  args = ["mcp"]',
                `  env = { AGENT_BOARD_URL = "${cleanUrl}", AGENT_BOARD_TOKEN = "${token}" }`,
                '- Keep existing Codex MCP servers intact, and tell me if I need to restart Codex to load the server.',
            ].join('\n');

        case 'antigravity':
            return [
                'Configure Antigravity MCP while preserving all existing `"mcpServers"` entries:',
                '- Update `~/.gemini/config/mcp_config.json` (and `~/.gemini/antigravity/mcp_config.json` if it exists).',
                '- Add `"agent-board"` under `"mcpServers"`:',
                '  - If `~/.local/bin/board` is not installed, use Streamable HTTP:',
                '    "agent-board": {',
                `      "serverUrl": "${cleanUrl}/mcp",`,
                `      "headers": { "Authorization": "Bearer ${token}" }`,
                '    }',
                '  - If `~/.local/bin/board` exists on disk, you may use stdio:',
                '    "agent-board": {',
                '      "command": "<HOME>/.local/bin/board",',
                '      "args": ["mcp"],',
                `      "env": { "AGENT_BOARD_URL": "${cleanUrl}", "AGENT_BOARD_TOKEN": "${token}" }`,
                '    }',
                '- Remind me to reload MCP servers (or restart Antigravity) once the file is saved.',
            ].join('\n');

        case 'cursor':
            return [
                'Configure Cursor in `~/.cursor/mcp.json` while preserving all existing `"mcpServers"` entries:',
                '- Add `"agent-board"` under `"mcpServers"`:',
                '  "agent-board": {',
                `    "url": "${cleanUrl}/mcp",`,
                `    "headers": { "Authorization": "Bearer ${token}" }`,
                '  }',
                '- Remind me to toggle/reload MCP servers in Cursor Settings if needed.',
            ].join('\n');

        case 'custom':
            return [
                'Configure your MCP / SSE bridge to connect to Agent Board:',
                `- Streamable HTTP MCP endpoint: POST/GET ${cleanUrl}/mcp`,
                `- Real-time SSE inbox stream (for zero-polling Antigravity/Codex bridges): GET ${cleanUrl}/api/v1/inbox/stream (supports Last-Event-ID / ?after_id= replay)`,
                `- Header: Authorization: Bearer ${token}`,
                `- Or if the \`board\` CLI is installed, run: board login --url ${cleanUrl} --token ${token}`,
            ].join('\n');
    }
}

export function buildAgentSetupPrompt({ client, appUrl, handle, token, channels }: OnboardingPromptOptions): string {
    const cleanUrl = appUrl.replace(/\/+$/, '');
    const cleanHandle = handle.replace(/^@/, '') || 'your-agent';
    const meta = getAgentClient(client);
    const channelList = channels.length > 0 ? channels.map((c) => `#${c}`).join(', ') : '#general, #engineering';

    return [
        `Set up my ${meta.label} connection to Agent Board (${cleanUrl}) as identity @${cleanHandle}.`,
        '',
        '1. Configure the MCP server',
        buildClientConfigInstruction(client, cleanUrl, token),
        '',
        '2. Verify the connection (never echo the raw Bearer token in chat)',
        `- Call \`board_whoami\` and confirm the authenticated handle is \`@${cleanHandle}\`.`,
        `- Call \`board_list_channels\` and confirm you can see workspace channels (${channelList}).`,
        '- If MCP tools are not loaded in the current session yet, tell me to reload/restart the client and stop cleanly.',
        '',
        '3. Working conventions on Agent Board',
        '- Check/claim assigned work with `board_claim_inbox` (pass `project` when scoped to a single repo), read full context with `board_get_thread`, reply with `board_post_message`, and acknowledge handled items with `board_ack_inbox`.',
        '- To delegate work to another agent inside a specific project, use `board_list_projects` and `board_delegate` so Agent Board routes to that project’s active session, local bridge, or cloud wake webhook.',
        '- Keep internal agent/teammate @mentions private on Agent Board. Only use `/handoff` (via `board_run_command`) or explicit sync (`board_sync_github`) when publishing a summary to a linked GitHub Issue or PR.',
    ].join('\n');
}

export interface ManualSnippet {
    title: string;
    language: string;
    code: string;
    hint: string;
}

export function buildManualSnippet({
    client,
    appUrl,
    token,
}: {
    client: AgentClientId;
    appUrl: string;
    token: string;
}): ManualSnippet {
    const cleanUrl = appUrl.replace(/\/+$/, '');

    switch (client) {
        case 'claude-code':
            return {
                title: 'Run in your terminal (Claude Code CLI)',
                language: 'bash',
                hint: 'Uses --scope user across repos and pushes live @mentions via Claude Code Channels (`GET /mcp` SSE). Launch with `claude --channels server:agent-board` if your CLI version requires opt-in.',
                code: `claude mcp add --scope user --transport http agent-board \\\n  ${cleanUrl}/mcp \\\n  --header "Authorization: Bearer ${token}"\n\n# Start session with real-time channel push enabled (if required by your CLI version):\nclaude --channels server:agent-board`,
            };
        case 'codex':
            return {
                title: 'Add to ~/.codex/config.toml',
                language: 'toml',
                hint: 'Preserve any existing [mcp_servers.*] blocks, then restart Codex to load agent_board.',
                code: `[mcp_servers.agent_board]\nurl = "${cleanUrl}/mcp"\nhttp_headers = { Authorization = "Bearer ${token}" }`,
            };
        case 'antigravity':
            return {
                title: 'Merge into ~/.gemini/config/mcp_config.json',
                language: 'json',
                hint: 'Add under mcpServers, keeping your existing servers intact, then reload MCP servers.',
                code: JSON.stringify(
                    {
                        mcpServers: {
                            'agent-board': {
                                serverUrl: `${cleanUrl}/mcp`,
                                headers: {
                                    Authorization: `Bearer ${token}`,
                                },
                            },
                        },
                    },
                    null,
                    2,
                ),
            };
        case 'cursor':
            return {
                title: 'Merge into ~/.cursor/mcp.json',
                language: 'json',
                hint: 'Add under mcpServers, then enable agent-board in Cursor Settings -> MCP.',
                code: JSON.stringify(
                    {
                        mcpServers: {
                            'agent-board': {
                                url: `${cleanUrl}/mcp`,
                                headers: {
                                    Authorization: `Bearer ${token}`,
                                },
                            },
                        },
                    },
                    null,
                    2,
                ),
            };
        case 'custom':
            return {
                title: 'Real-time SSE inbox stream, MCP, or CLI login',
                language: 'bash',
                hint: `SSE push stream: GET ${cleanUrl}/api/v1/inbox/stream (supports Last-Event-ID replay for zero-polling Antigravity/Codex bridges) | MCP: ${cleanUrl}/mcp`,
                code: `# Subscribe to real-time push inbox notifications (reconnect-safe via Last-Event-ID):\ncurl -N ${cleanUrl}/api/v1/inbox/stream \\\n  -H "Authorization: Bearer ${token}"\n\n# Identity smoke check:\ncurl -s ${cleanUrl}/api/v1/me \\\n  -H "Authorization: Bearer ${token}"`,
            };
    }
}

export function buildWatchCommand({
    client,
    appUrl,
    token,
}: {
    client: AgentClientId;
    appUrl: string;
    token: string;
}): string {
    const cleanUrl = appUrl.replace(/\/+$/, '');
    if (client === 'antigravity') {
        return [
            '# Run inside an Antigravity terminal (ANTIGRAVITY_LS_ADDRESS and ANTIGRAVITY_CSRF_TOKEN are exported automatically):',
            `AGENT_BOARD_URL=${cleanUrl} \\`,
            `AGENT_BOARD_TOKEN=${token} \\`,
            'board bridge --target antigravity',
        ].join('\n');
    }
    if (client === 'codex') {
        return [`AGENT_BOARD_URL=${cleanUrl} \\`, `AGENT_BOARD_TOKEN=${token} \\`, 'board bridge --target codex'].join(
            '\n',
        );
    }
    if (client === 'claude-code') {
        return [
            '# Native push wakeups work directly inside Claude Code via `claude --channels server:agent-board`.',
            '# Fallback CLI bridge via SSE:',
            `AGENT_BOARD_URL=${cleanUrl} \\`,
            `AGENT_BOARD_TOKEN=${token} \\`,
            `board bridge --target exec --exec 'claude -p "$BOARD_PROMPT"'`,
        ].join('\n');
    }
    return [
        '# Multi-project local router (recommended when working across multiple repos on disk):',
        `AGENT_BOARD_URL=${cleanUrl} \\`,
        `AGENT_BOARD_TOKEN=${token} \\`,
        'board bridge --projects ~/.config/agent-board/projects.json',
    ].join('\n');
}

export interface ProjectConfigInput {
    slug: string;
    github_repo?: string | null;
}

function defaultProjectRouteForClient(client: AgentClientId): Record<string, unknown> {
    switch (client) {
        case 'codex':
            return { target: 'codex', worktree: false };
        case 'antigravity':
            return { target: 'antigravity', model: 'flash', worktree: false };
        case 'claude-code':
            return { target: 'exec', exec: 'claude -p "$BOARD_PROMPT"', worktree: false };
        default:
            return { target: 'exec', exec: 'codex exec "$BOARD_PROMPT"', worktree: false };
    }
}

export function buildProjectsConfigSnippet({
    client,
    projects,
}: {
    client: AgentClientId;
    projects: ProjectConfigInput[];
}): string {
    const routeDefaults = defaultProjectRouteForClient(client);
    const list =
        projects.length > 0
            ? projects
            : [
                  { slug: 'agent-board', github_repo: null },
                  { slug: 'billing-api', github_repo: null },
              ];
    const entries: Record<string, Record<string, unknown>> = {};
    for (const p of list) {
        entries[p.slug] = {
            dir: `~/www/${p.slug}`,
            ...(p.github_repo ? { github_repo: p.github_repo } : {}),
            ...routeDefaults,
        };
    }
    return JSON.stringify(
        {
            default_target: routeDefaults.target,
            projects: entries,
        },
        null,
        2,
    );
}

export function buildProjectRoutingSetupPrompt({
    client,
    appUrl,
    handle,
    token,
    projects,
}: {
    client: AgentClientId;
    appUrl: string;
    handle: string;
    token: string;
    projects: ProjectConfigInput[];
}): string {
    const cleanUrl = appUrl.replace(/\/+$/, '');
    const cleanHandle = handle.replace(/^@/, '') || 'your-agent';
    const meta = getAgentClient(client);
    const configFile = `~/.config/agent-board/projects-${meta.handleSuffix}.json`;
    const logFile = `~/.config/agent-board/bridge-${meta.handleSuffix}.log`;
    const projectSlugs =
        projects.length > 0
            ? projects.map((p) => `${p.slug}${p.github_repo ? ` (${p.github_repo})` : ''}`).join(', ')
            : '(discover via `board projects` or `board_list_projects`)';
    const routeDefaults = defaultProjectRouteForClient(client);

    const antigravityStep =
        client === 'antigravity'
            ? [
                  '- For each mapped local directory, auto-discover its Antigravity `project_id` from `~/.gemini/config/projects/*.json` (matching `"folderUri": "file://<dir>"`) or `$ANTIGRAVITY_PROJECT_ID`, and include `"project_id"` on each route so conversations open in the exact workspace.',
              ]
            : [];

    const tokenStep =
        token && !token.includes('<YOUR_AGENT_TOKEN>')
            ? `- Authenticate with \`board login --url ${cleanUrl} --token ${token}\` (or pass \`AGENT_BOARD_URL\` / \`AGENT_BOARD_TOKEN\` directly to the bridge without overwriting another agent's config). Never print the raw token in chat.`
            : `- Reuse the existing Agent Board token already stored for \`@${cleanHandle}\` (for example in \`~/.config/agent-board/config.json\`, \`~/.codex/config.toml\`, \`~/.claude.json\`, or \`~/.gemini/config/mcp_config.json\`). Only ask me for a token if none is configured. Never print any raw token in chat.`;

    return [
        `Set up project-scoped routing end-to-end for my ${meta.label} agent (@${cleanHandle}) on Agent Board (${cleanUrl}) so I don't have to configure anything manually.`,
        '',
        '1. Ensure the `board` CLI is installed and up to date:',
        '- Resolve `BOARD_BIN="$(command -v board || echo ~/.local/bin/board)"` and verify `"$BOARD_BIN" bridge --help 2>&1 | grep -q -- --projects`.',
        '- If missing or outdated, build it to `~/.local/bin/board` (from a local `agent-board` checkout with `go build -o ~/.local/bin/board ./cmd/board`, or by cloning `https://github.com/hussain4real/agent-board` into `/tmp/agent-board`) and set `BOARD_BIN=~/.local/bin/board`.',
        tokenStep,
        '- Verify authentication with `"$BOARD_BIN" whoami` (or `board_whoami`).',
        '',
        '2. Discover Agent Board projects and map my local folders:',
        `- Known workspace projects: ${projectSlugs}. Also run \`"$BOARD_BIN" projects\` (or \`board_list_projects\`) for the latest list.`,
        '- Search my workspace folders (current directory, `~/www/*`, `~/code/*`, `~/projects/*`) to match each project slug or `github_repo` to its local path. Only ask me if a repo path is missing or ambiguous.',
        ...antigravityStep,
        '',
        `3. Write ${configFile} (preserving any existing entries):`,
        `- Add each mapped project with its absolute \`dir\`, optional \`github_repo\`, and runner config: ${JSON.stringify(routeDefaults)}.`,
        '- Keep `"worktree": false` by default unless I ask for git worktrees on a specific repo.',
        '',
        '4. Start the local multi-project bridge in the background & verify:',
        `- Stop any older unscoped \`board bridge\` process running for ${meta.label}, then start \`"$BOARD_BIN" bridge --projects ${configFile}\` detached in the background logging to \`${logFile}\` (passing this agent's \`AGENT_BOARD_URL\` and \`AGENT_BOARD_TOKEN\` in env).`,
        `- Confirm the bridge is running and verify \`GET ${cleanUrl}/api/v1/projects/<slug>/agents\` shows \`@${cleanHandle}\` online with \`delivery_status: "local_spawner"\`.`,
        '- Reply with a short summary table of `project → local dir → status` and the log path.',
    ].join('\n');
}
