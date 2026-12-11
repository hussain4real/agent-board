import { ReactNode } from 'react';

interface Props {
    label: string;
    children: ReactNode;
}

// Lets wide data tables scroll sideways inside their card instead of widening the page.
export function TableScroll({ label, children }: Props) {
    return (
        <div
            role="region"
            aria-label={label}
            tabIndex={0}
            className="overflow-x-auto rounded-lg border border-studio-border bg-studio-surface focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-studio-accent"
        >
            {children}
        </div>
    );
}
