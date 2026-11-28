import assert from 'node:assert/strict';
import test from 'node:test';

import { embeddedChineseCoverageKnown, filterMediaItems, mediaMatches, scopeMediaItems, summarizeMediaItems, type FilterableMediaItem } from '../src/media-filter.ts';

function media(overrides: Partial<FilterableMediaItem>): FilterableMediaItem {
  return {
    title: 'Example',
    name: 'Example.mkv',
    path: '/media/Example/Example.mkv',
    relative_path: 'Example/Example.mkv',
    subtitles: [],
    has_subtitle: false,
    has_chinese_subtitle: false,
    manual_only: false,
    ...overrides
  };
}

test('missing Chinese filter excludes videos with external or embedded Chinese subtitles', () => {
  const missing = media({ title: 'Missing' });
  const external = media({ title: 'External Chinese', has_subtitle: true, has_chinese_subtitle: true });
  const embedded = media({ title: 'Embedded Chinese', has_embedded_chinese_subtitle: true });
  assert.deepEqual(filterMediaItems([missing, external, embedded], '', 'missing').map((item) => item.title), ['Missing']);
});

test('subtitle and Chinese filters remain independent', () => {
  const englishOnly = media({ title: 'English', has_subtitle: true, subtitles: [{ name: 'English.en.srt' }] });
  assert.equal(mediaMatches(englishOnly, '', 'subtitle'), true);
  assert.equal(mediaMatches(englishOnly, '', 'missing'), true);
  assert.equal(mediaMatches(englishOnly, '', 'chinese'), false);
});

test('keyword filtering is applied after the selected status', () => {
  const wanted = media({ title: 'Arrival' });
  const wrongStatus = media({ title: 'Arrival', has_subtitle: true, has_chinese_subtitle: true });
  const wrongTitle = media({ title: 'Avatar' });
  assert.deepEqual(filterMediaItems([wanted, wrongStatus, wrongTitle], 'arrival', 'missing'), [wanted]);
});

test('folder scope summary is derived from the videos in that folder only', () => {
  const items = [
    media({ title: 'Missing automatic' }),
    media({ title: 'Chinese', has_subtitle: true, has_chinese_subtitle: true }),
    media({ title: 'English manual', has_subtitle: true, manual_only: true })
  ];
  assert.deepEqual(summarizeMediaItems(items), {
    total: 3,
    withSubtitle: 2,
    withChinese: 1,
	withChineseCoverage: 1,
    missingChinese: 2,
    manualOnly: 1,
	autoEligible: 2,
	embeddedChinese: 0,
	ignored: 0
  });
  assert.equal(summarizeMediaItems(items.slice(0, 1)).missingChinese, 1);
});

test('missing Chinese summary treats embedded-only Chinese as covered', () => {
  const items = [
    media({ title: 'Missing' }),
    media({ title: 'External', has_subtitle: true, has_chinese_subtitle: true }),
    media({ title: 'Embedded', has_embedded_chinese_subtitle: true }),
    media({ title: 'Both', has_subtitle: true, has_chinese_subtitle: true, has_embedded_chinese_subtitle: true })
  ];
  assert.deepEqual(summarizeMediaItems(items), {
    total: 4,
    withSubtitle: 2,
    withChinese: 2,
	withChineseCoverage: 3,
    missingChinese: 1,
    manualOnly: 0,
	autoEligible: 4,
	embeddedChinese: 2,
	ignored: 0
  });
});

test('folder scope includes nested folders and changes all four counters', () => {
  const foreignMissing = media({ title: 'Foreign missing', path: '/media/电影/外语电影/影片一.mkv' });
  const foreignChinese = media({ title: 'Foreign Chinese', path: '/media/电影/外语电影/经典/影片二.mkv', has_subtitle: true, has_chinese_subtitle: true });
  const tvManual = media({ title: 'TV manual', path: '/media/电视剧/Show/Show.S01E01.mkv', manual_only: true });
  const all = [foreignMissing, foreignChinese, tvManual];
  const movieScope = scopeMediaItems(all, '/media/电影', false);
  assert.deepEqual(summarizeMediaItems(movieScope), {
    total: 2, withSubtitle: 1, withChinese: 1, withChineseCoverage: 1, missingChinese: 1,
    manualOnly: 0, autoEligible: 2, embeddedChinese: 0, ignored: 0
  });
  assert.equal(summarizeMediaItems(scopeMediaItems(all, '/media/电视剧', false)).manualOnly, 1);
  assert.equal(scopeMediaItems(all, '/media/电影', true).length, 3);
});

test('ignored videos are excluded from normal counts and only shown by the ignored filter', () => {
	const ignored = media({ title: 'Burned-in subtitles', ignored: true });
	const active = media({ title: 'Active' });
	assert.deepEqual(filterMediaItems([ignored, active], '', 'all'), [active]);
	assert.deepEqual(filterMediaItems([ignored, active], '', 'ignored'), [ignored]);
	assert.equal(summarizeMediaItems([ignored, active]).total, 1);
	assert.equal(summarizeMediaItems([ignored, active]).ignored, 1);
});

test('embedded coverage is unknown when detection is disabled or unavailable', () => {
	assert.equal(embeddedChineseCoverageKnown(true, ''), true);
	assert.equal(embeddedChineseCoverageKnown(false, ''), false);
	assert.equal(embeddedChineseCoverageKnown(true, 'ffprobe 不可用'), false);
});
