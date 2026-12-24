import { Board, check, integer, json, string, type Body } from './runtime.ts';
import { guardUser, type Principal } from './auth.ts';
import { isConflict } from './sync.ts';

const minute = 60000,
    day = 1440 * minute;
function field(value: string, low: number, high: number) {
    const set = new Set<number>();
    for (const part of value.split(',')) {
        const m = /^(\*|\d+)(?:-(\d+))?(?:\/(\d+))?$/.exec(part);
        check(m && !(m[1] === '*' && m[2]), 'Check your schedule.');
        const step = Number(m[3] ?? 1);
        const start = m[1] === '*' ? low : Number(m[1]);
        const end = m[2] ? Number(m[2]) : m[1] === '*' || step > 1 ? high : start;
        check(
            start >= low && end <= high && start <= end && Number.isSafeInteger(step) && step > 0,
            'Check your schedule.',
        );
        for (let i = start; i <= end; i += step) set.add(high === 7 && i === 7 ? 0 : i);
    }
    return [...set].sort((x, y) => x - y);
}

// Match the existing five-field scheduler, including its day AND weekday
// semantics. Derive wall times from UTC so repeated and skipped hours work.
export function nextRun(expr: string, zone: string, after: number) {
    const parts = expr.trim().split(/\s+/);
    check(parts.length === 5, 'Use five schedule fields.');
    const minutes = field(parts[0], 0, 59),
        hours = field(parts[1], 0, 23),
        days = field(parts[2], 1, 31),
        months = field(parts[3], 1, 12),
        weekdays = field(parts[4], 0, 7);
    let format: Intl.DateTimeFormat;
    try {
        format = new Intl.DateTimeFormat('en-US', {
            timeZone: zone,
            year: 'numeric',
            month: 'numeric',
            day: 'numeric',
            hour: 'numeric',
            minute: 'numeric',
            hourCycle: 'h23',
        });
    } catch {
        throw new RangeError('Invalid time zone');
    }
    const wall = (ms: number) => {
        const p = Object.fromEntries(format.formatToParts(ms).map((v) => [v.type, Number(v.value)]));
        return Date.UTC(p.year, p.month - 1, p.day, p.hour, p.minute);
    };
    const start = (Math.floor(after / minute) + 1) * minute;
    const first = wall(start);
    for (let date = Math.floor(first / day) * day; date < first + 1462 * day; date += day) {
        const d = new Date(date);
        if (
            !days.includes(d.getUTCDate()) ||
            !months.includes(1 + d.getUTCMonth()) ||
            !weekdays.includes(d.getUTCDay())
        )
            continue;
        const offsets = new Set([date - day, date, date + day, date + 2 * day].map((t) => wall(t) - t));
        let best = Infinity;
        for (const offset of offsets) {
            outer: for (const hour of hours) {
                for (const min of minutes) {
                    const local = date + (hour * 60 + min) * minute;
                    const instant = local - offset;
                    if (instant < start) continue;
                    if (instant >= best) break outer;
                    if (wall(instant) === local) {
                        best = instant;
                        break outer;
                    }
                }
            }
        }
        if (Number.isFinite(best)) return best;
    }
    throw new RangeError('No occurrence in the next four years.');
}
type Schedule = { id: number; next_at: number; timezone: string; cron_expr: string; version: number };
const accessible = `FROM schedules s JOIN threads t ON t.id=s.thread_id
    JOIN identities a ON a.id=s.owner JOIN identities i ON i.id=s.target
    JOIN access x ON x.owner=a.owner AND x.channel_id=t.channel_id
    JOIN access y ON y.owner=i.owner AND y.channel_id=t.channel_id
    JOIN projects p ON p.id=t.project_id
    WHERE t.closed=0 AND a.archived=0 AND i.archived=0 AND i.vendor<>'human' AND p.archived=0
    AND (x.personal IS NOT NULL OR x.project_id=p.id)`;

export async function createSchedule(b: Board, u: Principal, body: Body) {
    const expr = string(body.cron_expr, 100),
        zone = string(body.timezone, 60);
    const op = string(body.op_id, 64);
    check(/^[a-zA-Z0-9_-]{16,64}$/.test(op), 'Use a stable schedule operation ID.');
    const input = [
        u.actor,
        op,
        integer(body.target),
        integer(body.thread_id),
        string(body.name),
        string(body.body, 8192),
        expr,
        zone,
    ];
    const result = await b.batch([
        guardUser(b, u),
        b.sql(
            `INSERT INTO schedules(owner,op_id,target,thread_id,name,body,cron_expr,timezone,next_at)
            VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT(owner,op_id) DO NOTHING`,
            ...input,
            nextRun(expr, zone, b.now),
        ),
        b.assert(
            `EXISTS(SELECT 1 ${accessible} AND s.owner=? AND s.op_id=? AND s.target=? AND s.thread_id=?
           AND s.name=? AND s.body=? AND s.cron_expr=? AND s.timezone=?)`,
            ...input,
        ),
        b.sql('SELECT id,next_at,enabled FROM schedules WHERE owner=? AND op_id=?', u.actor, op),
    ]);
    return json(result[3].results[0], 201);
}
export async function cancelSchedule(b: Board, u: Principal, id: number) {
    await b.batch([
        guardUser(b, u),
        b.sql('UPDATE schedules SET enabled=0,version=version+1 WHERE owner=? AND id=? AND enabled=1', u.actor, id),
        b.assert('EXISTS(SELECT 1 FROM schedules WHERE owner=? AND id=? AND enabled=0)', u.actor, id),
    ]);
    return json({ id, enabled: 0 });
}
async function fire(b: Board, s: Schedule) {
    const source = `schedule/${s.id}/${s.next_at}`;
    // As in the existing scheduler, one overdue occurrence represents the
    // outage. Its original due time still governs channel activation.
    const next = nextRun(s.cron_expr, s.timezone, b.now);
    await b.batch([
        b.sql(
            `UPDATE schedules SET next_at=? WHERE id=? AND enabled=1 AND next_at=? AND version=? AND next_at<=?`,
            next,
            s.id,
            s.next_at,
            s.version,
            b.now,
        ),
        b.assert('changes()=1'),
        b.sql(
            `INSERT INTO messages(thread_id,author,body,kind,source,created_at)
            SELECT t.id,a.id,s.body,'schedule',?,? ${accessible} AND s.id=?`,
            source,
            b.now,
            s.id,
        ),
        b.assert('changes()=1'),
        b.sql(
            `INSERT INTO occurrences(schedule_id,instant,message_id) SELECT ?,?,id FROM messages WHERE source=?`,
            s.id,
            s.next_at,
            source,
        ),
        b.sql(
            `INSERT INTO deliveries(parent_id,target,created_at)
            SELECT m.id,s.target,? FROM messages m JOIN schedules s ON s.id=? WHERE m.source=?`,
            s.next_at,
            s.id,
            source,
        ),
    ]);
}
export async function tick(b: Board) {
    await b.authorized();
    const due = await b.all<Schedule>(
        `SELECT s.id,s.next_at,s.timezone,s.cron_expr,s.version ${accessible}
        AND s.enabled=1 AND s.next_at<=? ORDER BY s.next_at,s.id LIMIT 8`,
        b.now,
    );
    let count = 0;
    for (const item of due) {
        try {
            await fire(b, item);
            count++;
        } catch (e) {
            if (!isConflict(e)) throw e;
        }
    }
    if (new Date(b.now).getUTCMinutes() === 0) {
        await b.batch([
            b.sql('DELETE FROM auth_windows WHERE expires_at<=?', b.now),
            b.sql('DELETE FROM oauth WHERE expires_at<=?', b.now),
            b.sql('DELETE FROM sessions WHERE expires_at<=?', b.now),
            b.sql('DELETE FROM invitations WHERE expires_at<=?', b.now),
            b.sql('DELETE FROM pairings WHERE expires_at<=? AND confirmed_at IS NULL', b.now),
        ]);
    }
    return count;
}
