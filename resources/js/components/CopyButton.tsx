import { useEffect, useRef, useState } from 'react';

interface CopyButtonProps {
    text: string;
    label?: string;
    copiedLabel?: string;
    variant?: 'primary' | 'secondary' | 'dark';
    className?: string;
}

async function copyTextWithFallback(text: string): Promise<boolean> {
    try {
        if (navigator.clipboard?.writeText) {
            await navigator.clipboard.writeText(text);
            return true;
        }
    } catch {
        // Fall through to execCommand fallback for non-HTTPS / restricted contexts.
    }

    try {
        const el = document.createElement('textarea');
        el.value = text;
        el.setAttribute('readonly', '');
        el.style.position = 'fixed';
        el.style.top = '-9999px';
        el.style.left = '-9999px';
        el.style.opacity = '0';
        document.body.appendChild(el);
        el.focus();
        el.select();
        const ok = document.execCommand('copy');
        document.body.removeChild(el);
        return ok;
    } catch {
        return false;
    }
}

export function CopyButton({
    text,
    label = 'Copy',
    copiedLabel = 'Copied!',
    variant = 'secondary',
    className = '',
}: CopyButtonProps) {
    const [copied, setCopied] = useState(false);
    const timerRef = useRef<number | null>(null);

    useEffect(() => {
        return () => {
            if (timerRef.current !== null) {
                window.clearTimeout(timerRef.current);
            }
        };
    }, []);

    async function handleCopy() {
        const ok = await copyTextWithFallback(text);
        if (!ok) {
            return;
        }
        setCopied(true);
        if (timerRef.current !== null) {
            window.clearTimeout(timerRef.current);
        }
        timerRef.current = window.setTimeout(() => {
            setCopied(false);
            timerRef.current = null;
        }, 1800);
    }

    const baseVariant =
        variant === 'primary'
            ? 'shrink-0 rounded-md bg-indigo-600 px-3 py-1.5 text-xs font-semibold text-white transition-colors duration-150 hover:bg-indigo-700'
            : variant === 'dark'
              ? 'shrink-0 rounded border border-[#2A3140] bg-[#12151B] px-3 py-1.5 text-[13px] font-medium text-[#F1F3F6] transition-colors duration-150 hover:border-[#3B82F6] motion-reduce:transition-none'
              : 'shrink-0 rounded border border-studio-border-strong bg-studio-bg px-3 py-1.5 text-[11px] font-medium text-studio-ink transition-colors duration-150 hover:border-studio-accent hover:text-studio-accent sm:py-1';

    return (
        <button
            type="button"
            onClick={() => void handleCopy()}
            aria-live="polite"
            className={`${baseVariant} focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-studio-accent ${className}`.trim()}
        >
            {copied ? copiedLabel : label}
        </button>
    );
}
