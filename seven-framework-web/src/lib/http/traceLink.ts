export function traceLink(id?: string) {
  const base = import.meta.env.VITE_TRACE_VIEWER_URL;
  if (!base || !id || !/^[a-f0-9]{32}$/.test(id)) return undefined;
  try {
    const url = new URL(base);
    if (url.protocol !== 'https:' || url.username || url.password) return undefined;
    url.pathname = url.pathname.replace(/\/$/, '') + '/' + id;
    return url.href;
  } catch { return undefined; }
}
