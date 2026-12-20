import { MouseEvent, ReactNode, useCallback, useEffect, useRef } from 'react';

interface Props {
    id: string;
    label: string;
    open: boolean;
    onClose: () => void;
    children: (requestClose: () => void) => ReactNode;
}

const nextFrame = () =>
    new Promise<void>((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve())));

// Swipeable off-canvas drawer: a modal <dialog> wrapping a two-stop horizontal
// scroll-snap track, so the browser drives the swipe gesture natively.
export function NavDrawer({ id, label, open, onClose, children }: Props) {
    const dialogRef = useRef<HTMLDialogElement>(null);
    const scrollerRef = useRef<HTMLDivElement>(null);
    const sheetRef = useRef<HTMLDivElement>(null);
    // The sheet reports "closed" before it slides in; only honour that once the
    // drawer has fully opened or a close was explicitly requested.
    const settledOpenRef = useRef(false);
    const closingRef = useRef(false);
    const onCloseRef = useRef(onClose);
    onCloseRef.current = onClose;

    const requestClose = useCallback(() => {
        const scroller = scrollerRef.current;
        if (!scroller || !dialogRef.current?.open) return;
        if (!settledOpenRef.current || window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
            onCloseRef.current();
            return;
        }
        closingRef.current = true;
        scroller.scrollTo({ left: scroller.offsetWidth, behavior: 'auto' });
    }, []);

    useEffect(() => {
        const dialog = dialogRef.current;
        const scroller = scrollerRef.current;
        if (!dialog || !scroller) return;

        if (!open) {
            if (dialog.open) dialog.close();
            return;
        }
        if (dialog.open) return;

        settledOpenRef.current = false;
        closingRef.current = false;
        dialog.showModal();

        let cancelled = false;
        void (async () => {
            if (
                !CSS.supports('scroll-initial-target', 'nearest') &&
                !window.matchMedia('(prefers-reduced-motion: reduce)').matches
            ) {
                scroller.scrollTo({ left: scroller.offsetWidth, behavior: 'instant' });
                await nextFrame();
            }
            if (!cancelled) scroller.scrollTo({ left: 0, behavior: 'auto' });
        })();

        return () => {
            cancelled = true;
        };
    }, [open]);

    useEffect(() => {
        const dialog = dialogRef.current;
        const sheet = sheetRef.current;
        if (!dialog || !sheet) return;

        const visibleThreshold = 1 / window.innerWidth;
        const observer = new IntersectionObserver(
            (entries) => {
                const entry = entries.at(-1);
                if (!entry || !dialog.open) return;
                if (entry.intersectionRatio === 1) {
                    settledOpenRef.current = true;
                    closingRef.current = false;
                } else if (
                    entry.intersectionRatio < visibleThreshold &&
                    (settledOpenRef.current || closingRef.current)
                ) {
                    dialog.close();
                    onCloseRef.current();
                }
            },
            { root: dialog, threshold: [visibleThreshold, 1] },
        );
        observer.observe(sheet);
        return () => observer.disconnect();
    }, []);

    useEffect(() => {
        const dialog = dialogRef.current;
        const scroller = scrollerRef.current;
        const sheet = sheetRef.current;
        if (!dialog || !scroller || !sheet || CSS.supports('animation-timeline: scroll()')) return;

        const onScroll = () => {
            const ratio = Math.max(0, 1 - scroller.scrollLeft / sheet.offsetWidth);
            dialog.style.setProperty('--drawer-backdrop', String(ratio));
        };
        scroller.addEventListener('scroll', onScroll, { passive: true });
        return () => scroller.removeEventListener('scroll', onScroll);
    }, []);

    function handleClick(event: MouseEvent<HTMLDialogElement>) {
        const target = event.target as Node;
        if (!sheetRef.current?.contains(target)) {
            requestClose();
            return;
        }
        if (target instanceof Element && target.closest('a[href]')) {
            requestClose();
        }
    }

    return (
        <dialog
            ref={dialogRef}
            id={id}
            aria-label={label}
            className="nav-drawer"
            onClick={handleClick}
            onCancel={(event) => {
                if (event.cancelable) {
                    event.preventDefault();
                    onCloseRef.current();
                }
            }}
            onClose={() => {
                if (open) onCloseRef.current();
            }}
        >
            <div ref={scrollerRef} className="nav-drawer-scroller">
                <div ref={sheetRef} className="nav-drawer-sheet">
                    {children(requestClose)}
                </div>
            </div>
        </dialog>
    );
}
