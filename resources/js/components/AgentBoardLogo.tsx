import { useId } from 'react';

interface Props {
    className?: string;
}

export function AgentBoardMark({ className = 'h-7 w-7' }: Props) {
    const gradientId = useId();

    return (
        <svg viewBox="0 0 32 32" fill="none" aria-hidden="true" className={`shrink-0 ${className}`}>
            <defs>
                <linearGradient id={gradientId} x1="1" y1="1" x2="31" y2="31" gradientUnits="userSpaceOnUse">
                    <stop offset="0%" stopColor="#2563EB" />
                    <stop offset="100%" stopColor="#1D4ED8" />
                </linearGradient>
            </defs>
            <rect x="1" y="1" width="30" height="30" rx="7.5" fill={`url(#${gradientId})`} />
            <rect x="7.5" y="8" width="4.5" height="16" rx="2.25" fill="#F8FAFC" />
            <rect x="14.5" y="8" width="10" height="4.5" rx="2.25" fill="#F8FAFC" />
            <rect x="14.5" y="14.25" width="7" height="4.5" rx="2.25" fill="#F8FAFC" />
            <circle cx="22.1" cy="21.65" r="2.35" fill="#34D399" />
        </svg>
    );
}
