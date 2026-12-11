import { ReactNode, useCallback, useEffect, useRef, useState } from 'react';

interface Props {
    label: string;
    children: ReactNode;
}

// Lets wide data tables scroll sideways inside their card instead of widening the page,
// and shows a subtle visual scroll hint when clipped on narrow screens.
export function TableScroll({ label, children }: Props) {
    const scrollRef = useRef<HTMLDivElement>(null);
    const [canScrollLeft, setCanScrollLeft] = useState(false);
    const [canScrollRight, setCanScrollRight] = useState(false);

    const updateScrollState = useCallback(() => {
        const el = scrollRef.current;
        if (!el) {
            return;
        }
        const maxScroll = el.scrollWidth - el.clientWidth;
        setCanScrollLeft(el.scrollLeft > 4);
        setCanScrollRight(maxScroll > 4 && el.scrollLeft < maxScroll - 4);
    }, []);

    useEffect(() => {
        updateScrollState();
        const el = scrollRef.current;
        if (!el || typeof ResizeObserver === 'undefined') {
            return;
        }
        const observer = new ResizeObserver(updateScrollState);
        observer.observe(el);
        if (el.firstElementChild) {
            observer.observe(el.firstElementChild);
        }
        return () => observer.disconnect();
    }, [updateScrollState]);

    return (
        <div className="relative overflow-hidden rounded-lg border border-studio-border bg-studio-surface">
            <div
                ref={scrollRef}
                role="region"
                aria-label={label}
                tabIndex={0}
                onScroll={updateScrollState}
                className="overflow-x-auto focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-studio-accent"
            >
                {children}
            </div>
            {canScrollRight && (
                <>
                    <div
                        aria-hidden="true"
                        className="pointer-events-none absolute inset-y-0 right-0 w-8 bg-gradient-to-l from-studio-surface to-transparent"
                    />
                    {!canScrollLeft && (
                        <span
                            aria-hidden="true"
                            className="pointer-events-none absolute top-2 right-2 rounded border border-studio-border bg-studio-surface/95 px-1.5 py-0.5 font-mono text-[10px] font-medium text-studio-ink-muted sm:hidden"
                        >
                            Scroll →
                        </span>
                    )}
                </>
            )}
        </div>
    );
}
