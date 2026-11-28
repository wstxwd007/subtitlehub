import assert from 'node:assert/strict';
import test from 'node:test';

import {
  filterSubtitleInventory,
  normalizeSubtitleInventory,
  subtitleEpisodeLabel,
  subtitleSourceLabel,
  type SubtitleInventoryItem
} from '../src/subtitle-management.ts';

function subtitle(overrides: Partial<SubtitleInventoryItem>): SubtitleInventoryItem {
  return {
    id: 'subtitle-1', video_id: 'video-1', media_id: 'movie-1',
    video_path: '/media/Movie/Movie.mkv', video_title: 'Movie',
    subtitle_path: '/media/Movie/Movie.zh-CN.srt', name: 'Movie.zh-CN.srt',
    format: 'srt', language: 'zh-CN', chinese: true, detection: '文件名语言标记',
    size_bytes: 1024, modified_at: '2026-08-13T00:00:00Z', source: 'download',
    managed: true, provider: 'assrt', provider_name: 'ASSRT 射手网',
    score: 58, score_known: true, can_delete: true,
    ...overrides
  };
}

test('normalizes a missing subtitle inventory into stable empty collections', () => {
  const inventory = normalizeSubtitleInventory({ items: null, minimum_score: 75 });
  assert.deepEqual(inventory.items, []);
  assert.equal(inventory.total, 0);
  assert.equal(inventory.minimum_score, 75);
});

test('low score selection excludes unknown scores and the threshold itself', () => {
  const items = [
    subtitle({ id: 'low', score: 58, score_known: true }),
    subtitle({ id: 'equal', score: 70, score_known: true }),
    subtitle({ id: 'unknown', score: undefined, score_known: false })
  ];
  assert.deepEqual(filterSubtitleInventory(items, '', 'low-score', 70).map((item) => item.id), ['low']);
  assert.deepEqual(filterSubtitleInventory(items, '', 'unknown', 70).map((item) => item.id), ['unknown']);
});

test('subtitle inventory filters by source, Chinese state and keyword', () => {
  const items = [
    subtitle({ id: 'download' }),
    subtitle({ id: 'upload', source: 'upload', provider: 'local-upload', provider_name: '本地上传' }),
    subtitle({ id: 'external', source: 'external', managed: false, chinese: false, language: 'en', name: 'Other.en.srt' })
  ];
  assert.deepEqual(filterSubtitleInventory(items, '', 'upload', 70).map((item) => item.id), ['upload']);
  assert.deepEqual(filterSubtitleInventory(items, '', 'chinese', 70).map((item) => item.id), ['download', 'upload']);
  assert.deepEqual(filterSubtitleInventory(items, 'other.en', 'all', 70).map((item) => item.id), ['external']);
});

test('labels episode and source without exposing internal identifiers', () => {
  const item = subtitle({ season: 2, episode: 3, provider_name: '我的备用字幕源' });
  assert.equal(subtitleEpisodeLabel(item), 'S02E03');
  assert.equal(subtitleSourceLabel(item), '我的备用字幕源');
  assert.equal(subtitleSourceLabel(subtitle({ source: 'upload' })), '本地上传');
});

test('new records use grade while old records retain legacy score filtering',()=>{
  const items=[
    subtitle({id:'new-a',match_grade:'a',score:1}),
    subtitle({id:'new-b',match_grade:'b',score:100}),
    subtitle({id:'reject',match_grade:'reject',score:100}),
    subtitle({id:'legacy',score:58})
  ];
  assert.deepEqual(filterSubtitleInventory(items,'','low-score',70,'a').map(x=>x.id),['new-b','reject','legacy']);
  assert.deepEqual(filterSubtitleInventory(items,'','unknown',70,'a'),[]);
  assert.equal(normalizeSubtitleInventory({minimum_match_grade:'b'}).minimum_match_grade,'b');
});
