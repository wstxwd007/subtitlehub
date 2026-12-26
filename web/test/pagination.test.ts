import assert from 'node:assert/strict';
import test from 'node:test';
import { clampPage, pageCount, parsePageSize, slicePage, visiblePageNumbers } from '../src/pagination.ts';
import { newestDownloadsFirst, newestTasksFirst } from '../src/task-records.ts';

test('page size accepts saved values and falls back safely', () => {
  for (const size of [20, 50, 100]) assert.equal(parsePageSize(String(size)), size);
  for (const invalid of [null, '', '020', '500', '-1']) assert.equal(parsePageSize(invalid), 20);
});

test('page bounds cover empty results and shrinking sets', () => {
  assert.equal(pageCount(0, 20), 1);
  assert.equal(pageCount(287, 20), 15);
  assert.equal(clampPage(0, 50, 20), 1);
  assert.equal(clampPage(4, 155, 100), 2);
  assert.equal(clampPage(3, 500, 100), 3);
});

test('numeric controls retain the current page near either end', () => {
  assert.deepEqual(visiblePageNumbers(1, 25, 5), [1, 2, 3, 4, 5]);
  assert.deepEqual(visiblePageNumbers(25, 25, 3), [23, 24, 25]);
  assert.deepEqual(visiblePageNumbers(10, 25, 3), [9, 10, 11]);
  assert.deepEqual(visiblePageNumbers(1, 1, 5), [1]);
});

test('sorting keeps API order for equal dates and keeps missing dates at the end', () => {
  const items = [
    { id: 'unknown', started_at: '' },
    { id: 'first', started_at: '2026-11-14T03:30:00Z' },
    { id: 'second', started_at: '2026-11-14T11:30:00+08:00' },
    { id: 'latest', started_at: '2026-11-14T04:30:00Z' }
  ];
  assert.deepEqual(newestTasksFirst(items).map(item => item.id), ['latest', 'first', 'second', 'unknown']);
  assert.equal(items[0].id, 'unknown');
});

test('download history pagination sorts newest first and slices across second page', () => {
  const downloads = Array.from({ length: 25 }, (_, index) => ({
    id: `dl-${String(index + 1).padStart(2, '0')}`,
    created_at: new Date(Date.UTC(2026, 11, 1, 0, index)).toISOString()
  }));
  downloads.push({ id: 'dl-missing-date', created_at: '' });

  const ordered = newestDownloadsFirst(downloads);
  assert.equal(ordered.length, 26);
  assert.equal(ordered[0].id, 'dl-25');
  assert.equal(ordered[ordered.length - 1].id, 'dl-missing-date');

  const page1 = slicePage(ordered, 1, 20);
  const page2 = slicePage(ordered, 2, 20);
  assert.equal(pageCount(ordered.length, 20), 2);
  assert.equal(page1.length, 20);
  assert.equal(page1[0].id, 'dl-25');
  assert.equal(page1[19].id, 'dl-06');
  assert.equal(page2.length, 6);
  assert.equal(page2[0].id, 'dl-05');
  assert.equal(page2[5].id, 'dl-missing-date');

  // Out-of-bounds page clamps to the last available page, and larger page size fits all records on page 1.
  assert.deepEqual(slicePage(ordered, 9, 20).map(item => item.id), page2.map(item => item.id));
  assert.equal(slicePage(ordered, 2, 50).length, 26);
});
