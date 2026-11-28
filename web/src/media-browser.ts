import {
  filterMediaItems,
  hasChineseSubtitleCoverage,
  scopeMediaItems,
  summarizeMediaItems,
  type MediaScopeSummary,
  type MediaStatusFilter
} from './media-filter.ts';
import {
  buildMediaBreadcrumbs,
  cleanMediaPath,
  immediateMediaChildPath,
  mediaBaseName,
  mediaPathInside,
  type MediaBreadcrumb
} from './media-folder.ts';
import { buildMediaUnits, selectMediaUnits, type MediaDisplayUnit, type MediaUnitItem } from './media-units.ts';

export type MediaBrowserView = 'folders' | 'all';

export type MediaBrowserItem = MediaUnitItem & {
  poster_path?: string;
};

export type MediaBrowserRoot = {
  path: string;
};

export type MediaBrowserFolder = {
  path: string;
  name: string;
  posterPath?: string;
  matchedVideos: number;
  totalVideos: number;
  chinese: number;
  missing: number;
  manualOnly: number;
};

export type MediaDirectoryGroup<T extends MediaBrowserItem> = {
  key: string;
  label: string;
  path: string;
  units: MediaDisplayUnit<T>[];
};

export type MediaBrowserState<T extends MediaBrowserItem> = {
  currentPath: string;
  scopeLabel: string;
  scopeItems: T[];
  filteredItems: T[];
  scopeUnitCount: number;
  stats: MediaScopeSummary;
  folders: MediaBrowserFolder[];
  breadcrumbs: MediaBreadcrumb[];
  activeUnits: MediaDisplayUnit<T>[];
  operationCoverageError: string;
};

export type MediaPageModel<T extends MediaBrowserItem> = MediaBrowserState<T> & {
  page: number;
  pageCount: number;
  visibleUnits: MediaDisplayUnit<T>[];
  groups: MediaDirectoryGroup<T>[];
  filteredVideoCount: number;
  counterKey: string;
  resultKey: string;
};

// Directory statistics, status matches, folder navigation and operation cards
// are deliberately produced in one pass from the same raw item scope. Keeping
// this as a pure function prevents Svelte reactive statements from drifting
// into separate data pipelines again.
export function buildMediaBrowserState<T extends MediaBrowserItem>(
  items: T[],
  roots: MediaBrowserRoot[],
  requestedPath: string,
  view: MediaBrowserView,
  query: string,
  status: MediaStatusFilter
): MediaBrowserState<T> {
  const configuredRoots = roots.map((root) => cleanMediaPath(root.path)).filter(Boolean);
  let currentPath = view === 'all' ? '' : cleanMediaPath(requestedPath);
  if (currentPath && !configuredRoots.some((root) => mediaPathInside(root, currentPath))) currentPath = '';

  const scopeItems = scopeMediaItems(items, currentPath, view === 'all');
  const filteredItems = filterMediaItems(scopeItems, query, status);
  const rawScopeUnits = buildMediaUnits(scopeItems);
  const scopeUnits = selectMediaUnits(rawScopeUnits, filteredItems);
  const normalItems = filterMediaItems(scopeItems, '', 'all');
  const normalScopeUnits = selectMediaUnits(rawScopeUnits, normalItems);
  const state: MediaBrowserState<T> = {
    currentPath,
    scopeLabel: view === 'folders' && currentPath ? mediaBaseName(currentPath) : '全部配置目录',
    scopeItems,
    filteredItems,
    scopeUnitCount: scopeUnits.length,
    stats: summarizeMediaItems(scopeItems),
    folders: [],
    breadcrumbs: currentPath
      ? buildMediaBreadcrumbs(currentPath, configuredRoots)
      : [{ label: '媒体目录', path: '' }],
    activeUnits: view === 'all' ? scopeUnits : [],
    operationCoverageError: ''
  };
  if (view === 'all') return state;

  const showOnlyMatched = status !== 'all' || Boolean(query.trim());
  if (!currentPath) {
    state.folders = configuredRoots
      .filter((root) => !showOnlyMatched || scopeUnits.some((unit) => cleanMediaPath(unit.root) === root))
      .map((root) => {
        const rootItems = scopeItems.filter((item) => cleanMediaPath(item.root) === root);
        const rootUnits = buildMediaUnits(rootItems);
        return mediaBrowserFolder(
          root,
          selectMediaUnits(rootUnits, filterMediaItems(rootItems, query, status)),
          selectMediaUnits(rootUnits, filterMediaItems(rootItems, '', 'all'))
        );
      });
    return state;
  }

  const totalChildren = groupUnitsByImmediateChild(currentPath, normalScopeUnits);
  const matchedChildren = groupUnitsByImmediateChild(currentPath, scopeUnits);
  const childEntries = showOnlyMatched ? [...matchedChildren.entries()] : [...totalChildren.entries()];
  state.folders = childEntries
    .map(([path, matched]) => mediaBrowserFolder(path, matched, totalChildren.get(path) || matched))
    .sort((left, right) => left.name.localeCompare(right.name, 'zh-CN', { numeric: true }));

  // Navigation comes from actual-path-derived operation anchors. Directory
  // metadata never decides whether a video has an operation card.
  state.activeUnits = state.folders.length
    ? scopeUnits.filter((unit) => cleanMediaPath(unit.anchorPath) === currentPath)
    : scopeUnits;
  if (!state.folders.length) {
    const renderedPaths = new Set(state.activeUnits.flatMap(mediaUnitItems).map((item) => cleanMediaPath(item.path)));
    const missingPaths = filteredItems.filter((item) => !renderedPaths.has(cleanMediaPath(item.path)));
    if (missingPaths.length) {
      state.operationCoverageError = `媒体实体一致性错误：${missingPaths.length} 个视频没有生成操作卡`;
    }
  }
  return state;
}

function groupUnitsByImmediateChild<T extends MediaBrowserItem>(
  currentPath: string,
  units: MediaDisplayUnit<T>[]
) {
  const children = new Map<string, MediaDisplayUnit<T>[]>();
  for (const unit of units) {
    const child = immediateMediaChildPath(currentPath, unit.anchorPath);
    if (!child) continue;
    const childUnits = children.get(child);
    if (childUnits) childUnits.push(unit);
    else children.set(child, [unit]);
  }
  return children;
}

function mediaBrowserFolder<T extends MediaBrowserItem>(
  path: string,
  matched: MediaDisplayUnit<T>[],
  total: MediaDisplayUnit<T>[]
): MediaBrowserFolder {
  const totalItems = total.flatMap(mediaUnitItems);
  const matchedItems = matched.flatMap(mediaUnitItems);
  return {
    path,
    name: mediaBaseName(path),
    posterPath: total.map(mediaUnitPoster).find(Boolean),
    matchedVideos: matchedItems.length,
    totalVideos: totalItems.length,
    chinese: matchedItems.filter(hasChineseSubtitleCoverage).length,
    missing: matchedItems.filter((item) => !hasChineseSubtitleCoverage(item)).length,
    manualOnly: matchedItems.filter((item) => item.manual_only).length
  };
}

export function mediaUnitItems<T extends MediaBrowserItem>(unit: MediaDisplayUnit<T>): T[] {
  return unit.type === 'series' ? unit.visibleItems : [unit.item];
}

export function mediaUnitPoster<T extends MediaBrowserItem>(unit: MediaDisplayUnit<T>) {
  return unit.type === 'series'
    ? unit.items.find((item) => item.poster_path)?.poster_path
    : unit.item.poster_path;
}

export function groupMediaUnits<T extends MediaBrowserItem>(units: MediaDisplayUnit<T>[]): MediaDirectoryGroup<T>[] {
  const groups = new Map<string, MediaDirectoryGroup<T>>();
  for (const unit of units) {
    const key = unit.root + '|' + unit.anchorPath;
    if (!groups.has(key)) {
      const rootName = unit.root.split(/[\\/]/).filter(Boolean).pop() || unit.root;
      groups.set(key, {
        key,
        label: !unit.directory || unit.directory === '.' ? rootName + '（根目录）' : unit.directory,
        path: unit.anchorPath,
        units: []
      });
    }
    groups.get(key)?.units.push(unit);
  }
  return [...groups.values()];
}

// Build one immutable render model per navigation transaction. The Svelte
// component consumes this object directly instead of chaining independent
// reactive aliases for counters, folders, pagination and operation cards.
export function buildMediaPageModel<T extends MediaBrowserItem>(
  items: T[],
  roots: MediaBrowserRoot[],
  requestedPath: string,
  view: MediaBrowserView,
  query: string,
  status: MediaStatusFilter,
  requestedPage: number,
  pageSize: number,
  revision = ''
): MediaPageModel<T> {
  const state = buildMediaBrowserState(items, roots, requestedPath, view, query, status);
  const pageCount = Math.max(1, Math.ceil(state.activeUnits.length / pageSize));
  const page = Math.min(Math.max(1, requestedPage), pageCount);
  const visibleUnits = state.activeUnits.slice((page - 1) * pageSize, page * pageSize);
  const groups = groupMediaUnits(visibleUnits);
  const countSignature = [
    state.stats.total, state.stats.withChinese, state.stats.embeddedChinese,
    state.stats.withSubtitle, state.stats.missingChinese, state.stats.manualOnly,
    state.stats.ignored
  ].join(':');
  const baseKey = [view, state.currentPath, revision].join('|');
  return {
    ...state,
    page,
    pageCount,
    visibleUnits,
    groups,
    filteredVideoCount: state.filteredItems.length,
    counterKey: baseKey + '|' + countSignature,
    resultKey: baseKey + '|' + status + '|' + query + '|' + page + '|' +
      visibleUnits.map((unit) => unit.key).join(',')
  };
}
