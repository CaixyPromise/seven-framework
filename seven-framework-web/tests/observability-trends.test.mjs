import assert from 'node:assert/strict';
import test from 'node:test';
import { trendLabels } from '../src/app/system/observability/components/trendLabels.js';

test('trend labels use local time and distinguish dates across 24 hours', () => {
  const points = ['2026-12-20T03:18:00Z', '2026-12-21T03:18:00Z'].map(bucketStart => ({ bucketStart }));
  const labels = trendLabels(points);
  assert.notEqual(labels[0], labels[1]);
  const expected = new Date(points[0].bucketStart).toLocaleTimeString('zh-CN', {
    hour: '2-digit', minute: '2-digit', hourCycle: 'h23',
  });
  assert.equal(trendLabels(points.slice(0, 1))[0], expected);
});

test('charts accept older labels, incomplete timestamps and empty responses', () => {
  assert.deepEqual(trendLabels([]), []);
  assert.deepEqual(trendLabels([{ bucketLabel: '12:00' }, { bucketStart: 'invalid', bucketLabel: '12:10' }]), ['12:00', '12:10']);
});
