import { chromium, type Page } from '@playwright/test';
import { mkdirSync, writeFileSync } from 'node:fs';
import { expect, fixtureNewPassword, fixturePassword, install, showcaseCount, showcaseTitle, test } from './fixture';
import { chooseTheme, openViewPreferences } from './shell-controls';

async function nav(page: Page, label: string) {
  await page.getByRole('navigation', { name: '主要导航' }).getByRole('button', { name: label, exact: true }).click();
  await expect(page.getByRole('heading', { name: label, exact: true, level: 1 })).toBeVisible();
}
async function category(page: Page, label: string) {
  await page.getByRole('tablist', { name: '设置分类' }).getByRole('tab', { name: label, exact: true }).click();
}
async function noOverflow(page: Page) {
  await expect.poll(() => page.evaluate(() => {
    const scroll = document.getElementById('main-content')!;
    return Math.max(document.documentElement.scrollWidth - document.documentElement.clientWidth, scroll.scrollWidth - scroll.clientWidth);
  })).toBeLessThanOrEqual(1);
  const outside = await page.getByRole('navigation', { name: '主要导航' }).getByRole('button').evaluateAll(buttons =>
    buttons.filter(button => {
      const rect = button.getBoundingClientRect();
      return rect.left < -1 || rect.right > innerWidth + 1 || rect.width <= 0;
    }).length);
  expect(outside).toBe(0);
}

test('four pages at window boundaries, foldable width and split screen', async ({ page, fixture }) => {
  await fixture({ manyTasks: true });
  await page.goto('/');
  for (const label of ['运行概览', '字幕搜索', '任务记录', '服务设置']) {
    if (label !== '运行概览') await nav(page, label);
    for (const [width, height] of [[280, 715], [320, 640], [390, 844], [430, 932], [599, 900], [600, 900], [719, 995], [720, 900], [768, 1024], [834, 1194], [839, 900], [840, 900], [1024, 768], [1180, 820], [1199, 900], [1200, 900], [1280, 800], [1440, 900], [1600, 900], [1920, 1000]]) {
      await page.setViewportSize({ width, height });
      await noOverflow(page);
      if (width < 600) {
        await expect.poll(async () => {
          const box = await page.getByRole('navigation', { name: '主要导航' }).boundingBox();
          return box ? [Math.round(box.width), Math.round(box.y + box.height)] : null;
        }).toEqual([width, height]);
      } else {
        const expectedRail = width < 840 ? 64 : 208;
        await expect.poll(async () => {
          const box = await page.getByRole('navigation', { name: '主要导航' }).boundingBox();
          return box ? Math.round(box.width) : null;
        }).toBe(expectedRail);
      }
    }
  }
});

test('system/light/dark, full version warning, and persisted sidebar preference', async ({ page, fixture }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.emulateMedia({ colorScheme: 'dark' });
  await fixture({ mismatch: true });
  await page.goto('/');
  await expect(page.getByRole('alert')).toContainText('检测到页面版本与服务版本不一致');
  await expect(page.getByRole('alert')).toContainText('index-mismatch.js');
  const theme = page.getByRole('button', { name: /切换主题/ });
  await expect(theme).toHaveCount(1);
  await expect(page.locator('html')).toHaveCSS('color-scheme', 'dark');
  await chooseTheme(page, '浅色');
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
  await chooseTheme(page, '深色');
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  await chooseTheme(page, '跟随系统');
  await expect(page.locator('html')).not.toHaveAttribute('data-theme');
  await page.getByRole('button', { name: '折叠侧栏' }).click();
  await expect(page.getByRole('button', { name: '展开侧栏' })).toBeVisible();
  await page.setViewportSize({ width: 599, height: 900 });
  await expect(page.getByRole('button', { name: '展开侧栏' })).toBeHidden();
  await page.reload();
  await page.setViewportSize({ width: 1440, height: 900 });
  await expect(page.getByRole('button', { name: '展开侧栏' })).toBeVisible();
  await expect(page.locator('.app-brand')).toHaveCount(1);
});

for (const hasTouch of [false, true]) {
test(hasTouch ? 'touch-sized login action and public requests' : 'login keyboard focus moves by real Tab and public requests', async ({ browser, baseURL }, info) => {
  const context = await browser.newContext({ baseURL, hasTouch, viewport: { width: 390, height: 844 } });
  const page = await context.newPage();
  await page.addInitScript(() => {
    const events: { type: string; target: string; ready: string }[] = [];
    Object.assign(window, { loginFocusEvents: events });
    for (const type of ['focusin', 'focusout']) document.addEventListener(type, event => {
      const target = event.target as HTMLElement;
      events.push({ type, target: target.id || target.tagName, ready: document.readyState });
    });
  });
  // Check the actual login shell with the public status route only.
  const unregistered: string[] = [];
  await page.route('**/*', route => {
    const url = new URL(route.request().url());
    if (url.origin === baseURL && (url.pathname === '/' || url.pathname === '/favicon.svg' || url.pathname === '/favicon.ico' || /^\/assets\/index-[\w-]+\.(js|css)$/.test(url.pathname))) return route.continue();
    if (url.origin === baseURL && route.request().method() === 'GET' && url.pathname === '/api/auth/status') {
      return route.fulfill({ json: { ok: true, data: { initialized: true, authenticated: false, setup_available: false } } });
    }
    unregistered.push(url.pathname);
    return route.abort();
  });
  try {
    await page.goto('/');
    const field = page.getByRole('textbox', { name: '管理员密码' }).or(page.locator('#admin-password'));
    await expect(field).toBeVisible();
    if (hasTouch) await field.tap();
    else await expect(field).toBeFocused();
    await field.fill(fixturePassword);
    const remember = page.getByRole('checkbox', { name: /保持登录/ });
    const login = page.getByRole('button', { name: '登录', exact: true });
    if (!hasTouch) {
      await page.keyboard.press('Tab');
      await expect(remember).toBeFocused();
      await page.keyboard.press('Tab');
      await expect(login).toBeFocused();
      expect(await login.evaluate(button => getComputedStyle(button).outlineStyle)).not.toBe('none');
    }
    expect((await login.boundingBox())!.height).toBeGreaterThanOrEqual(44);
    expect(unregistered).toEqual([]);
  } finally {
    const details = await page.evaluate(() => ({
      coarse: matchMedia('(pointer: coarse)').matches, active: document.activeElement?.id || document.activeElement?.tagName,
      events: (window as unknown as { loginFocusEvents: unknown }).loginFocusEvents
    }));
    await info.attach('login-focus', { body: JSON.stringify(details), contentType: 'application/json' });
    await context.close();
  }
});
}

test('overview failure drill-down, counts, long task details and rotation', async ({ page, fixture }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await fixture();
  await page.goto('/');
  await expect(page.getByText('文件获取：待验证').first()).toBeVisible();
  await page.getByRole('button', { name: /本次处理失败/ }).click();
  await expect(page.getByRole('button', { name: '最近一次扫描' })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByRole('button', { name: '失败 1 条' })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByText(/失败影响 3 个视频，涉及 1 条记录/)).toBeVisible();
  const failed = page.getByRole('button', { name: /失败 ×3/ });
  await failed.click();
  await expect(page.getByRole('region', { name: '任务记录详情' })).toContainText('详细诊断');
  for (const [width, height] of [[390, 844], [844, 390], [834, 1194], [1440, 900]]) {
    await page.setViewportSize({ width, height });
    await expect(failed).toHaveAttribute('aria-expanded', 'true');
    await expect(page.getByRole('region', { name: '任务记录详情' })).toContainText('很长的中文演示目录');
    await noOverflow(page);
  }
  await page.getByRole('button', { name: '已加载历史' }).click();
  await page.getByRole('button', { name: '部分完成 1 条' }).click();
  await page.getByRole('button', { name: /本地字幕上传/ }).click();
  await expect(page.getByRole('region', { name: '任务记录详情' })).toContainText('未匹配');
  await page.getByRole('button', { name: /潮汐档案\.zh-CN\.srt/ }).click();
  await expect(page.getByRole('region', { name: '下载记录详情' })).toContainText('调用方');
});

test('directory and filter survive rotation, pending search and return to media', async ({ page, fixture }) => {
  const { calls, releaseSearch } = await fixture({ searchDelay: true });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/');
  await nav(page, '字幕搜索');
  await page.getByRole('button', { name: /演示电影.*个匹配/ }).click();
  const filter = page.getByRole('textbox', { name: '筛选视频或字幕文件' });
  const missing = page.getByRole('button', { name: /^缺中文字幕 \d/ });
  await missing.click();
  await filter.fill('潮汐档案');
  await page.setViewportSize({ width: 1440, height: 900 });
  await expect(missing).toHaveAttribute('aria-pressed', 'true');
  await expect(filter).toHaveValue('潮汐档案');
  await expect(page.getByRole('navigation', { name: '媒体目录路径' })).toContainText('演示电影');
  await page.getByRole('button', { name: '手动搜索', exact: true }).first().click();
  await page.getByRole('textbox', { name: '片名或文件名' }).fill('潮汐档案');
  await page.getByRole('button', { name: '搜索字幕', exact: true }).click();
  await expect(page.getByRole('button', { name: /搜索中/ })).toBeDisabled();
  await page.setViewportSize({ width: 599, height: 844 });
  releaseSearch();
  await expect(page.getByRole('heading', { name: '潮汐档案 中文字幕' })).toBeVisible();
  await expect(page.getByText(/上游暂时不可用/).first()).toBeVisible();
  const low = page.getByRole('button', { name: /低置信结果/ });
  await low.click();
  await expect(low).toHaveAttribute('aria-expanded', 'true');
  await expect(page.getByRole('heading', { name: '其他影片字幕' })).toBeVisible();
  await expect(page.getByText(/全部身份冲突/).first()).toBeVisible();
  await page.getByRole('button', { name: '返回媒体库' }).click();
  await expect(filter).toHaveValue('潮汐档案');
  await expect(page.getByRole('navigation', { name: '媒体目录路径' })).toContainText('演示电影');
  expect(calls).toContain('POST /api/admin/search');
  await noOverflow(page);
});

test('media series, BDMV, subtitles, upload and index maintenance', async ({ page, fixture }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const { calls } = await fixture();
  await page.goto('/');
  await nav(page, '字幕搜索');
  await page.getByRole('button', { name: '全部媒体', exact: true }).click();
  await expect(page.getByText(/主影片版本待确认/).first()).toBeVisible();
  const series = page.locator('.series-details').filter({ hasText: '云端来信' });
  await series.locator('summary').click();
  await expect(series).toHaveAttribute('open', '');
  await expect(series.getByRole('button', { name: '上传字幕', exact: true })).toHaveCount(2);
  await page.setViewportSize({ width: 1194, height: 834 });
  await expect(series).toHaveAttribute('open', '');
  await page.getByRole('button', { name: '批量字幕管理' }).click();
  await expect(page.getByRole('dialog')).toBeVisible();
  await page.getByRole('dialog').getByRole('button', { name: '关闭' }).click();
  const target = page.locator('.media-item').filter({ has: page.getByRole('heading', { name: '潮汐档案', exact: true }) });
  await target.getByRole('button', { name: '上传本地字幕' }).click();
  const dialog = page.getByRole('dialog', { name: '上传本地字幕' });
  await dialog.locator('input[type=file]').setInputFiles({ name: 'demo.srt', mimeType: 'text/plain', buffer: Buffer.from('1\n00:00:01,000 --> 00:00:02,000\n测试字幕\n') });
  await dialog.getByRole('button', { name: '上传到视频旁' }).click();
  await expect(dialog).toContainText('成功 1 · 失败 0 · 未匹配 0');
  await dialog.getByRole('button', { name: '完成', exact: true }).click();
  await page.getByRole('button', { name: '刷新变更', exact: true }).click();
  await expect.poll(() => calls.includes('POST /api/admin/media/refresh?full=0')).toBe(true);
  await page.getByText('索引维护', { exact: true }).click();
  page.once('dialog', dialog => dialog.dismiss());
  await page.getByRole('button', { name: '完整重建', exact: true }).click();
  expect(calls).not.toContain('POST /api/admin/media/refresh?full=1');
  page.once('dialog', dialog => dialog.accept());
  await page.getByRole('button', { name: '完整重建', exact: true }).click();
  await expect.poll(() => calls.includes('POST /api/admin/media/refresh?full=1')).toBe(true);
});

test('draft persists across settings categories and viewport, two independent orderings save', async ({ page, fixture }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const { calls } = await fixture();
  await page.goto('/');
  await nav(page, '服务设置');
  await page.getByRole('button', { name: '检测连接', exact: true }).click();
  const searchOrder = page.locator('.provider-order-columns > div').filter({ has: page.getByRole('heading', { name: '搜索结果顺序' }) });
  const downloadOrder = page.locator('.provider-order-columns > div').filter({ has: page.getByRole('heading', { name: '自动下载顺序' }) });
  const firstDownload = await downloadOrder.locator('.provider-order-list > div').first().innerText();
  await searchOrder.getByTitle('下移', { exact: true }).first().click();
  await expect(searchOrder.locator('.provider-order-list > div').first()).toContainText('ASSRT');
  expect(await downloadOrder.locator('.provider-order-list > div').first().innerText()).toBe(firstDownload);
  await category(page, '扫描与匹配');
  const interval = page.getByRole('spinbutton', { name: /扫描间隔/ });
  await interval.fill('75');
  await page.getByRole('button', { name: '选择文件夹', exact: true }).first().click();
  await expect(page.getByRole('dialog')).toBeVisible();
  await page.getByRole('dialog').getByRole('button', { name: '取消', exact: true }).click();
  await page.setViewportSize({ width: 390, height: 844 });
  await category(page, '账户与安全');
  await expect(page.getByRole('button', { name: '修改密码', exact: true })).toBeVisible();
  await category(page, '扫描与匹配');
  await expect(interval).toHaveValue('75');
  await page.getByRole('button', { name: '保存配置', exact: true }).click();
  await expect.poll(() => calls.includes('PUT /api/admin/config')).toBe(true);
  await expect(interval).toHaveValue('75');
  await category(page, '字幕源');
  await expect(searchOrder.locator('.provider-order-list > div').first()).toContainText('ASSRT');
});

test('credential revision conflict preserves the masked draft', async ({ page, fixture }) => {
  await fixture({ conflict: true });
  await page.goto('/');
  await nav(page, '服务设置');
  const assrt = page.locator('.provider-config-panel').filter({ has: page.getByText('ASSRT 射手网', { exact: true }) }).first();
  const toggle = assrt.getByRole('button', { name: '编辑', exact: true }).first();
  if (await toggle.count() && await toggle.getAttribute('aria-expanded') === 'false') await toggle.click();
  const field = assrt.locator('label').filter({ hasText: 'ASSRT Token' }).locator('input[type=password]');
  await field.fill('fixture-replacement');
  await assrt.getByRole('button', { name: '保存 Token', exact: true }).click();
  await expect(page.getByText('凭据版本冲突，请重试')).toBeVisible();
  await expect(field).toHaveValue('fixture-replacement');
  await expect(field).toHaveAttribute('type', 'password');
});

test('login and password change remain available with failed config', async ({ page, fixture }) => {
  await fixture({ authenticated: false, configFailure: true });
  await page.goto('/');
  const login = page.locator('#admin-password');
  await login.fill('wrong-password');
  await page.getByRole('button', { name: '登录', exact: true }).click();
  await expect(page.getByRole('alert')).toContainText('管理员密码不正确');
  await login.fill(fixturePassword);
  await page.getByRole('button', { name: '登录', exact: true }).click();
  await nav(page, '服务设置');
  await expect(page.getByRole('heading', { name: '服务设置加载失败' })).toBeVisible();
  await category(page, '账户与安全');
  await page.getByRole('button', { name: '修改密码', exact: true }).click();
  const form = page.getByRole('form', { name: '修改管理员密码' });
  await expect(form.locator('input[type=password]')).toHaveCount(3);
  async function change(current: string, confirmation: string) {
    await form.getByLabel('当前密码', { exact: true }).fill(current);
    await form.getByLabel(/新密码（/).fill(fixtureNewPassword);
    await form.getByLabel('确认新密码', { exact: true }).fill(confirmation);
    await form.getByRole('button', { name: '确认修改' }).click();
  }
  await change(fixturePassword, 'different-password');
  await expect(form.getByRole('alert')).toContainText(/不一致|相同/);
  await change('wrong-password', fixtureNewPassword);
  await expect(form.getByRole('alert')).toContainText('当前密码错误');
  await change(fixturePassword, fixtureNewPassword);
  await expect(login).toBeVisible();
  await login.fill(fixtureNewPassword);
  await page.getByRole('button', { name: '登录', exact: true }).click();
  await expect(page.getByRole('navigation', { name: '主要导航' })).toBeVisible();
});

test('empty screens, scan failure and scan progress retain server semantics', async ({ page, fixture }) => {
  const { calls } = await fixture({ empty: true, scanFailure: true });
  await page.goto('/');
  await expect(page.getByText('暂无任务', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: '立即扫描', exact: true }).click();
  await expect(page.getByText(/测试扫描暂不可用/)).toBeVisible();
  await nav(page, '字幕搜索');
  await expect(page.getByText('配置的媒体目录中没有发现视频')).toBeVisible();
  await nav(page, '任务记录');
  await expect(page.getByText('暂无任务记录', { exact: true })).toBeVisible();
  expect(calls).toContain('POST /api/admin/scan');
});

test('successful scan and browser status refresh', async ({ page, fixture }) => {
  const { calls } = await fixture();
  await page.goto('/');
  await expect(page.getByRole('heading', { name: '服务运行中', exact: true })).toBeVisible();
  await page.getByRole('button', { name: '立即扫描', exact: true }).click();
  await expect(page.getByRole('heading', { name: '任务记录', level: 1 })).toBeVisible();
  await nav(page, '运行概览');
  await expect(page.getByRole('heading', { name: '正在扫描媒体库', exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: '扫描中', exact: true })).toBeDisabled();
  expect(calls).toContain('POST /api/admin/scan');
});

test('Chromium desktop browser zoom at 200% reflows every page', async ({ baseURL }, info) => {
  test.skip(info.project.name !== 'chromium', 'Tab zoom API is Chromium-specific');
  const extension = info.outputPath('zoom-extension');
  mkdirSync(extension, { recursive: true });
  writeFileSync(extension + '/manifest.json', JSON.stringify({
    manifest_version: 3, name: 'SubtitleHub local zoom verification', version: '1.0.0',
    host_permissions: ['http://127.0.0.1/*'], background: { service_worker: 'worker.js' }
  }));
  writeFileSync(extension + '/worker.js', 'chrome.runtime.onInstalled.addListener(() => {});');
  const context = await chromium.launchPersistentContext(info.outputPath('profile'), {
    channel: 'chromium', headless: true, viewport: null, baseURL, locale: 'zh-CN',
    args: ['--window-size=1440,900', '--disable-extensions-except=' + extension, '--load-extension=' + extension]
  });
  try {
    const page = context.pages()[0] || await context.newPage();
    const unexpected: string[] = [];
    await install(page, baseURL!, {}, unexpected);
    await page.goto('/');
    await expect(page.getByRole('heading', { name: '运行概览', level: 1 })).toBeVisible();
    const initial = await page.evaluate(() => ({ width: innerWidth, density: devicePixelRatio }));
    const [worker] = context.serviceWorkers();
    const extensionWorker = worker || await context.waitForEvent('serviceworker');
    const actualZoom = await extensionWorker.evaluate(async url => {
      const { tabs } = (globalThis as unknown as { chrome: { tabs: {
        query(options: object): Promise<{ url?: string; id?: number }[]>;
        setZoom(id: number, factor: number): Promise<void>;
        getZoom(id: number): Promise<number>;
      } } }).chrome;
      const app = (await tabs.query({})).find(tab => tab.url === url);
      if (app?.id === undefined) throw new Error('Local test tab missing');
      await tabs.setZoom(app.id, 2);
      return tabs.getZoom(app.id);
    }, page.url());
    expect(actualZoom).toBe(2);
    await expect.poll(() => page.evaluate(() => devicePixelRatio)).toBe(initial.density * 2);
    expect(await page.evaluate(() => innerWidth)).toBeLessThanOrEqual(Math.ceil(initial.width / 2) + 2);
    for (const title of ['运行概览', '字幕搜索', '任务记录', '服务设置']) {
      if (title !== '运行概览') await nav(page, title);
      await noOverflow(page);
    }
    const preferences = await openViewPreferences(page);
    await preferences.getByLabel('应用内缩放').selectOption('150');
    await page.keyboard.press('Escape');
    await expect(page.locator('html')).toHaveCSS('font-size', '24px');
    for (const title of ['运行概览', '字幕搜索', '任务记录', '服务设置']) {
      await nav(page, title);
      await noOverflow(page);
    }
    expect(unexpected).toEqual([]);
    const path = info.outputPath('desktop-200-percent.png');
    await page.screenshot({ path, animations: 'disabled' });
    await info.attach('Chromium 200 percent zoom', { path, contentType: 'image/png' });
  } finally {
    await context.close();
  }
});

test('visible shell and key text colors meet contrast targets in both themes', async ({ page, fixture }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await fixture();
  await page.goto('/');
  for (const colorScheme of ['light', 'dark']) {
    await chooseTheme(page, colorScheme === 'light' ? '浅色' : '深色');
    await expect(page.locator('html')).toHaveAttribute('data-theme', colorScheme);
    const colors = await page.evaluate(() => {
      const styles = getComputedStyle(document.documentElement);
      const color = (key: string) => styles.getPropertyValue('--' + key).trim();
      const toggle = document.querySelector('.sidebar-toggle')!.getBoundingClientRect();
      const brand = [...document.querySelectorAll('.app-brand .brand-mark, .app-brand .brand-name')];
      return {
        pairs: [['text', 'bg'], ['muted', 'panel'], ['primary', 'primary-soft'], ['green', 'green-soft'],
          ['red', 'red-soft'], ['amber', 'amber-soft']].map(([fg, bg]) => [color(fg), color(bg)])
          .concat([['#fff', color('service-start')], ['#eaf1ff', color('service-end')]]),
        brandClear: brand.every(element => element.getBoundingClientRect().right <= toggle.left)
      };
    });
    function luminosity(hex: string) {
      const digits = hex.slice(1);
      const normalized = digits.length === 3 ? Array.from(digits, digit => digit + digit).join('') : digits;
      const rgb = normalized.match(/../g)!.map(value => parseInt(value, 16) / 255);
      const channels = rgb.map(value => value <= .04045 ? value / 12.92 : ((value + .055) / 1.055) ** 2.4);
      return .2126 * channels[0] + .7152 * channels[1] + .0722 * channels[2];
    }
    const pairs = colors.pairs.map(([foreground, background]) => [foreground.startsWith('var') ? '#2563eb' : foreground, background]);
    for (const [foreground, background] of pairs) {
      const first = luminosity(foreground);
      const second = luminosity(background);
      expect((Math.max(first, second) + .05) / (Math.min(first, second) + .05), foreground + ' on ' + background).toBeGreaterThanOrEqual(4.5);
    }
    expect(colors.brandClear).toBe(true);
  }
});

test.describe('coarse pointer over the responsive shell', () => {
  test.use({ hasTouch: true, viewport: { width: 390, height: 844 } });
  test('touch navigation and keyboard avoidance preserve the draft filter', async ({ page, fixture }) => {
    await fixture();
    await page.goto('/');
    const navigation = page.getByRole('navigation', { name: '主要导航' });
    const search = navigation.getByRole('button', { name: '字幕搜索' });
    expect((await search.boundingBox())!.height).toBeGreaterThanOrEqual(44);
    await search.tap();
    const filter = page.getByRole('textbox', { name: '筛选视频或字幕文件' });
    await filter.fill('潮汐档案');
    await expect(navigation).toBeHidden();
    await filter.blur();
    await expect(navigation).toBeVisible();
    await expect(filter).toHaveValue('潮汐档案');
  });
});

test('manual download updates the media filter and ignored movies can be restored', async ({ page, fixture }) => {
  const { calls } = await fixture();
  await page.goto('/');
  await nav(page, '字幕搜索');
  await page.getByRole('button', { name: '全部媒体', exact: true }).click();
  await page.getByRole('button', { name: /^缺中文字幕 \d/ }).click();
  const movie = page.locator('.media-item').filter({ has: page.getByRole('heading', { name: '潮汐档案', exact: true }) });
  await movie.getByRole('button', { name: '手动选择字幕' }).click();
  await expect(page.getByRole('heading', { name: '为指定视频选择字幕' })).toBeVisible();
  await page.getByRole('button', { name: '搜索字幕', exact: true }).click();
  const result = page.locator('.result-card').filter({ has: page.getByRole('heading', { name: '潮汐档案 中文字幕' }) });
  await result.getByText('匹配依据', { exact: true }).click();
  await expect(result.getByText(/标题与年份一致/)).toBeVisible();
  await result.getByRole('button', { name: '保存到视频旁', exact: true }).click();
  await expect(movie).toContainText('已有外挂中文字幕');
  await expect(page.getByRole('button', { name: /^全部 \d/ })).toHaveAttribute('aria-pressed', 'true');
  page.once('dialog', prompt => prompt.accept());
  await movie.getByRole('button', { name: '忽略此影片' }).click();
  await page.getByRole('button', { name: '已忽略 1', exact: true }).click();
  await expect(movie).toContainText('已手动忽略');
  page.once('dialog', prompt => prompt.accept());
  await movie.getByRole('button', { name: '恢复统计与扫描' }).click();
  await expect(page.getByRole('button', { name: '已忽略 0', exact: true })).toBeVisible();
  expect(calls).toContain('POST /api/admin/media/save');
  expect(calls.filter(call => call === 'POST /api/admin/media/ignore')).toHaveLength(2);
});

test('desktop drag changes only the selected provider priority', async ({ page, fixture }, info) => {
  test.skip(info.project.name !== 'chromium', 'Desktop drag is covered in Chromium');
  await fixture();
  await page.goto('/');
  await nav(page, '服务设置');
  const search = page.getByRole('heading', { name: '搜索结果顺序' }).locator('..');
  const download = page.getByRole('heading', { name: '自动下载顺序' }).locator('..');
  const initial = await download.locator('.provider-order-list').innerText();
  await search.getByRole('button', { name: '拖动 OpenSubtitles 调整搜索顺序' }).dragTo(
    search.getByRole('button', { name: '拖动 SubHD Web 调整搜索顺序' })
  );
  await expect(search.locator('.provider-order-list > div').first()).toContainText('OpenSubtitles');
  expect(await download.locator('.provider-order-list').innerText()).toBe(initial);
});

test('Candidate R1 shows the library above the phone fold and wraps tablet metrics', async ({ page, fixture }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await fixture({ showcase: true });
  await page.goto('/');
  await nav(page, '字幕搜索');
  const stats = page.locator('.library-stats');
  await expect(stats).toContainText(String(showcaseCount));
  const cards = page.locator('.media-folder-card');
  await expect(cards).toHaveCount(4);
  const top = await cards.first().evaluate(card => card.getBoundingClientRect().top);
  const navTop = await page.getByRole('navigation', { name: '主要导航' }).evaluate(nav => nav.getBoundingClientRect().top);
  expect(top + 32).toBeLessThan(navTop);
  const columns = () => stats.evaluate(grid => getComputedStyle(grid).gridTemplateColumns.split(' ').length);
  await page.setViewportSize({ width: 834, height: 1194 });
  await expect.poll(columns).toBe(2);
  await page.setViewportSize({ width: 1194, height: 834 });
  await expect.poll(columns).toBe(4);
  await page.getByRole('button', { name: '全部媒体', exact: true }).click();
  await page.getByRole('button', { name: /^全部 \d/ }).click();
  await page.getByRole('textbox', { name: '筛选视频或字幕文件' }).fill(showcaseTitle);
  await expect(page.getByRole('heading', { name: showcaseTitle, exact: true })).toBeVisible();
  const poster = page.locator('.media-poster img');
  await poster.scrollIntoViewIfNeeded();
  await expect.poll(() => poster.evaluate((img: HTMLImageElement) => [img.naturalWidth, img.naturalHeight])).toEqual([320, 480]);
  await noOverflow(page);
});
