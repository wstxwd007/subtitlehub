import { expect, test as base } from '@playwright/test';
import type { Page, Request } from '@playwright/test';
import { readFileSync } from 'node:fs';

const sourceVersion = readFileSync(new URL('../../cmd/subtitlehub/VERSION', import.meta.url), 'utf8').trim();
export const version = process.env.ADAPTIVE_BASELINE === '1' ? '0.2.26' : (process.env.VITE_APP_VERSION || sourceVersion);
export const frozen = '2026-12-04T04:00:00Z';
const recorded = '2026-12-04T03:25:00Z';
const movieRoot = '/media/演示电影';
const tvRoot = '/media/演示剧集';
const movie = movieRoot + '/潮汐档案.mkv';
const longPath = movieRoot + '/' + '很长的中文演示目录'.repeat(8) + '/长路径示例.mkv';
const disc = movieRoot + '/轨道尽头/BDMV/STREAM/00001.m2ts';
const saved = movieRoot + '/潮汐档案.zh-CN.srt';
const failureMessage = '字幕源请求超时，当前来源将在冷却结束后重试。' + '详细诊断：等待上游连接未完成，已保留当前媒体扫描状态。'.repeat(6);
const poster = movieRoot + '/tidal-poster.png';
const posterAssets = ['tidal', 'orbit', 'letters'].map(name =>
  readFileSync(new URL('./posters/' + name + '.png', import.meta.url))
);
const extraRoots = ['/media/演示动画', '/media/演示纪录片'];
export const showcaseTitle = '当海平面退去以后我们循着山谷尽头的旧电台寻找从未寄出的最后一封长信';
export const showcaseCount = 185;

const providers = [
  { id: 'subhd', name: 'SubHD', kind: 'subhd', state: 'unchecked', message: '尚未执行连接检测', search_message: '待检测', auth_message: '不适用', link_message: '不适用', file_message: '待验证' },
  { id: 'assrt', name: 'ASSRT 射手网', kind: 'assrt', state: 'unavailable', message: '上游请求超时，已暂停约 2 分钟', search_message: '连接超时', search_checked_at: recorded, auth_message: '待检测', link_message: '待检测', file_message: '待验证', failure_since: recorded, consecutive_failures: 2 },
  { id: 'opensubtitles', name: 'OpenSubtitles', kind: 'opensubtitles', state: 'degraded', message: '搜索可用，文件获取待验证', search_healthy: true, search_message: '搜索接口正常', search_checked_at: recorded, auth_healthy: true, auth_verified: true, auth_message: '账号鉴权正常', link_message: '待验证', file_message: '待验证' }
].map(row => ({
  enabled: true, configured: true, download_configured: true, healthy: false,
  download_healthy: false, download_verified: false, download_message: '',
  search_healthy: false, auth_healthy: false, auth_verified: false, link_healthy: false,
  link_verified: false, file_healthy: false, file_verified: false, ...row
}));

const tasks = [
  { id: 'scan-today', type: 'scan', status: 'success', target: movieRoot, targets: [movieRoot, tvRoot], message: '本轮扫描完成', scan_id: 'scan-today', summary: { indexed: 36, processed: 12, matched: 7, downloaded: 4, failed: 3 }, started_at: recorded },
  { id: 'failed-today', type: 'download', status: 'failed', target: longPath, targets: [longPath, movie], occurrences: 3, message: failureMessage, scan_id: 'scan-today', provider_name_snapshot: 'ASSRT 射手网', match_grade: 'b', release_fit_level: 'mixed', match_grade_reasons: ['文件名有部分匹配证据'], started_at: recorded },
  { id: 'upload-last', type: 'upload', status: 'partial', target: '/media/演示剧集/云端来信', message: '已匹配 2 个字幕，1 个字幕未匹配', summary: { uploaded: 2, failed: 0, unmatched: 1 }, started_at: '2026-12-03T11:12:00Z' },
  { id: 'success-last', type: 'media-download', status: 'success', target: movie, message: '已保存到视频旁', provider: 'SubHD', started_at: '2026-12-03T11:06:00Z' },
  { id: 'running-last', type: 'scan', status: 'running', target: tvRoot, message: '读取索引', started_at: '2026-12-03T11:02:00Z' }
];
const downloads = [
  { id: 'first', file_id: 11, name: '潮汐档案.zh-CN.srt', provider: 'SubHD', match_grade: 'a', saved_path: saved, video_path: movie, client: 'Web 管理', created_at: recorded },
  { id: 'second', file_id: 12, name: '云端来信.S01E01.ass', provider: 'OpenSubtitles', score: 71, client: 'Web 管理', created_at: recorded }
];

function media(id: string, path: string, root: string, title: string) {
  const directory = path.slice(0, path.lastIndexOf('/'));
  return {
    id, media_id: id, path, root, title, name: path.split('/').at(-1),
    directory: directory.slice(root.length + 1), directory_path: directory, relative_path: path.slice(root.length + 1),
    kind: 'movie', category: 'movie', size_bytes: 8_146_000_000, modified_at: recorded,
    subtitles: [], embedded_subtitles: [], has_subtitle: false, has_chinese_subtitle: false,
    has_embedded_subtitle: false, has_embedded_chinese_subtitle: false, embedded_detection: 'checked',
    manual_only: false, ignored: false
  };
}
const initialItems = [
  { ...media('movie', movie, movieRoot, '潮汐档案'), year: 2025, resolution: '1080p', source: 'WEB-DL', poster_path: poster },
  { ...media('long', longPath, movieRoot, '没有海报的长路径示例'), year: 2024 },
  { ...media('bdmv', disc, movieRoot, '轨道尽头'), container_kind: 'bluray_bdmv', disc_path: movieRoot + '/轨道尽头/BDMV', playlist_selection_status: 'ambiguous', playlist_candidates: [{ id: '00100', duration_seconds: 7200, clip_count: 1, multi_angle: false }, { id: '00101', duration_seconds: 7140, clip_count: 2, multi_angle: false }] },
  ...[1, 2].map(episode => ({
    ...media('episode-' + episode, tvRoot + '/云端来信/Season 01/云端来信.S01E0' + episode + '.mkv', tvRoot, '云端来信'),
    kind: 'episode', category: 'tv', series_key: 'demo-series', series_title: '云端来信', season: 1, episode, manual_only: true
  }))
];
const roots = [{ path: movieRoot, available: true, video_count: 3 }, { path: tvRoot, available: true, video_count: 2 }];
const showcaseItems = Array.from({ length: showcaseCount - initialItems.length }, (_, index) => {
  const root = [movieRoot, tvRoot, ...extraRoots][index % 4];
  const title = index === 0 ? showcaseTitle : ['星图之外', '雨季来信', '远山信号', '潮汐年表'][index % 4] + ' 第' + (index + 1) + '卷';
  const entry = media('showcase-' + index, root + '/' + title + '.mkv', root, title);
  return {
    ...entry, year: 2021 + index % 6, resolution: index % 3 ? '1080p' : '2160p',
    poster_path: index % 5 ? root + '/poster-' + index % 3 + '.png' : (index === 0 ? poster : undefined),
    has_subtitle: index % 3 === 0, has_chinese_subtitle: index % 4 === 0,
    has_embedded_chinese_subtitle: index % 11 === 0, manual_only: index % 6 === 0
  };
});
const refresh = { running: false, full: false, phase: 'complete', discovered: 5, processed: 5, added: 0, updated: 0, reused: 5, removed: 0 };
const config = {
  revision: 7, proxy_credentials_configured: false,
  settings: {
    media_roots: [movieRoot, tvRoot], manual_only_directories: [], scan_interval_minutes: 60,
    auto_download: true, overwrite: false, auto_download_chinese_movies: false, auto_download_series: false,
    detect_embedded_subtitles: true, skip_embedded_chinese: false, preferred_languages: ['zh-cn', 'ze', 'zh-tw'],
    preferred_formats: ['ass', 'srt', 'ssa'], minimum_score: 70, minimum_match_grade: 'a', max_search_results: 20,
    proxy_url: '', subtitle_language_tag: 'zh-CN', request_timeout_seconds: 30
  },
  providers: {
    subhd: { enabled: true, base_url: 'https://subhd.example.invalid', mirror_urls: ['https://subhd-mirror.example.invalid'], cookie: '', cookie_configured: false, request_interval_seconds: 3, timeout_seconds: 30, cooldown_seconds: 120 },
    assrt: { enabled: true, base_url: 'https://assrt.example.invalid', token: '', token_configured: false },
    opensubtitles: { enabled: true, base_url: 'https://open.example.invalid', api_key: '', api_key_configured: true, username: '', username_configured: false, password: '', password_configured: false },
    custom: [], removed_providers: [], search_order: ['subhd', 'assrt', 'opensubtitles'], download_order: ['opensubtitles', 'subhd', 'assrt']
  }
};
const candidate = {
  file_id: 11, provider: 'subhd', provider_name: 'SubHD', title: '潮汐档案 中文字幕', release: 'WEB-DL', file_name: '潮汐档案.srt',
  format: 'srt', language: 'zh-CN', score: 92, score_reasons: [], match_grade: 'a', match_grade_reasons: ['标题与年份一致'],
  release_fit_level: 'good', rating: 8, download_count: 12, identity_fit: { title: 'match', year: 'match' }
};
export const fixturePassword = 'test-only-password';
export const fixtureNewPassword = 'test-only-new-password';

type Controls = {
  authenticated?: boolean; empty?: boolean; configFailure?: boolean; searchDelay?: boolean;
  manyTasks?: boolean; showcase?: boolean; conflict?: boolean; mismatch?: boolean; scanFailure?: boolean; paginationTasks?: boolean;
  nativeClock?: boolean;
};

export const test = base.extend<{ fixture: (controls?: Controls) => ReturnType<typeof install> }>({
  baseURL: async ({}, use) => {
    const port = process.env.ADAPTIVE_FIXTURE_PORT;
    if (!port) throw new Error('The isolated fixture server did not provide a port');
    await use('http://127.0.0.1:' + port);
  },
  fixture: async ({ page, baseURL }, use) => {
    const unexpected: string[] = [];
    const pageErrors: string[] = [];
    page.on('pageerror', error => pageErrors.push(error.message));
    await use(async (controls = {}) => install(page, baseURL!, controls, unexpected));
    expect(unexpected, 'requests outside the explicit test contract').toEqual([]);
    expect(pageErrors, 'uncaught browser errors').toEqual([]);
  }
});
export { expect };

export async function install(page: Page, origin: string, controls: Controls, unexpected: string[]) {
  const calls: string[] = [];
  const sessionToken = 'fixture-csrf';
  let authenticated = controls.authenticated ?? true;
  let password = fixturePassword;
  let scanning = false;
  let mediaItems = structuredClone(controls.showcase ? [...initialItems, ...showcaseItems] : initialItems);
  const libraryRoots = controls.showcase
    ? [...roots.map(row => row.path), ...extraRoots].map(path => ({ path, available: true, video_count: mediaItems.filter(item => item.root === path).length }))
    : roots;
  let settings = structuredClone(config);
  if (controls.showcase) settings.settings.media_roots = libraryRoots.map(root => root.path);
  let assrtConfigured = false;
  let credentialConflict = controls.conflict ?? false;
  let releaseSearch = () => {};
  const searchGate = controls.searchDelay ? new Promise<void>(resolve => releaseSearch = resolve) : Promise.resolve();
  const list = controls.empty ? [] : controls.manyTasks || controls.showcase
    ? [...tasks, ...Array.from({ length: 495 }, (_, index) => ({ ...tasks[2 + index % 3], id: 'history-' + index, target: controls.showcase ? showcaseItems[index % showcaseItems.length].path : tasks[3].target }))]
    : tasks;
  const paginationList = controls.paginationTasks ? Array.from({ length: 500 }, (_, index) => {
    const failed = index === 0 || (index >= 2 && index <= 287);
    const template = failed ? tasks[1] : tasks[0];
    return {
      ...template, id: 'pagination-' + index,
      target: index < 2 ? template.target : movieRoot + '/分页条目 ' + index + '.mkv',
      scan_id: index < 2 ? 'scan-today' : '',
      occurrences: index === 0 ? 3 : failed && index <= 146 ? 2 : 1,
      started_at: new Date(Date.parse(recorded) - index * 60_000).toISOString()
    };
  }) : [];
  let taskCount = paginationList.length;
  const checking = () => ({ revision: settings.revision, providers: [
    { id: 'assrt', type: 'assrt', configured: { token: assrtConfigured } },
    { id: 'opensubtitles', type: 'opensubtitles', configured: { api_key: true } }
  ] });
  const auth = () => ({ initialized: true, setup_available: false, authenticated, csrf_token: authenticated ? sessionToken : '' });
  const library = () => ({
    roots: controls.empty ? [] : libraryRoots, items: controls.empty ? [] : mediaItems, total_videos: controls.empty ? 0 : mediaItems.length,
    embedded_detection_enabled: true, index_ready: true, index_stale: false, refreshing: false,
    refresh, scanned_at: recorded, truncated: false
  });
  const payload = (request: Request) => request.postDataJSON();
  const uploaded = () => {
    mediaItems = mediaItems.map(item => item.path === movie ? { ...item, has_subtitle: true, has_chinese_subtitle: true } : item);
    return { scope: 'video', uploaded: 1, failed: 0, unmatched: 0, outcomes: [
      { source_name: 'demo.srt', video_path: movie, saved_path: saved, status: 'uploaded', message: '已保存到视频旁' }
    ] };
  };
  if (!controls.nativeClock) await page.clock.setFixedTime(new Date(frozen));
  await page.route('**/*', async route => {
    const request = route.request();
    const url = new URL(request.url());
    const key = request.method() + ' ' + url.pathname + url.search;
    const ok = (data: unknown, status = 200) => route.fulfill({ status, json: { ok: true, data } });
    const fail = (status: number, error: string) => route.fulfill({ status, json: { ok: false, error } });
    const reject = (why: string) => {
      unexpected.push(why + ' ' + key);
      return route.abort('blockedbyclient');
    };
    if (url.origin !== origin) return reject('external');
    if (key === 'GET /' || key === 'GET /favicon.svg' || key === 'GET /favicon.ico' || /^GET \/assets\/index-[\w-]+\.(js|css)$/.test(key)) return route.continue();
    calls.push(key);
    if (request.method() !== 'GET') {
      const headers = request.headers();
      if (headers.origin !== origin) return reject('invalid origin');
      if (key !== 'POST /api/auth/login' && (!authenticated || headers['x-csrf-token'] !== sessionToken)) return reject('invalid session or CSRF');
    }
    if (url.pathname.startsWith('/api/admin/') && !authenticated) return reject('admin request without login');
    switch (key) {
      case 'GET /api/auth/status': return ok(auth());
      case 'POST /api/auth/login':
        if (payload(request).password !== password) return fail(401, '管理员密码不正确');
        authenticated = true;
        return ok(auth());
      case 'POST /api/auth/password':
        if (payload(request).current_password !== password) return fail(422, '当前密码不正确');
        if (payload(request).password !== payload(request).confirm_password) return reject('password confirmation mismatch');
        password = payload(request).password;
        authenticated = false;
        return ok({ authenticated: false });
      case 'POST /api/auth/logout': authenticated = false; return ok({});
      case 'GET /api/admin/overview':
        return ok({ version, web_bundle: controls.mismatch ? 'index-mismatch.js' : undefined, uptime_seconds: 265_260, scanning,
          counters: { scan_id: 'scan-today', scanned_videos: 12, matched_subtitles: 7, downloaded: 4, failed: 3, last_scan_at: recorded },
          provider_status: controls.empty ? [] : providers, recent_tasks: controls.empty ? [] : tasks.slice(0, 3) });
      case 'GET /api/admin/tasks': return ok(controls.paginationTasks ? paginationList.slice(0, taskCount).reverse() : list);
      case 'GET /api/admin/downloads': return ok(controls.empty ? [] : downloads);
      case 'GET /api/admin/config': return controls.configFailure ? fail(503, '测试配置暂时不可用') : ok(settings);
      case 'PUT /api/admin/config': {
        const update = payload(request);
        if (update.revision !== settings.revision) return fail(409, '配置版本冲突');
        settings = { ...update, revision: settings.revision + 1, proxy_credentials_configured: false };
        return ok(settings);
      }
      case 'GET /api/admin/providers/credentials': return ok(checking());
      case 'PUT /api/admin/providers/assrt/credentials': {
        const body = payload(request);
        if (credentialConflict) {
          credentialConflict = false;
          settings.revision++;
          return fail(409, '凭据版本冲突，请重试');
        }
        if (body.revision !== settings.revision) return fail(409, '凭据版本冲突，请重试');
        assrtConfigured = body.action === 'replace';
        settings.revision++;
        return ok(checking());
      }
      case 'POST /api/admin/providers/test': return ok(providers);
      case 'POST /api/admin/providers/subhd/test': return ok(providers[0]);
      case 'GET /api/admin/media': return ok(library());
      case 'GET /api/admin/media/refresh': return ok(refresh);
      case 'POST /api/admin/media/refresh?full=0': return ok(refresh, 202);
      case 'POST /api/admin/media/refresh?full=1': return ok({ ...refresh, full: true }, 202);
      case 'POST /api/admin/media/browser-event': return ok({});
      case 'GET /api/admin/directories':
        return ok({ current: '/media', roots: [{ name: '媒体', path: '/media' }], entries: roots.map(root => ({ name: root.path.split('/').at(-1), path: root.path, has_children: false })) });
      case 'POST /api/admin/search':
        await searchGate;
        return ok({ results: controls.empty ? [] : [candidate, { ...candidate, file_id: 12, title: '其他影片字幕', match_grade: 'reject', identity_fit: { strong_conflict: true } }],
          minimum_score: 70, minimum_match_grade: 'a', provider_errors: controls.empty ? {} : { assrt: '上游暂时不可用' }, provider_names: { assrt: 'ASSRT 射手网' } });
      case 'POST /api/admin/scan':
        if (controls.scanFailure) return fail(503, '测试扫描暂不可用');
        scanning = true;
        return ok({ task_id: 'scan-next' }, 202);
      case 'POST /api/admin/media/upload':
        if (!request.headers()['content-type']?.startsWith('multipart/form-data;') || !request.postDataBuffer()?.includes(Buffer.from(movie))) return reject('invalid upload body');
        return ok(uploaded());
      case 'POST /api/admin/media/download':
      case 'POST /api/admin/media/save':
        if (payload(request).video_path !== movie) return reject('unexpected video path');
        uploaded();
        return ok({ video_path: movie, saved_path: saved, provider: 'subhd', score: 92, subtitle_name: '潮汐档案.zh-CN.srt' });
      case 'POST /api/admin/download': return ok({ saved_path: saved });
      case 'POST /api/admin/media/ignore':
        mediaItems = mediaItems.map(item => item.path === movie ? { ...item, ignored: payload(request).ignored } : item);
        return ok({ ignored: payload(request).ignored, scope: 'video', label: '潮汐档案' });
      case 'POST /api/admin/media/bluray/select-playlist':
        mediaItems = mediaItems.map(item => item.path === disc ? { ...item, selected_playlist_id: '00100', playlist_selection_status: 'manual' } : item);
        return ok({});
      case 'GET /api/admin/subtitles': return ok({ total: 0, managed: 0, low_score: 0, unknown_score: 0, minimum_score: 70, items: [] });
    }
    if (request.method() === 'GET' && url.pathname === '/api/admin/directories' && url.searchParams.size === 1) {
      const path = url.searchParams.get('path');
      if (path === movieRoot || path === tvRoot) return ok({ current: path, parent: '/media', roots: [], entries: [] });
    }
    if (request.method() === 'GET' && url.pathname === '/api/admin/media/image' && url.searchParams.size === 1) {
      const requested = url.searchParams.get('path');
      if (requested === poster) return route.fulfill({ contentType: 'image/png', body: posterAssets[0] });
      if (controls.showcase && showcaseItems.some(item => item.poster_path === requested)) {
        const index = Number(requested!.match(/poster-([0-2])\.png$/)?.[1]);
        return route.fulfill({ contentType: 'image/png', body: posterAssets[index] });
      }
    }
    return reject('unregistered');
  });
  return { calls, releaseSearch, setTaskCount: (count: number) => { taskCount = count; } };
}
