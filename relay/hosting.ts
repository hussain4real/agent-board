export const assets = { notFoundHandling: 'single-page-application', runWorkerFirst: ['/api/*', '/mcp'] };

export function pilotEnvironment(env: Record<string, string | undefined>) {
    const { BOARD_PILOT_DATABASE: database, BOARD_PILOT_ORIGIN: origin, BOARD_PILOT_GENERATION: generation } = env;
    if (
        env.BOARD_CF_BUILD !== 'pilot' ||
        !database ||
        !/^[a-f0-9]{8}-(?:[a-f0-9]{4}-){3}[a-f0-9]{12}$/.test(database) ||
        !origin ||
        !/^https:\/\/[a-z0-9.-]+$/.test(origin) ||
        new URL(origin).origin !== origin ||
        !generation ||
        !/^[1-9]\d{0,8}$/.test(generation)
    ) {
        throw new Error('Select a pilot build with an explicit D1 ID, HTTPS origin and generation.');
    }
    return { database, origin, generation };
}
