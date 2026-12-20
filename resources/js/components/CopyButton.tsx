import { Icon } from './Icon';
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
        const active = document.activeElement;
        (active?.closest('dialog') ?? document.body).appendChild(el);
        try {
            el.focus();
            el.select();
            return document.execCommand('copy');
        } finally {
            el.remove();
            if (active instanceof HTMLElement) active.focus({ preventScroll: true });
        }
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
    const [status, setStatus] = useState<'idle' | 'copied' | 'failed'>('idle');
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
        setStatus(ok ? 'copied' : 'failed');
        if (timerRef.current !== null) {
            window.clearTimeout(timerRef.current);
        }
        timerRef.current = window.setTimeout(() => {
            setStatus('idle');
            timerRef.current = null;
        }, 1800);
    }

    const baseVariant =
        variant === 'dark'
            ? 'inline-flex shrink-0 items-center justify-center gap-1.5 rounded-md px-2 py-1.5 text-xs font-medium text-indigo-50 hover:bg-white/10 focus-visible:outline-white'
            : variant === 'primary'
              ? 'btn btn-primary'
              : 'btn btn-sm';
    return (
        <button
            type="button"
            onClick={() => void handleCopy()}
            aria-live="polite"
            className={`${baseVariant} ${className}`.trim()}
        >
            <Icon name={status === 'copied' ? 'check' : status === 'failed' ? 'warning' : 'copy'} size={14} />
            {status === 'failed' ? 'Copy failed. Select the text.' : status === 'copied' ? copiedLabel : label}
        </button>
    );
}
