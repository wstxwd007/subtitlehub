import assert from 'node:assert/strict';
import test from 'node:test';

import {
  normalizeDownloadRecords,
  normalizeTaskRecords,
  shortTaskTarget,
  taskStatusLabel,
  taskSummaryMetrics,
  taskTargetPaths,
  taskTypeLabel
} from '../src/task-records.ts';

test('normalizes task collections and optional nested collections', () => {
  assert.deepEqual(normalizeTaskRecords(null), []);
  const tasks = normalizeTaskRecords<ArrayTask>([{
    id: 'scan-1', type: 'scan', target: '/media/电影', targets: null,
    summary: { indexed: 12, processed: 0, broken: 'value' }
  }, null]);
  assert.equal(tasks.length, 1);
  assert.deepEqual(tasks[0].targets, []);
  assert.deepEqual(tasks[0].summary, { indexed: 12, processed: 0 });
});

type ArrayTask = {
  id: string;
  type: string;
  target: string;
  targets: string[];
  summary?: { indexed?: number; processed?: number };
};

test('provides stable task labels including partial and upload', () => {
  assert.equal(taskTypeLabel('scan'), '字幕扫描');
  assert.equal(taskTypeLabel('download'), '自动字幕下载');
  assert.equal(taskTypeLabel('media-download'), '手动字幕下载');
  assert.equal(taskTypeLabel('upload'), '本地字幕上传');
  assert.equal(taskStatusLabel('partial'), '部分完成');
});

test('renders structured scan and upload metrics including zero values', () => {
  const scan = taskSummaryMetrics('scan', { indexed: 1566, processed: 0, failed: 0 });
  assert.deepEqual(scan.find((item) => item.label === '索引'), { label: '索引', value: 1566 });
  assert.deepEqual(scan.find((item) => item.label === '实际处理'), { label: '实际处理', value: 0 });
  const upload = taskSummaryMetrics('upload', { uploaded: 8, failed: 2, unmatched: 3 });
  assert.deepEqual(upload.map((item) => item.value), [8, 2, 3]);
});

test('summarizes scan roots and hides long paths from the primary label', () => {
  const task = { type: 'scan', target: '/media/电影, /media/电视剧', targets: ['/media/电影', '/media/电视剧'] };
  assert.equal(shortTaskTarget(task), '范围：2 个媒体目录');
  assert.deepEqual(taskTargetPaths(task), ['/media/电影', '/media/电视剧']);
  assert.equal(shortTaskTarget({ type: 'upload', target: '/media/电影/Movie.rmvb' }), 'Movie.rmvb');
});

test('normalizes null and malformed download collections', () => {
  assert.deepEqual(normalizeDownloadRecords(null), []);
  assert.deepEqual(normalizeDownloadRecords([{ id: 'ok' }, null, 'bad']), [{
    id: 'ok', name: '字幕记录字段不完整', provider: '', client: '', created_at: ''
  }]);
});

test('repairs incomplete records with stable render-safe defaults', () => {
  const tasks = normalizeTaskRecords<any>([{ message: null }]);
  assert.equal(tasks[0].id, 'invalid-task-0');
  assert.equal(tasks[0].status, 'failed');
  assert.equal(tasks[0].message, '任务记录字段不完整');

  const downloads = normalizeDownloadRecords<any>([{}]);
  assert.equal(downloads[0].id, 'invalid-download-0');
  assert.equal(downloads[0].name, '字幕记录字段不完整');
});
