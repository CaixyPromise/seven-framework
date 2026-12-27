// The server labels buckets in UTC. Use the same local clock as the update time.
export function trendLabels(points) {
  const dates = points.map(({ bucketStart }) => new Date(bucketStart));
  const days = dates[dates.length - 1] - dates[0] >= 86400000;
  const formatter = new Intl.DateTimeFormat('zh-CN', {
    ...(days ? { month: '2-digit', day: '2-digit' } : {}),
    hourCycle: 'h23', hour: '2-digit', minute: '2-digit',
  });
  return dates.map((date, i) => Number.isNaN(date.getTime())
    ? String(points[i].bucketLabel ?? '') : formatter.format(date));
}
