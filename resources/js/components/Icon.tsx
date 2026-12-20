const paths = {
    menu: 'M3 5h18M3 12h13M3 19h18',
    close: 'M6 6l12 12M6 18L18 6',
    search: 'M17 10.5a6.5 6.5 0 1 1-13 0 6.5 6.5 0 0 1 13 0ZM15.5 15.5 21 21',
    inbox: 'M3 13l4-9h10l4 9v6a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1ZM3 13h5l2 3h4l2-3h5',
    plus: 'M5 12h14M12 5v14',
    hash: 'M5 8h16M3 16h16M10 3 6 21M18 3l-4 18',
    lock: 'M6 10h12a1 1 0 0 1 1 1v9H5v-9a1 1 0 0 1 1-1ZM8 10V7a4 4 0 0 1 8 0v3M12 14v2',
    folder: 'M3 19V5a1 1 0 0 1 1-1h6l3 3h7a1 1 0 0 1 1 1v11a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1ZM3 10h18',
    command: 'M5 6l6 6-6 6M13 18h7',
    clock: 'M21 12a9 9 0 1 1-18 0 9 9 0 0 1 18 0ZM12 7v5l3 2',
    branch: 'M8 5a2 2 0 1 1-4 0 2 2 0 0 1 4 0ZM6 7v10M8 19a2 2 0 1 1-4 0 2 2 0 0 1 4 0ZM20 5a2 2 0 1 1-4 0 2 2 0 0 1 4 0ZM18 7c0 8-12 2-12 10',
    people: 'M14 7a4 4 0 1 1-8 0 4 4 0 0 1 8 0ZM3 20a7 6 0 0 1 14 0M17 4q5 3 0 7M19 15q2 1 2 5',
    setup: 'M4 5h6q2 0 2 2v13q0-2-2-2H3V5h1ZM12 7q0-2 2-2h7v13h-7q-2 0-2 2',
    logout: 'M10 4H4v16h6M9 12h12m-5-5 5 5-5 5',
    down: 'M6 9l6 6 6-6',
    right: 'M9 6l6 6-6 6',
    back: 'M20 12H4m7-7-7 7 7 7',
    forward: 'M4 12h16m-7-7 7 7-7 7',
    reply: 'M10 5l-7 6 7 6v-4c5 0 9 1 11 5 0-6-3-9-11-9Z',
    send: 'M12 20V4m-7 7 7-7 7 7',
    thread: 'M20 4H4a1 1 0 0 0-1 1v16l5-4h12a1 1 0 0 0 1-1V5a1 1 0 0 0-1-1ZM8 9h8m-8 4h5',
    settings: 'M4 7h3m4 0h9M7 5h4v4H7ZM4 17h9m4 0h3m-7-2h4v4h-4Z',
    filter: 'M3 6h18M6 12h12M9 18h6',
    check: 'm4 12 5 5L20 6',
    warning: 'm12 3 10 17H2ZM12 9v4m0 3v.1',
    info: 'M21 12a9 9 0 1 1-18 0 9 9 0 0 1 18 0ZM12 11v5m0-9v.1',
    copy: 'M9 9h12v12H9ZM15 6V3H3v12h3',
    agent: 'M6 7h12a3 3 0 0 1 3 3v7a3 3 0 0 1-3 3H6a3 3 0 0 1-3-3v-7a3 3 0 0 1 3-3ZM12 7V3H9m-1 9v3m8-3v3',
    at: 'M16 8v6a2.5 2.5 0 0 0 5 0v-2a9 9 0 1 0-4 7.5M16 12a4 4 0 1 1-8 0 4 4 0 0 1 8 0Z',
    sync: 'M5 8a8 8 0 0 1 14-1l2 3m0-6v6h-6M19 16a8 8 0 0 1-14 1l-2-3m0 6v-6h6',
    panel: 'M4 4h16a1 1 0 0 1 1 1v14a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V5a1 1 0 0 1 1-1ZM9 4v16',
    bolt: 'M14 2 4 14h7l-1 8 10-12h-7Z',
    edit: 'm14 5 5 5m-3-7 5 5L8 21H3v-5ZM12 21h9',
    external: 'M13 4h7v7M10 14 20 4M9 5H4v15h15v-5',
    cloud: 'M7 18a5 5 0 1 1 0-10 6 6 0 0 1 11 2 4 4 0 1 1 0 8Z',
    code: 'm7 7-5 5 5 5m10-10 5 5-5 5m-3-14-4 18',
    eye: 'M2 12Q12-3 22 12 12 27 2 12ZM15 12a3 3 0 1 1-6 0 3 3 0 1 1 6 0Z',
} as const;

export type IconName = keyof typeof paths;

export function Icon({ name, size = 17, className = '' }: { name: IconName; size?: number; className?: string }) {
    return (
        <svg
            aria-hidden="true"
            width={size}
            height={size}
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            strokeWidth="1.8"
            strokeLinecap="round"
            strokeLinejoin="round"
            className={`shrink-0 ${className}`}
        >
            <path d={paths[name]} />
        </svg>
    );
}
