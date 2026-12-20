import type { FlashData, Identity, User } from '../types/board';

export function canManageIdentity(user: User | null, identity?: Identity | null) {
    if (!user || !identity || identity.is_archived) return false;
    return (identity.owner_user_id ?? identity.user_id) === user.id;
}

export function readIssuedToken(flash: unknown) {
    const issued = (flash as FlashData | null)?.new_token;
    if (
        typeof issued?.handle !== 'string' ||
        !issued.handle ||
        typeof issued.token !== 'string' ||
        !issued.token ||
        (issued.vendor !== undefined && typeof issued.vendor !== 'string')
    )
        return undefined;
    return issued;
}
