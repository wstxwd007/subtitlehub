import assert from 'node:assert/strict';
import test from 'node:test';

import { buildMediaBrowserState, buildMediaPageModel, groupMediaUnits, mediaUnitItems, type MediaBrowserItem } from '../src/media-browser.ts';
import {
  buildMediaBreadcrumbs,
  cleanMediaPath,
  commonMediaPath,
  immediateMediaChildPath,
  mediaOperationAnchor,
  mediaPathInside
} from '../src/media-folder.ts';

function media(overrides: Partial<MediaBrowserItem>): MediaBrowserItem {
  const item: MediaBrowserItem = {
    id: '',
    media_id: '',
    title: 'Example',
    name: 'Example.mkv',
    relative_path: 'Example/Example.mkv',
    path: '/media/电影/Example/Example.mkv',
    root: '/media/电影',
    directory: 'Example',
    directory_path: '/media/电影/Example',
    kind: 'movie',
    subtitles: [],
    has_subtitle: false,
    has_chinese_subtitle: false,
    has_embedded_chinese_subtitle: false,
    manual_only: false,
    ignored: false,
    ...overrides
  };
  item.id ||= 'video:' + item.path;
  item.media_id ||= item.kind === 'episode'
    ? 'series:' + (item.series_key || item.directory_path)
    : 'movie:' + item.path;
  return item;
}

test('indexed BDMV movie keeps one operation unit in its logical folder', () => {
  const root = '/media/links/电影';
  const movieFolder = root + '/外语电影/疯狂海盗团2 (2025)';
  const item = media({
    title: '疯狂海盗团2',
    name: '疯狂海盗团2 (2025) - 1080p.m2ts',
    relative_path: '外语电影/疯狂海盗团2 (2025)/BDMV/STREAM/00000.m2ts',
    path: movieFolder + '/BDMV/STREAM/00000.m2ts',
    root,
    directory: '外语电影/疯狂海盗团2 (2025)',
    directory_path: movieFolder,
    manual_only: true
  });

  const state = buildMediaBrowserState(
    [item], [{ path: root }], movieFolder, 'folders', '', 'missing'
  );

  assert.equal(state.scopeItems.length, 1);
  assert.equal(state.filteredItems.length, 1);
  assert.equal(state.stats.total, 1);
  assert.equal(state.stats.missingChinese, 1);
  assert.equal(state.stats.manualOnly, 1);
  assert.equal(state.folders.length, 0, 'BDMV/STREAM must not become extra navigation');
  assert.equal(state.activeUnits.length, 1);
  assert.equal(state.activeUnits.flatMap(mediaUnitItems).length, state.filteredItems.length,
    'rendered operation rows must equal the current filter hit count');
  assert.equal(groupMediaUnits(state.activeUnits).length, 1,
    'the final directory grouping must retain the operation card');
  assert.equal(state.activeUnits[0].type, 'movie');
  if (state.activeUnits[0].type === 'movie') {
    assert.equal(state.activeUnits[0].item.path, item.path);
    assert.equal(state.activeUnits[0].item.manual_only, true);
  }
});

test('directory navigation commits counters with its operation card without secondary entity state', () => {
  const root = '/media/links/电影';
  const foreign = root + '/外语电影';
  const movieFolder = foreign + '/疯狂海盗团2 (2025)';
  const missing = media({
    id: 'video-crazy', media_id: 'movie-crazy', title: '疯狂海盗团2',
    path: movieFolder + '/BDMV/STREAM/00000.m2ts', root,
    directory: '外语电影/疯狂海盗团2 (2025)',
    directory_path: movieFolder
  });
  const covered = Array.from({ length: 107 }, (_, index) => media({
    id: `video-covered-${index}`,
    media_id: `movie-covered-${index}`,
    title: `已有字幕影片 ${index}`,
    path: `${foreign}/已有字幕影片 ${index}/movie-${index}.mkv`,
    root,
    directory: `外语电影/已有字幕影片 ${index}`,
    directory_path: `${foreign}/已有字幕影片 ${index}`,
    has_subtitle: true,
    has_chinese_subtitle: true
  }));
  const items = [missing, ...covered];

  const folderPage = buildMediaPageModel(items, [{ path: root }], foreign, 'folders', '', 'missing', 1, 30, 'r1');
  const movieEntry = folderPage.folders.find((folder) => folder.name === '疯狂海盗团2 (2025)');
  assert.equal(folderPage.stats.total, 108);
  assert.equal(folderPage.filteredVideoCount, 1);
  assert.equal(movieEntry?.path, movieFolder);

  const entityPage = buildMediaPageModel(
    items, [{ path: root }], movieFolder, 'folders', '', 'missing', 1, 30, 'r1'
  );
  assert.equal(entityPage.currentPath, movieFolder);
  assert.equal(entityPage.stats.total, 1);
  assert.equal(entityPage.stats.withChinese, 0);
  assert.equal(entityPage.stats.missingChinese, 1);
  assert.equal(entityPage.filteredVideoCount, 1);
  assert.equal(entityPage.groups.length, 1);
  assert.equal(entityPage.groups[0].units.length, 1);
  assert.equal(entityPage.groups[0].units[0].key, 'video|' + missing.media_id);
});

test('stale directory metadata cannot hide an operation card anchored by the video path', () => {
  const root = '/media/links/电影';
  const movieFolder = root + '/外语电影/疯狂海盗团2 (2025)';
  const item = media({
    id: 'legacy-video',
    media_id: 'legacy-movie',
    title: '疯狂海盗团2',
    path: movieFolder + '/BDMV/STREAM/00000.m2ts',
    root,
    directory: '旧缓存/错误目录',
    directory_path: movieFolder + '/BDMV/STREAM'
  });

  const state = buildMediaBrowserState([item], [{ path: root }], movieFolder, 'folders', '', 'missing');
  assert.equal(state.scopeItems.length, 1, 'scope must be determined by the real video path');
  assert.equal(state.folders.length, 0, 'technical disc folders are not navigation entities');
  assert.equal(state.activeUnits.length, 1);
  assert.equal(state.activeUnits[0].anchorPath, movieFolder);
  assert.equal(state.activeUnits.flatMap(mediaUnitItems)[0].path, item.path);
  assert.equal(state.operationCoverageError, '');
});

test('every leaf filter hit is projected into a rendered movie or episode operation row', () => {
  const root = '/media/links/电影';
  const movieFolder = root + '/外语电影/疯狂海盗团2 (2025)';
  const cases = [
    media({
      id: 'video-crazy-bdmv', media_id: 'movie-crazy',
      title: '疯狂海盗团2',
      name: '00000.m2ts',
      relative_path: '外语电影/疯狂海盗团2 (2025)/BDMV/STREAM/00000.m2ts',
      path: movieFolder + '/BDMV/STREAM/00000.m2ts',
      root,
      directory: '外语电影/疯狂海盗团2 (2025)',
      directory_path: movieFolder
    }),
    media({
      id: 'video-normal', media_id: 'movie-normal',
      title: '普通电影',
      path: root + '/外语电影/普通电影 (2024)/普通电影.mkv',
      root,
      directory: '外语电影/普通电影 (2024)',
      directory_path: root + '/外语电影/普通电影 (2024)'
    })
  ];

  for (const item of cases) {
    const state = buildMediaBrowserState([item], [{ path: root }], item.directory_path, 'folders', '', 'missing');
    assert.equal(state.filteredItems.length, 1);
    assert.equal(state.folders.length, 0);
    assert.equal(state.activeUnits.flatMap(mediaUnitItems).length, 1);
    assert.equal(state.activeUnits.flatMap(mediaUnitItems)[0].path, item.path);
    assert.equal(groupMediaUnits(state.activeUnits).flatMap((group) => group.units).length, 1);
  }
});

test('series projection keeps full episode totals while rendering only filter hits', () => {
  const root = '/media/电视剧';
  const folder = root + '/Show';
  const missing = media({
    id: 'show-e01', media_id: 'series-show',
    title: 'Show', name: 'Show.S01E01.mkv', path: folder + '/Show.S01E01.mkv', root,
    directory: 'Show', directory_path: folder, kind: 'episode', series_key: 'show', series_title: 'Show'
  });
  const chinese = media({
    id: 'show-e02', media_id: 'series-show',
    title: 'Show', name: 'Show.S01E02.mkv', path: folder + '/Show.S01E02.mkv', root,
    directory: 'Show', directory_path: folder, kind: 'episode', series_key: 'show', series_title: 'Show',
    has_subtitle: true, has_chinese_subtitle: true
  });
  const state = buildMediaBrowserState([missing, chinese], [{ path: root }], folder, 'folders', '', 'missing');
  assert.equal(state.filteredItems.length, 1);
  assert.equal(state.activeUnits.length, 1);
  assert.equal(state.activeUnits[0].type, 'series');
  if (state.activeUnits[0].type === 'series') {
    assert.equal(state.activeUnits[0].items.length, 2);
    assert.equal(state.activeUnits[0].visibleItems.length, 1);
    assert.equal(state.activeUnits[0].visibleItems[0].path, missing.path);
  }
});

test('large series and folder groups preserve every item with linear accumulation', () => {
  const root = '/media/电视剧';
  const seriesFolder = root + '/Long Show';
  const episodes = Array.from({ length: 5000 }, (_, index) => media({
    id: `long-show-${index}`,
    media_id: 'series-long-show',
    title: 'Long Show',
    name: `Long.Show.E${index}.mkv`,
    path: `${seriesFolder}/Season 01/Long.Show.E${index}.mkv`,
    root,
    directory: 'Long Show',
    directory_path: seriesFolder,
    kind: 'episode',
    series_key: 'long-show',
    series_title: 'Long Show'
  }));
  const seriesState = buildMediaBrowserState(episodes, [{ path: root }], seriesFolder, 'folders', '', 'all');
  assert.equal(seriesState.activeUnits.length, 1);
  assert.equal(seriesState.activeUnits[0].type, 'series');
  if (seriesState.activeUnits[0].type === 'series') {
    assert.equal(seriesState.activeUnits[0].items.length, episodes.length);
    assert.equal(seriesState.activeUnits[0].visibleItems.length, episodes.length);
  }

  const movies = Array.from({ length: 5000 }, (_, index) => media({
    id: `movie-${index}`,
    media_id: `movie-${index}`,
    title: `Movie ${index}`,
    path: `${root}/Collection/Movie ${index}/Movie ${index}.mkv`,
    root,
    directory: `Collection/Movie ${index}`,
    directory_path: `${root}/Collection/Movie ${index}`
  }));
  const folderState = buildMediaBrowserState(movies, [{ path: root }], root, 'folders', '', 'all');
  assert.equal(folderState.folders.length, 1);
  assert.equal(folderState.folders[0].path, root + '/Collection');
  assert.equal(folderState.folders[0].totalVideos, movies.length);
});

test('missing, Chinese and all filters use the same leaf structure', () => {
  const root = '/media/电影';
  const folder = root + '/007：无暇赴死 (2021)';
  const item = media({
    title: '007：无暇赴死',
    path: folder + '/007：无暇赴死.mkv',
    root,
    directory: '007：无暇赴死 (2021)',
    directory_path: folder,
    has_subtitle: true,
    has_chinese_subtitle: true,
    subtitles: [{ name: '007.zh-CN.ass' }]
  });

  const chinese = buildMediaBrowserState([item], [{ path: root }], folder, 'folders', '', 'chinese');
  const all = buildMediaBrowserState([item], [{ path: root }], folder, 'folders', '', 'all');
  const missing = buildMediaBrowserState([item], [{ path: root }], folder, 'folders', '', 'missing');

  assert.equal(chinese.activeUnits.length, 1);
  assert.equal(all.activeUnits.length, 1);
  assert.equal(missing.activeUnits.length, 0);
  assert.equal(missing.stats.withChineseCoverage, 1);
});

test('configured root and multi-movie folders remain navigation layers', () => {
  const root = '/media/电影';
  const items = [
    media({ title: '影片一', path: root + '/合集/影片一/影片一.mkv', root, directory_path: root + '/合集/影片一' }),
    media({ title: '影片二', path: root + '/合集/影片二/影片二.mkv', root, directory_path: root + '/合集/影片二' })
  ];

  const rootState = buildMediaBrowserState(items, [{ path: root }], root, 'folders', '', 'all');
  const collectionState = buildMediaBrowserState(items, [{ path: root }], root + '/合集', 'folders', '', 'all');

  assert.deepEqual(rootState.folders.map((folder) => folder.path), [root + '/合集']);
  assert.equal(rootState.activeUnits.length, 0);
  assert.deepEqual(collectionState.folders.map((folder) => folder.path).sort(), [
    root + '/合集/影片一',
    root + '/合集/影片二'
  ].sort());
});

test('series stays aggregated as one series unit at its folder', () => {
  const root = '/media/电视剧';
  const folder = root + '/Show';
  const episodes = [1, 2].map((episode) => media({
    id: `show-e0${episode}`,
    media_id: 'series-show',
    title: 'Show',
    name: `Show.S01E0${episode}.mkv`,
    path: `${folder}/Season 01/Show.S01E0${episode}.mkv`,
    root,
    directory: 'Show',
    directory_path: folder,
    kind: 'episode',
    series_key: folder.toLowerCase(),
    series_title: 'Show'
  }));

  const state = buildMediaBrowserState(episodes, [{ path: root }], folder, 'folders', '', 'missing');
  assert.equal(state.folders.length, 0);
  assert.equal(state.activeUnits.length, 1);
  assert.equal(state.activeUnits[0].type, 'series');
  if (state.activeUnits[0].type === 'series') assert.equal(state.activeUnits[0].visibleItems.length, 2);
});

test('deep season paths aggregate at the series folder without trusting cached directory metadata', () => {
  const root = '/media/电视剧';
  const folder = root + '/包青天 (1993)';
  const episodes = [1, 2].map((episode) => media({
    id: `legacy-e${episode}`,
    media_id: 'legacy-series',
    title: '包青天',
    name: `包青天.S01E${String(episode).padStart(2, '0')}.mkv`,
    path: `${folder}/Season 01/包青天.S01E${String(episode).padStart(2, '0')}.mkv`,
    root,
    directory: '错误缓存目录',
    directory_path: `${folder}/Season 01`,
    kind: 'episode',
    series_key: '包青天-1993',
    series_title: '包青天'
  }));

  const rootState = buildMediaBrowserState(episodes, [{ path: root }], root, 'folders', '', 'missing');
  assert.deepEqual(rootState.folders.map((entry) => entry.path), [folder]);
  const seriesState = buildMediaBrowserState(episodes, [{ path: root }], folder, 'folders', '', 'missing');
  assert.equal(seriesState.folders.length, 0);
  assert.equal(seriesState.activeUnits.length, 1);
  assert.equal(seriesState.activeUnits[0].type, 'series');
  if (seriesState.activeUnits[0].type === 'series') {
    assert.equal(seriesState.activeUnits[0].anchorPath, folder);
    assert.deepEqual(seriesState.activeUnits[0].visibleItems.map((item) => item.path), episodes.map((item) => item.path));
  }
  assert.equal(seriesState.operationCoverageError, '');
});

test('media path helpers normalize separators and build stable breadcrumbs', () => {
  assert.equal(cleanMediaPath(' /media//电影/ '), '/media/电影');
  assert.equal(mediaPathInside('/media/电影', '/media/电影/华语电影/影片'), true);
  assert.equal(immediateMediaChildPath('/media/电影', '/media/电影/华语电影/影片'), '/media/电影/华语电影');
  assert.equal(mediaOperationAnchor('/media/电影/影片/BDMV/STREAM/00000.m2ts', 'movie'), '/media/电影/影片');
  assert.equal(mediaOperationAnchor('/media/电视剧/剧名/Season 01/S01E01.mkv', 'episode'), '/media/电视剧/剧名');
  assert.equal(commonMediaPath(['/media/电视剧/剧名', '/media/电视剧/剧名'], '/media/电视剧'), '/media/电视剧/剧名');
  assert.deepEqual(buildMediaBreadcrumbs('/media/电影/华语电影/影片', ['/media/电影']), [
    { label: '媒体目录', path: '' },
    { label: '电影', path: '/media/电影' },
    { label: '华语电影', path: '/media/电影/华语电影' },
    { label: '影片', path: '/media/电影/华语电影/影片' }
  ]);
});
