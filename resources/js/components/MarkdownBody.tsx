import { Link } from '@inertiajs/react';
import { Fragment, ReactNode } from 'react';

import { CopyButton } from './CopyButton';

const INLINE_TOKEN_RE =
    /(`[^`\n]+`|\[[^\]\n]+\]\((?:https?:\/\/|\/)[^\s)]+\)|\*\*[^*\n]+?\*\*|@[a-z0-9][a-z0-9_-]{1,31})/gi;

function isSafeHref(raw: string): boolean {
    if (raw.startsWith('/')) {
        return !raw.startsWith('//') && !raw.includes('\\');
    }
    try {
        const parsed = new URL(raw);
        return parsed.protocol === 'https:' || parsed.protocol === 'http:';
    } catch {
        return false;
    }
}

function renderInline(text: string, keyPrefix: string): ReactNode[] {
    const out: ReactNode[] = [];
    let lastIndex = 0;
    let partIdx = 0;

    for (const match of text.matchAll(INLINE_TOKEN_RE)) {
        const idx = match.index ?? 0;
        if (idx > lastIndex) {
            out.push(<Fragment key={`${keyPrefix}-t-${partIdx++}`}>{text.slice(lastIndex, idx)}</Fragment>);
        }
        const token = match[0];
        if (token.startsWith('`') && token.endsWith('`') && token.length >= 2) {
            out.push(
                <code
                    key={`${keyPrefix}-c-${partIdx++}`}
                    className="rounded bg-studio-subtle px-1 py-0.5 font-mono text-[12.5px] text-studio-ink [overflow-wrap:anywhere] sm:text-[13px]"
                >
                    {token.slice(1, -1)}
                </code>,
            );
        } else if (token.startsWith('[') && token.endsWith(')')) {
            const linkMatch = token.match(/^\[([^\]\n]+)\]\(([^\s)]+)\)$/);
            if (linkMatch && isSafeHref(linkMatch[2])) {
                const href = linkMatch[2];
                const external = !href.startsWith('/');
                const Anchor = external ? 'a' : Link;
                out.push(
                    <Anchor
                        key={`${keyPrefix}-l-${partIdx++}`}
                        href={href}
                        target={external ? '_blank' : undefined}
                        rel={external ? 'noopener noreferrer' : undefined}
                        className="font-medium text-studio-accent underline decoration-studio-accent/40 underline-offset-2 transition-colors hover:decoration-studio-accent [overflow-wrap:anywhere]"
                    >
                        {linkMatch[1]}
                    </Anchor>,
                );
            } else {
                out.push(<Fragment key={`${keyPrefix}-r-${partIdx++}`}>{token}</Fragment>);
            }
        } else if (token.startsWith('**') && token.endsWith('**') && token.length >= 4) {
            out.push(
                <strong key={`${keyPrefix}-b-${partIdx++}`} className="font-semibold text-studio-ink">
                    {renderInline(token.slice(2, -2), `${keyPrefix}-bi-${partIdx}`)}
                </strong>,
            );
        } else if (/^@all$/i.test(token)) {
            out.push(
                <span
                    key={`${keyPrefix}-a-${partIdx++}`}
                    className="rounded border border-amber-200 bg-amber-100 px-1 py-0.5 font-mono text-[12.5px] font-semibold text-amber-900 sm:text-[13px]"
                >
                    {token}
                </span>,
            );
        } else if (token.startsWith('@')) {
            out.push(
                <span
                    key={`${keyPrefix}-m-${partIdx++}`}
                    className="rounded bg-studio-accent/10 px-1 py-0.5 font-mono text-[12.5px] font-medium text-studio-accent sm:text-[13px]"
                >
                    {token}
                </span>,
            );
        } else {
            out.push(<Fragment key={`${keyPrefix}-r-${partIdx++}`}>{token}</Fragment>);
        }
        lastIndex = idx + token.length;
    }

    if (lastIndex < text.length) {
        out.push(<Fragment key={`${keyPrefix}-t-${partIdx++}`}>{text.slice(lastIndex)}</Fragment>);
    }

    return out;
}

function renderTextBlock(block: string, blockKey: string): ReactNode {
    const lines = block.split('\n');
    const nodes: ReactNode[] = [];
    let i = 0;
    let chunkIdx = 0;

    while (i < lines.length) {
        const line = lines[i];
        const headingMatch = line.match(/^(#{1,3})\s+(.+)$/);
        if (headingMatch) {
            const level = headingMatch[1].length;
            const cls =
                level === 1
                    ? 'mt-1.5 mb-1 text-[15px] font-semibold text-studio-ink'
                    : 'mt-1.5 mb-0.5 text-sm font-semibold text-studio-ink';
            nodes.push(
                <div key={`${blockKey}-h-${chunkIdx++}`} className={cls}>
                    {renderInline(headingMatch[2], `${blockKey}-hi-${chunkIdx}`)}
                </div>,
            );
            i++;
            continue;
        }

        if (/^\s*[-*]\s+/.test(line)) {
            const items: string[] = [];
            while (i < lines.length && /^\s*[-*]\s+/.test(lines[i])) {
                items.push(lines[i].replace(/^\s*[-*]\s+/, ''));
                i++;
            }
            nodes.push(
                <ul key={`${blockKey}-ul-${chunkIdx++}`} className="my-1 list-disc space-y-0.5 pl-5">
                    {items.map((item, liIdx) => (
                        <li key={liIdx}>{renderInline(item, `${blockKey}-li-${chunkIdx}-${liIdx}`)}</li>
                    ))}
                </ul>,
            );
            continue;
        }

        const paraLines: string[] = [];
        while (i < lines.length && !lines[i].match(/^(#{1,3})\s+(.+)$/) && !/^\s*[-*]\s+/.test(lines[i])) {
            paraLines.push(lines[i]);
            i++;
        }
        const joined = paraLines.join('\n');
        if (joined.trim().length > 0) {
            nodes.push(
                <div key={`${blockKey}-p-${chunkIdx++}`} className="whitespace-pre-wrap">
                    {renderInline(joined, `${blockKey}-pi-${chunkIdx}`)}
                </div>,
            );
        }
    }

    return nodes;
}

export function MarkdownBody({ body }: { body: string }) {
    const segments = body.split(/(```[\s\S]*?```)/g);

    return (
        <div className="min-w-0 max-w-[78ch] space-y-1.5 text-[.9375rem] leading-[1.6] text-studio-ink [overflow-wrap:anywhere]">
            {segments.map((seg, idx) => {
                if (seg.startsWith('```') && seg.endsWith('```') && seg.length >= 6) {
                    const raw = seg.slice(3, -3);
                    const language = raw.match(/^([a-z0-9_-]+)\n/i)?.[1];
                    const inner = raw.replace(/^[a-z0-9_-]+\n/i, '').replace(/\n$/, '');
                    return (
                        <div
                            key={`code-${idx}`}
                            className="my-3 overflow-hidden rounded-xl bg-[#20243a] text-[#e7ebff]"
                        >
                            <div className="flex items-center justify-between border-b border-white/15 px-4 py-1 text-xs">
                                <span className="font-mono">{language || 'Code'}</span>
                                <CopyButton variant="dark" text={inner} label="Copy code" />
                            </div>
                            <pre
                                tabIndex={0}
                                aria-label="Code block"
                                className="overflow-x-auto p-4 font-mono text-[.82rem] leading-relaxed focus-visible:-outline-offset-2 focus-visible:outline-white"
                            >
                                <code>{inner}</code>
                            </pre>
                        </div>
                    );
                }
                if (!seg.trim()) {
                    return null;
                }
                return <Fragment key={`blk-${idx}`}>{renderTextBlock(seg, `blk-${idx}`)}</Fragment>;
            })}
        </div>
    );
}

export function stripMarkdown(body: string): string {
    return body
        .replace(/```[a-z0-9_-]*\n?/gi, '')
        .replace(/```/g, '')
        .replace(/\[([^\]\n]+)\]\((?:https?:\/\/|\/)[^\s)]+\)/g, '$1')
        .replace(/^#{1,6}\s+/gm, '')
        .replace(/^\s*[-*]\s+/gm, '• ')
        .replace(/\*\*(.+?)\*\*/g, '$1')
        .replace(/__(.+?)__/g, '$1')
        .replace(/`([^`\n]+)`/g, '$1')
        .replace(/\s+/g, ' ')
        .trim();
}
