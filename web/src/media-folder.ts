export type MediaBreadcrumb = {
  label: string;
  path: string;
};

export function cleanMediaPath(value: string) {
  const path = (value || '').trim().replace(/\\/g, '/').replace(/\/{2,}/g, '/');
  return path.length > 1 ? path.replace(/\/$/, '') : path;
}

export function mediaPathInside(parent: string, target: string) {
  parent = cleanMediaPath(parent);
  target = cleanMediaPath(target);
  return target === parent || Boolean(parent && target.startsWith(parent + '/'));
}

export function immediateMediaChildPath(parent: string, target: string) {
  parent = cleanMediaPath(parent);
  target = cleanMediaPath(target);
  if (!mediaPathInside(parent, target) || target === parent) return '';
  const first = target.slice(parent.length).replace(/^\/+/, '').split('/')[0];
  return first ? parent + '/' + first : '';
}

export function mediaBaseName(path: string) {
  return cleanMediaPath(path).split('/').filter(Boolean).pop() || path;
}

export function mediaParentPath(path: string) {
  const cleaned = cleanMediaPath(path);
  if (!cleaned || cleaned === '/') return cleaned;
  const separator = cleaned.lastIndexOf('/');
  if (separator <= 0) return separator === 0 ? '/' : '';
  return cleaned.slice(0, separator);
}

export function mediaRelativePath(root: string, target: string) {
  root = cleanMediaPath(root);
  target = cleanMediaPath(target);
  if (!mediaPathInside(root, target)) return mediaBaseName(target);
  return target.slice(root.length).replace(/^\/+/, '') || '.';
}

function isSeasonDirectory(name: string) {
  return /^(?:season[\s._-]*\d+|s\d{1,3}|第\s*\d+\s*季|specials?|特别篇|ova|oad)$/i.test(name.trim());
}

// The operation anchor is always derived from the real video path. Backend
// directory metadata is intentionally not consulted here: it may be stale in
// a persisted index and is only a presentation hint. Technical disc/season
// directories are collapsed so they never become required navigation levels.
export function mediaOperationAnchor(videoPath: string, kind: 'movie' | 'episode') {
  let directory = mediaParentPath(videoPath);
  const leaf = mediaBaseName(directory).toLowerCase();
  const parent = mediaParentPath(directory);

  if (leaf === 'stream' && mediaBaseName(parent).toLowerCase() === 'bdmv') {
    directory = mediaParentPath(parent);
  } else if (leaf === 'video_ts') {
    directory = parent;
  }

  if (kind === 'episode' && isSeasonDirectory(mediaBaseName(directory))) {
    directory = mediaParentPath(directory);
  }
  return cleanMediaPath(directory);
}

export function commonMediaPath(paths: string[], floor = '') {
  const cleaned = paths.map(cleanMediaPath).filter(Boolean);
  if (!cleaned.length) return cleanMediaPath(floor);
  let common = cleaned[0];
  for (const path of cleaned.slice(1)) {
    while (common && !mediaPathInside(common, path)) common = mediaParentPath(common);
  }
  const root = cleanMediaPath(floor);
  return root && !mediaPathInside(root, common) ? root : common;
}

export function buildMediaBreadcrumbs(currentPath: string, roots: string[]): MediaBreadcrumb[] {
  const breadcrumbs: MediaBreadcrumb[] = [{ label: '媒体目录', path: '' }];
  const root = roots
    .filter((candidate) => mediaPathInside(candidate, currentPath))
    .sort((left, right) => right.length - left.length)[0];
  if (!root) return breadcrumbs;

  breadcrumbs.push({ label: mediaBaseName(root), path: root });
  let path = root;
  for (const segment of currentPath.slice(root.length).replace(/^\/+/, '').split('/').filter(Boolean)) {
    path += '/' + segment;
    breadcrumbs.push({ label: segment, path });
  }
  return breadcrumbs;
}
