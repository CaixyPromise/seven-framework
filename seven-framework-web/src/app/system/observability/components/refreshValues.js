// The Framework encodes int64 counters as decimal strings.
export function successRate(p) {
  return Number(p.requests) > 0 ? 100 * (1 - Number(p.failed) / Number(p.requests)) : null;
}

export function averageWait(p) {
  return Number(p.waitCount) > 0 ? p.waitMs / Number(p.waitCount) : null;
}

export function usage(active, limit) {
  return limit > 0 ? (100 * active) / limit : null;
}

export function plotSamples(points, seconds, value) {
  const data = [];
  let last = 0;
  for (const p of points) {
    const at = Date.parse(p.at);
    if (!Number.isFinite(at)) continue;
    if (last && at - last > seconds * 1500) data.push([last + seconds * 1000, null]);
    data.push([at, value(p)]);
    last = at;
  }
  return data;
}
