import { hash, secret, type Database } from '../worker/runtime.ts';

// Operator-side fixture for a new, isolated database after migrations.
// Kept outside the Worker bundle. No account, remote endpoint or delivery
// channel is selected here. The caller must keep the one-use codes private.
export const pilot = 'pilot-locomart';

export async function initializePilot(db: Database, members: readonly string[], now: number) {
    const emails = members.map((email) => email.trim().toLowerCase());
    if (
        !Number.isSafeInteger(now) ||
        now <= 0 ||
        emails.length !== 2 ||
        new Set(emails).size !== 2 ||
        !emails.every(
            (email) => /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email) && email.length <= 254 && !email.includes('\0'),
        )
    ) {
        throw new Error('Use two distinct test accounts.');
    }
    const codes = emails.map(() => secret());
    const invitations = await Promise.all(
        emails.map(async (email, index) =>
            db
                .prepare('INSERT INTO invitations(digest,email,expires_at) VALUES(?,?,?)')
                .bind(await hash(codes[index]), email, now + 600000),
        ),
    );
    const empty = [
        'workspace',
        'users',
        'invitations',
        'projects',
        'channels',
        'identities',
        'pairings',
        'schedules',
        'deliveries',
    ]
        .map((table) => `NOT EXISTS (SELECT 1 FROM ${table})`)
        .join(' AND ');
    await db.batch([
        db.prepare(`INSERT INTO assertion(valid) SELECT ${empty}`),
        db
            .prepare("INSERT INTO workspace(singleton,id,name,authority) VALUES(1,?,'Locomart test','pilot')")
            .bind(pilot),
        ...invitations,
    ]);
    return codes;
}
// The initial invitation cannot be replayed as a login code. The operator
// may issue a fresh short-lived code only for an existing active member.
export async function issuePilotSignIn(db: Database, generation: number, address: string, now: number) {
    if (!Number.isSafeInteger(generation) || generation < 1 || !Number.isSafeInteger(now) || now <= 0)
        throw new Error('Invalid pilot request.');
    const email = address.trim().toLowerCase();
    const code = secret();
    await db.batch([
        db
            .prepare(`INSERT INTO assertion(valid) SELECT EXISTS(SELECT 1 FROM workspace WHERE id=? AND authority='pilot' AND generation=?)
            AND EXISTS(SELECT 1 FROM users u JOIN identities i ON u.id=i.owner
            WHERE u.email=? AND u.active=1 AND i.vendor='human' AND i.archived=0)`)
            .bind(pilot, generation, email),
        db.prepare('DELETE FROM invitations WHERE email=? AND used_at IS NULL').bind(email),
        db
            .prepare('INSERT INTO invitations(digest,email,expires_at) VALUES(?,?,?)')
            .bind(await hash(code), email, now + 600000),
    ]);
    return code;
}
