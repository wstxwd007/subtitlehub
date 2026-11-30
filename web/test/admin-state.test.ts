import assert from 'node:assert/strict';
import test from 'node:test';

import { mediaRefreshRetryDelay, normalizeArray, normalizeMediaItems, normalizeOverviewResponse } from '../src/admin-state.ts';

test('normalizes empty overview collections returned as null', () => {
  const overview = normalizeOverviewResponse<{ id: string }, { id: string }>({
    version: '0.2.24',
    uptime_seconds: 12,
    scanning: false,
    counters: null,
    provider_status: null,
    recent_tasks: null
  });
  assert.deepEqual(overview.provider_status, []);
  assert.deepEqual(overview.recent_tasks, []);
  assert.equal(overview.counters.failed, 0);
});

test('normalizes null task and download collections', () => {
  assert.deepEqual(normalizeArray(null), []);
  assert.deepEqual(normalizeArray(undefined), []);
  assert.deepEqual(normalizeArray([{ id: 1 }]), [{ id: 1 }]);
});

test('rejects a malformed overview envelope', () => {
  assert.throws(() => normalizeOverviewResponse(null), /响应格式无效/);
});

test('normalizes null media collections from a reused index', () => {
  const items = normalizeMediaItems<{
    path: string;
    subtitles: Array<{ name: string }>;
    embedded_subtitles: Array<{ index: number }>;
    genres: string[];
  }>([{
    path: '/media/Movie.mkv',
    subtitles: null,
    embedded_subtitles: null,
    genres: null
  }]);

  assert.equal(items.length, 1);
  assert.deepEqual(items[0].subtitles, []);
  assert.deepEqual(items[0].embedded_subtitles, []);
  assert.deepEqual(items[0].genres, []);
});

test('drops malformed media rows before they reach folder and card derivation', () => {
  const items = normalizeMediaItems<{ path: string; id: string; media_id: string }>([
    null,
    { title: 'missing path' },
    { path: '/media/Legacy.RMVB', subtitles: null }
  ]);
  assert.equal(items.length, 1);
  assert.equal(items[0].id, '/media/Legacy.RMVB');
  assert.equal(items[0].media_id, '/media/Legacy.RMVB');
});

test('backs off media refresh polling after transient failures', () => {
  assert.equal(mediaRefreshRetryDelay(0), 1200);
  assert.equal(mediaRefreshRetryDelay(1), 1200);
  assert.equal(mediaRefreshRetryDelay(2), 2400);
  assert.equal(mediaRefreshRetryDelay(3), 4800);
  assert.equal(mediaRefreshRetryDelay(4), 9600);
  assert.equal(mediaRefreshRetryDelay(5), 15000);
  assert.equal(mediaRefreshRetryDelay(99), 15000);
  assert.equal(mediaRefreshRetryDelay(-1), 1200);
});
