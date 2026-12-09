interface Props {
    error: {
        status: number;
        message: string;
    };
}

export default function Error({ error }: Props) {
    return (
        <div className="flex min-h-screen items-center justify-center bg-studio-bg px-6 text-studio-ink">
            <main className="flex items-center gap-4 text-studio-ink-muted">
                <span className="border-r border-studio-border pr-4 font-mono text-lg font-semibold text-studio-ink tabular-nums">
                    {error.status}
                </span>
                <p className="text-sm">{error.message}</p>
            </main>
        </div>
    );
}
