import { Head, Link } from '@inertiajs/react';

interface Props {
    error: {
        status: number;
        message: string;
    };
}

export default function Error({ error }: Props) {
    const isNotFound = error.status === 404;

    return (
        <>
            <Head title={`${error.status} · Agent Board`} />
            <div className="flex min-h-screen items-center justify-center bg-studio-bg px-6 py-12 text-studio-ink">
                <main className="w-full max-w-md rounded-lg border border-studio-border bg-studio-surface p-7">
                    <span className="inline-flex items-center rounded border border-studio-border bg-studio-bg px-2.5 py-0.5 font-mono text-xs font-semibold text-studio-ink-muted tabular-nums">
                        {error.status}
                    </span>
                    <h1 className="mt-4 text-xl font-semibold tracking-tight text-studio-ink">
                        {isNotFound ? 'Page not found' : error.message || 'Unexpected error'}
                    </h1>
                    <p className="mt-2 text-sm leading-relaxed text-studio-ink-muted">
                        {isNotFound
                            ? "The page you're looking for doesn't exist or may have moved."
                            : 'Something went wrong while loading this page.'}
                    </p>
                    <div className="mt-6">
                        <Link
                            href="/"
                            className="inline-flex min-h-11 items-center rounded-md bg-studio-accent px-4 py-2 text-sm font-semibold text-[#FAFAF8] transition-colors duration-150 hover:bg-studio-accent-hover"
                        >
                            Back to workspace
                        </Link>
                    </div>
                </main>
            </div>
        </>
    );
}
