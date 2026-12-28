export const PUBLIC_ROUTES = new Set<string>([
  '/login',
  '/setup',
  '/passkey-bridge',
  '/oidc/callback/authorization-console',
]);

const PUBLIC_ROUTE_PREFIXES = ['/oauth/landing/'];

export function isPublicRoute(pathname: string | null | undefined) {
  if (!pathname) return false;
  const cleanPath = pathname.split('?')[0];
  return PUBLIC_ROUTES.has(cleanPath) || PUBLIC_ROUTE_PREFIXES.some((prefix) => cleanPath.startsWith(prefix));
}

export function requiresAuth(pathname: string | null | undefined) {
  return !isPublicRoute(pathname);
}

// Mirrors the server's provider code and managed Hub owner formats.
// The server verifies provider availability and callback state.
export function isExternalProviderCode(code: string) {
  return /^(?:[a-z][a-z0-9-]{1,62}|hub:[a-z0-9][a-z0-9._-]{1,59})$/.test(code);
}
