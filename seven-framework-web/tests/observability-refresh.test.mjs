import assert from 'node:assert/strict';
import test from 'node:test';
import { successRate, usage, averageWait, plotSamples } from '../src/app/system/observability/components/refreshValues.js';

test('refresh metrics distinguish missing data, actual errors and idle pools', () => {
  assert.equal(successRate({ requests: '0', failed: '0' }), null);
  assert.equal(successRate({ requests: '4', failed: '1' }), 75);
  assert.equal(usage(0, 20), 0);
  assert.equal(usage(3, 0), null);
  assert.equal(averageWait({ waitMs: 21, waitCount: '3' }), 7);
  assert.equal(averageWait({ waitMs: 0, waitCount: '0' }), null);
});
test('data gaps in permission history have no interpolated value', () => {
  const data = plotSamples([{ at: '2026-11-20T10:00:00Z' }, { at: '2026-11-20T10:02:00Z' }], 30, () => 1);
  assert.deepEqual(data.map(p => p[1]), [1, null, 1]);
});
