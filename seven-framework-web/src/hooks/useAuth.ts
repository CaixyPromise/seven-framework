'use client';

import axios from 'axios';
import { useCallback, useEffect } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { refreshAccessToken } from '@/api/request';
import { isTransientReadError } from '@/lib/http/error-semantics';
import {
  fetchCurrentUser,
  normalizeCurrentUser,
} from '@/services/auth';
import { hasPermission as matchPermission } from '@/lib/auth/permissions';
import { broadcastAuthSessionEvent } from '@/lib/auth/session-sync';
import { readAuthModeHint } from '@/lib/auth/session-hint';
import { useAuthStore } from '@/store/auth';
import { ssoLogout } from '@/api/ssoController';

export const CURRENT_USER_QUERY_KEY = ['auth', 'currentUser'];
export const AUTH_MENUS_QUERY_KEY = ['auth', 'menus'];

// A dropped background /me response must not tear down the session that
// owns SSE recovery. Bootstrap and explicit authentication errors still fail closed.
function isTransientUserRead(error: unknown) {
  if (axios.isAxiosError(error)) {
    return !error.response || error.response.status === 429 || error.response.status >= 500;
  }
  return isTransientReadError(error);
}

export function useCurrentUser(enabled = true) {
  const setUser = useAuthStore((state) => state.setUser);
  const clearSession = useAuthStore((state) => state.clearSession);

  const shouldFetch = enabled && typeof window !== 'undefined';

  const query = useQuery({
    queryKey: CURRENT_USER_QUERY_KEY,
    queryFn: async ({ signal }) => {
      try {
        const authState = useAuthStore.getState();
        if (!authState.accessToken) {
          const authModeHint = readAuthModeHint();
          if (authModeHint !== 'sso') {
            return null;
          }
          await refreshAccessToken();
        }

        const { data } = await fetchCurrentUser({ skipAuthRedirect: true, signal });
        signal.throwIfAborted();
        const normalized = data ? normalizeCurrentUser(data) : null;
        setUser(normalized);
        return normalized;
      } catch (error) {
        const { user, accessToken } = useAuthStore.getState();
        if (!signal.aborted && !(user && accessToken && isTransientUserRead(error))) {
          clearSession();
        }
        throw error;
      }
    },
    enabled: shouldFetch,
    retry: 0,
    staleTime: 15_000,
    refetchOnWindowFocus: 'always',
  });

  useEffect(() => {
    if (!shouldFetch) {
      return;
    }
    if (query.data === undefined) {
      return;
    }
    setUser(query.data ?? null);
  }, [query.data, setUser, shouldFetch]);

  return query;
}

export function useLogoutMutation({ alreadyRevoked = false } = {}) {
  const queryClient = useQueryClient();
  const clearSession = useAuthStore((state) => state.clearSession);

  return useMutation({
    mutationKey: ['auth', 'logout'],
    mutationFn: async () => {
      let remoteSuccess = true;
      try {
        const { accessToken } = useAuthStore.getState();
        // Password changes revoke all sessions in the update transaction.
        if (!alreadyRevoked) await ssoLogout(accessToken);
      } catch (error) {
        remoteSuccess = false;
        console.warn('Remote logout failed, local session has been cleared.', error);
      } finally {
        clearSession();
        broadcastAuthSessionEvent({
          type: 'logout',
          at: Date.now(),
        });
      }
      return { remoteSuccess };
    },
    onSuccess: () => {
      queryClient.removeQueries({ queryKey: CURRENT_USER_QUERY_KEY });
    },
  });
}

export function useAuthorization() {
  const user = useAuthStore((state) => state.user);

  const hasPermission = useCallback(
    (permission: string) => matchPermission(user?.permissions, permission),
    [user?.permissions],
  );

  const hasRole = useCallback(
    (role: string) => user?.roleCodes?.includes(role) ?? false,
    [user?.roleCodes],
  );

  return {
    user,
    isLoggedIn: !!user,
    hasPermission,
    hasRole,
  };
}
