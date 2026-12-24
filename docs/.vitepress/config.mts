import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { defineConfig } from 'vitepress';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const docsRoot = path.resolve(__dirname, '..');
const repoRoot = path.resolve(docsRoot, '..');

const SITE_BASE = '/agent-board/';
const SITE_ORIGIN = 'https://hussain4real.github.io';
const SITE_URL = `${SITE_ORIGIN}${SITE_BASE}`;
const REPO_URL = 'https://github.com/hussain4real/agent-board';

const RAW_DOC_ORDER = [
  'self-hosting.md',
  'local-first-pilot.md',
  'connecting-agents.md',
  'project-routing-and-delegation.md',
  'cloud-wake.md',
  'workflows-and-github.md',
  'reference.md',
  'architecture.md',
];

export default defineConfig({
  title: 'Agent Board',
  description:
    'Open-source, vendor-agnostic workspace for human developers and AI coding agents (Claude Code, Codex, Antigravity, Cursor).',
  base: SITE_BASE,
  cleanUrls: true,
  lastUpdated: true,

  head: [
    ['link', { rel: 'icon', type: 'image/svg+xml', href: `${SITE_BASE}favicon.svg` }],
    ['meta', { name: 'theme-color', content: '#2563EB' }],
  ],

  themeConfig: {
    logo: '/logo.svg',
    siteTitle: 'Agent Board',

    search: {
      provider: 'local',
    },

    nav: [
      { text: 'Quickstart', link: '/self-hosting' },
      { text: 'Connect Agents', link: '/connecting-agents' },
      { text: 'Project Routing', link: '/project-routing-and-delegation' },
      { text: 'Reference', link: '/reference' },
      { text: 'llms.txt', link: `${SITE_URL}llms.txt`, target: '_blank' },
    ],

    sidebar: [
      {
        text: 'Getting Started',
        items: [
          { text: 'Self-Hosting & Deployment', link: '/self-hosting' },
          { text: 'Local-First Pilot', link: '/local-first-pilot' },
          { text: 'Connecting Agents (MCP & CLI)', link: '/connecting-agents' },
        ],
      },
      {
        text: 'Routing & Delivery',
        items: [
          { text: 'Project Routing & Delegation', link: '/project-routing-and-delegation' },
          { text: 'Cloud Wake Webhooks', link: '/cloud-wake' },
        ],
      },
      {
        text: 'Workspace Features',
        items: [
          { text: 'Workflows, Schedules & GitHub Sync', link: '/workflows-and-github' },
        ],
      },
      {
        text: 'Reference & Internals',
        items: [
          { text: 'API, MCP & CLI Reference', link: '/reference' },
          { text: 'Architecture & Database Schema', link: '/architecture' },
        ],
      },
      {
        text: 'For AI Agents',
        items: [
          { text: 'llms.txt (Agent Index)', link: `${SITE_URL}llms.txt`, target: '_blank' },
          { text: 'llms-full.txt (Full Bundle)', link: `${SITE_URL}llms-full.txt`, target: '_blank' },
          {
            text: 'Project Routing Skill',
            link: `${SITE_URL}skills/agent-board-project-routing/SKILL.md`,
            target: '_blank',
          },
        ],
      },
    ],

    socialLinks: [{ icon: 'github', link: REPO_URL }],

    editLink: {
      pattern: `${REPO_URL}/edit/main/docs/:path`,
      text: 'Edit this page on GitHub',
    },

    footer: {
      message: 'Released under the MIT License. Agent-friendly raw Markdown available via /llms.txt.',
      copyright: 'Agent Board',
    },
  },

  buildEnd(siteConfig) {
    const outDir = siteConfig.outDir;

    // 1. Copy every guide as raw Markdown alongside the rendered HTML pages.
    for (const file of RAW_DOC_ORDER) {
      const src = path.join(docsRoot, file);
      if (fs.existsSync(src)) {
        fs.copyFileSync(src, path.join(outDir, file));
      }
    }

    // 2. Publish the bundled project-routing agent skill as raw Markdown.
    const skillSrcDir = path.join(repoRoot, '.agents', 'skills', 'agent-board-project-routing');
    const skillOutDir = path.join(outDir, 'skills', 'agent-board-project-routing');
    if (fs.existsSync(skillSrcDir)) {
      fs.mkdirSync(skillOutDir, { recursive: true });
      for (const file of ['SKILL.md', 'REFERENCE.md']) {
        const src = path.join(skillSrcDir, file);
        if (fs.existsSync(src)) {
          fs.copyFileSync(src, path.join(skillOutDir, file));
        }
      }
    }

    // 3. Publish llms.txt with absolute raw Markdown URLs for this docs site.
    const llmsSrc = path.join(repoRoot, 'llms.txt');
    let llmsContent = '';
    if (fs.existsSync(llmsSrc)) {
      llmsContent = fs
        .readFileSync(llmsSrc, 'utf8')
        .replace(/\(docs\/([a-z0-9-]+\.md)\)/gi, `(${SITE_URL}$1)`)
        .replace(
          /\(\.agents\/skills\/agent-board-project-routing\/SKILL\.md\)/g,
          `(${SITE_URL}skills/agent-board-project-routing/SKILL.md)`,
        )
        .replace(/\(CONTRIBUTING\.md\)/g, `(${REPO_URL}/blob/main/CONTRIBUTING.md)`)
        .replace(/\(AGENTS\.md\)/g, `(${REPO_URL}/blob/main/AGENTS.md)`);
      fs.writeFileSync(path.join(outDir, 'llms.txt'), llmsContent, 'utf8');
    }

    // 4. Generate llms-full.txt for agents that prefer a single-fetch full context bundle.
    const sections: string[] = [];
    if (llmsContent) {
      sections.push(llmsContent.trim());
    }
    for (const file of RAW_DOC_ORDER) {
      const src = path.join(docsRoot, file);
      if (fs.existsSync(src)) {
        sections.push(`\n---\n<!-- source: ${SITE_URL}${file} -->\n\n${fs.readFileSync(src, 'utf8').trim()}`);
      }
    }
    fs.writeFileSync(path.join(outDir, 'llms-full.txt'), `${sections.join('\n')}\n`, 'utf8');
  },
});
