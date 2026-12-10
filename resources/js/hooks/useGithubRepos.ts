import { useCallback, useEffect, useState } from 'react';

import type { GithubRepoOption } from '../types/board';

function readXsrfToken(): string {
    if (typeof document === 'undefined') {
        return '';
    }
    const match = document.cookie.match(/(?:^|;\s*)XSRF-TOKEN=([^;]+)/);
    return match ? decodeURIComponent(match[1]) : '';
}

let cachedOAuthRepos: GithubRepoOption[] = [];
let hasCachedOAuthRepos = false;

export function clearGithubReposCache(): void {
    cachedOAuthRepos = [];
    hasCachedOAuthRepos = false;
}

export function useGithubRepos(connected: boolean) {
    const [repos, setRepos] = useState<GithubRepoOption[]>(() =>
        connected && hasCachedOAuthRepos ? cachedOAuthRepos : [],
    );
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const [source, setSource] = useState<'oauth' | 'pat' | null>(() =>
        connected && hasCachedOAuthRepos ? 'oauth' : null,
    );
    const [needsConnect, setNeedsConnect] = useState(!connected);

    useEffect(() => {
        if (!connected) {
            clearGithubReposCache();
            setNeedsConnect(true);
            if (source === 'oauth') {
                setRepos([]);
                setSource(null);
            }
        } else {
            setNeedsConnect(false);
            if (hasCachedOAuthRepos && source !== 'pat') {
                setRepos(cachedOAuthRepos);
                setSource('oauth');
            }
        }
    }, [connected, source]);

    const fetchRepos = useCallback(async (pat?: string, force = false) => {
        const cleanPat = pat?.trim() ?? '';
        if (!cleanPat && !force && hasCachedOAuthRepos) {
            setRepos(cachedOAuthRepos);
            setSource('oauth');
            setNeedsConnect(false);
            setError(null);
            return;
        }

        setLoading(true);
        setError(null);
        try {
            const xsrf = readXsrfToken();
            const response = await fetch('/integrations/github/repos', {
                method: cleanPat ? 'POST' : 'GET',
                credentials: 'same-origin',
                headers: {
                    Accept: 'application/json',
                    ...(cleanPat ? { 'Content-Type': 'application/json' } : {}),
                    ...(cleanPat && xsrf ? { 'X-XSRF-TOKEN': xsrf } : {}),
                },
                ...(cleanPat ? { body: JSON.stringify({ access_token: cleanPat }) } : {}),
            });
            const data = (await response.json()) as {
                repos?: GithubRepoOption[];
                source?: 'oauth' | 'pat';
                needs_connect?: boolean;
                error?: string;
            };
            const list = data.repos ?? [];
            if (!cleanPat && response.ok && !data.error && !data.needs_connect) {
                cachedOAuthRepos = list;
                hasCachedOAuthRepos = true;
            }
            setRepos(list);
            setSource(data.source ?? null);
            setNeedsConnect(Boolean(data.needs_connect));
            setError(data.error ?? (!response.ok ? 'Could not load repositories from GitHub right now.' : null));
        } catch {
            setError('Could not load repositories from GitHub right now.');
        } finally {
            setLoading(false);
        }
    }, []);

    return {
        repos,
        loading,
        error,
        source,
        needsConnect,
        fetchRepos,
    };
}
