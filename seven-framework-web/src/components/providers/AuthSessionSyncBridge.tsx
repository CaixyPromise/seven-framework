'use client';

import { useEffect } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import { useQueryClient } from '@tanstack/react-query';
import { useAuthStore } from '@/store/auth';
import { buildLoginRedirectUrl } from '@/lib/auth/navigation';
import { subscribeAuthSessionEvents } from '@/lib/auth/session-sync';
import { parseJwtPayload } from '@/lib/auth/token';
import { requiresAuth } from '@/lib/auth/routes';

export default function AuthSessionSyncBridge() {
  const location = useLocation();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const clearSession = useAuthStore((state) => state.clearSession);

  useEffect(() => {
    return subscribeAuthSessionEvents((event) => {
      if (event.type === 'login') {
        const { accessToken } = useAuthStore.getState();
        if (accessToken && event.subject && parseJwtPayload(accessToken)?.sub !== event.subject) {
          // Discard the old page and its forms without logging out the new account.
          useAuthStore.getState().clearTabSession();
          void queryClient.cancelQueries();
          window.location.replace('/');
        }
        return;
      }
      if (event.type !== 'logout') {
        return;
      }
      clearSession();
      queryClient.clear();
      if (requiresAuth(location.pathname)) {
        navigate(buildLoginRedirectUrl(window.location.href), { replace: true });
      }
    });
  }, [clearSession, location.pathname, navigate, queryClient]);

  return null;
}
