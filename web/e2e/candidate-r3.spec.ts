import { expect, fixturePassword, test, version as fixtureVersion } from './fixture';
import { chooseTheme, openViewPreferences } from './shell-controls';

const navigation = (page: import('@playwright/test').Page) => page.getByRole('navigation', { name: '主要导航' });

test('R3 shell keeps identification fixed and the account menu keyboard reachable', async ({ page, fixture }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await fixture();
  await page.goto('/');
  const logo = page.locator('.app-brand .brand-mark');
  const footer = page.locator('.sidebar-footer');
  const toggle = page.locator('.sidebar-toggle');
  const version = footer.getByRole('button', { name: /版本详情/ });
  await expect(toggle).toHaveCount(1);
  await expect(toggle).toBeVisible();
  await expect(toggle).toHaveAccessibleName('折叠侧栏');
  await expect(toggle).toHaveAttribute('aria-controls', 'main-navigation');
  await expect(footer.getByRole('button')).toHaveCount(1);
  const first = (await logo.boundingBox())!;
  expect(first.x).toBeLessThan(24);
  const controls = page.locator('.workspace-controls');
  await expect(controls.getByRole('button')).toHaveCount(4);
  const account = controls.getByRole('button', { name: '管理员账户' });
  await account.focus();
  await page.keyboard.press('Enter');
  const menu = page.getByRole('dialog', { name: '管理员账户' });
  await expect(menu.getByRole('heading')).toBeFocused();
  await page.keyboard.press('Tab');
  await expect(menu.getByRole('button', { name: '关闭面板' })).toBeFocused();
  await page.keyboard.press('Tab');
  await expect(menu.getByRole('button', { name: '账户与安全' })).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(menu).toBeHidden();
  await expect(account).toBeFocused();
  await account.click();
  await page.getByRole('heading', { name: '运行概览', level: 1 }).click();
  await expect(menu).toBeHidden();
  await expect(account).toBeFocused();
  await version.focus();
  await page.keyboard.press('Tab');
  await expect(toggle).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(toggle).toHaveAccessibleName('展开侧栏');
  expect((await logo.boundingBox())!.x).toBe(first.x);
  await expect(navigation(page)).toHaveCSS('width', '64px');
  await version.click();
  await expect(page.getByRole('dialog', { name: '关于 SubtitleHub' }).locator('.about-details dd')).toHaveText('v' + fixtureVersion.replace(/\.[0-9a-f]{40}$/i, ''));
  await expect(page.getByRole('dialog', { name: '关于 SubtitleHub' }).locator('.about-details dt')).toHaveText(['版本']);
  await page.keyboard.press('Escape');
  await expect(version).toBeFocused();
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(footer).toBeHidden();
  await expect(toggle).toBeHidden();
  await expect(page.locator('.mobile-brand')).toBeVisible();
  await expect(navigation(page)).toBeVisible();
  await account.click();
  await menu.getByRole('button', { name: '关于 SubtitleHub' }).click();
  await expect(page.getByRole('dialog', { name: '关于 SubtitleHub' }).locator('.about-details dd')).toHaveText('v' + fixtureVersion.replace(/\.[0-9a-f]{40}$/i, ''));
  await expect(page.getByRole('dialog', { name: '关于 SubtitleHub' }).locator('.about-details dt')).toHaveText(['版本']);
});

const railCases = [
  { width: 1080, height: 2100, zoom: 100, density: 'standard' },
  { width: 1080, height: 2100, zoom: 150, density: 'comfortable' },
  { width: 720, height: 190, zoom: 80, density: 'compact' },
  { width: 839, height: 300, zoom: 90, density: 'comfortable' },
  { width: 840, height: 240, zoom: 110, density: 'standard' },
  { width: 720, height: 210, zoom: 125, density: 'compact' }
];

for (const { width, height, zoom, density } of railCases) {
  test(`R3 rail has no horizontal overflow at ${width}×${height}, ${zoom}% ${density}`, async ({ page, fixture }) => {
    await page.setViewportSize({ width, height });
    await page.addInitScript(preferences => localStorage.setItem('subtitlehub-view-preferences-v1', JSON.stringify(preferences)), {
      version: 1, theme: 'light', sidebar: 'expanded', zoom, density
    });
    await fixture();
    await page.goto('/');
    await expect(page.locator('html')).toHaveAttribute('data-density', density);
    await expect(page.locator('html')).toHaveCSS('font-size', zoom * .16 + 'px');
    const toggle = page.locator('.sidebar-toggle');
    const nav = navigation(page);
    await expect(nav.locator('.nav-label').first()).toHaveCSS('text-align', 'start');
    const positions = [];
    for (const expanded of [true, false]) {
      if (!expanded) await toggle.click();
      await expect(toggle).toHaveAttribute('aria-expanded', String(expanded));
      const geometry = await toggle.evaluate(button => {
        const selectors = ['.app-sidebar', '.adaptive-navigation', '.sidebar-footer', '.app-brand', '.sidebar-toggle'];
        const overflows = selectors.map(selector => {
          const element = document.querySelector(selector)!;
          return [selector, element.scrollWidth - element.clientWidth];
        });
        const bounds = button.getBoundingClientRect();
        const boundary = document.querySelector('.app-sidebar')!.getBoundingClientRect().right;
        const overlap = [...document.querySelectorAll('.app-brand .brand-mark, .app-brand .brand-name, .adaptive-navigation button, .workspace-context, .workspace-controls > button')]
          .some(element => {
            const rect = element.getBoundingClientRect();
            return rect.left < bounds.right && rect.right > bounds.left && rect.top < bounds.bottom && rect.bottom > bounds.top;
          });
        return { overflows, boundary, top: bounds.top, left: bounds.left, right: bounds.right, overlap };
      });
      for (const [selector, overflow] of geometry.overflows) expect(overflow, String(selector)).toBe(0);
      expect(geometry.left).toBeLessThan(geometry.boundary);
      expect(geometry.right).toBeGreaterThan(geometry.boundary);
      expect(geometry.overlap).toBe(false);
      await expect(nav).toHaveCSS('overflow-x', 'hidden');
      positions.push(geometry);
    }
    const [expanded, collapsed] = positions;
    expect(collapsed.top).toBe(expanded.top);
    expect(expanded.left - collapsed.left).toBeCloseTo(expanded.boundary - collapsed.boundary, 1);

    if (height <= 240) {
      expect(await nav.evaluate(el => el.scrollHeight)).toBeGreaterThan(await nav.evaluate(el => el.clientHeight));
      const links = nav.getByRole('button');
      const count = await links.count();
      await links.first().focus();
      for (let index = 1; index < count; index++) await page.keyboard.press('Tab');
      await expect(links.last()).toBeFocused();
      await expect(links.last()).toHaveCSS('outline-style', 'solid');
      await expect.poll(() => nav.evaluate(el => el.scrollTop)).toBeGreaterThan(0);
      await expect.poll(() => nav.evaluate(el => el.scrollLeft)).toBe(0);
    }
  });
}

test('R3 display choices migrate, persist and reset without saving business drafts', async ({ page, fixture }) => {
  await page.setViewportSize({ width: 1280, height: 720 });
  await page.addInitScript(() => {
    if (!localStorage.getItem('subtitlehub-view-preferences-v1')) {
      localStorage.setItem('subtitlehub-sidebar-collapsed', 'true');
      localStorage.setItem('subtitlehub-theme', 'dark');
    }
  });
  const { calls } = await fixture();
  await page.goto('/');
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  await expect(navigation(page)).toHaveCSS('width', '64px');
  await navigation(page).getByRole('button', { name: '服务设置' }).click();
  await page.getByRole('tab', { name: '扫描与匹配' }).click();
  const interval = page.getByRole('spinbutton', { name: /扫描间隔/ });
  await interval.fill('75');
  const controls = await openViewPreferences(page);
  const zoom = controls.getByLabel('应用内缩放');
  const density = controls.getByLabel('显示密度');
  const sidebar = controls.getByLabel('侧栏');
  for (const [index, value] of ['80', '90', '100', '110', '125', '150'].entries()) {
    await zoom.selectOption(value);
    await density.selectOption(['compact', 'standard', 'comfortable'][index % 3]);
    await expect(page.locator('html')).toHaveCSS('font-size', Number(value) * .16 + 'px');
  }
  await sidebar.selectOption('expanded');
  await page.keyboard.press('Escape');
  await expect(interval).toHaveValue('75');
  expect(calls.filter(call => call === 'PUT /api/admin/config')).toHaveLength(0);
  await page.reload();
  await expect(page.locator('html')).toHaveAttribute('data-density', 'comfortable');
  await expect(navigation(page)).toHaveCSS('width', '312px');
  await page.setViewportSize({ width: 690, height: 430 });
  await expect(navigation(page)).toHaveCSS('width', '96px');
  await page.setViewportSize({ width: 1024, height: 768 });
  await expect(navigation(page)).toHaveCSS('width', '312px');
  const restored = await openViewPreferences(page);
  await expect(restored.getByLabel('应用内缩放')).toHaveValue('150');
  await restored.getByRole('button', { name: '重置显示偏好' }).click();
  await expect(restored.getByLabel('侧栏')).toHaveValue('auto');
  await expect(page.locator('html')).toHaveCSS('font-size', '16px');
  await expect(page.locator('html')).not.toHaveAttribute('data-theme');
  await page.keyboard.press('Escape');
  await page.emulateMedia({ colorScheme: 'dark' });
  await expect(page.locator('html')).toHaveCSS('color-scheme', 'dark');
  await page.emulateMedia({ colorScheme: 'light' });
  await expect(page.locator('html')).toHaveCSS('color-scheme', 'light');
});

test('R3 service failure is stale, alert links are real, and logout clears actual drafts', async ({ page, fixture }) => {
  const { calls } = await fixture();
  await page.goto('/');
  const state = page.getByRole('button', { name: '服务状态：服务可达' });
  await expect(state).toBeVisible();
  const overviewRequests = calls.filter(call => call === 'GET /api/admin/overview').length;
  await state.click();
  await expect(page.getByRole('dialog', { name: '服务状态' })).toContainText('最近一次响应');
  await page.keyboard.press('Escape');
  expect(calls.filter(call => call === 'GET /api/admin/overview')).toHaveLength(overviewRequests);
  await page.route('**/api/admin/overview', route => route.fulfill({ status: 503, json: { ok: false, error: '合成连接故障' } }), { times: 1 });
  await navigation(page).getByRole('button', { name: '运行概览' }).click();
  await expect(page.getByRole('button', { name: '服务状态：数据已过期' })).toBeVisible();
  await page.getByRole('button', { name: '当前运行异常', exact: true }).click();
  await page.getByRole('dialog', { name: '当前运行异常' }).getByRole('button', { name: /ASSRT/ }).click();
  await expect(page.getByRole('heading', { name: '字幕源管理与顺序' })).toBeVisible();
  await page.getByRole('tab', { name: '扫描与匹配' }).click();
  await page.getByRole('spinbutton', { name: /扫描间隔/ }).fill('76');
  await page.getByRole('button', { name: '管理员账户', exact: true }).click();
  const repeated = page.getByRole('dialog', { name: '管理员账户' });
  page.once('dialog', dialog => { expect(dialog.message()).toContain('未保存'); return dialog.dismiss(); });
  await repeated.getByRole('button', { name: '退出登录' }).click();
  expect(calls).not.toContain('POST /api/auth/logout');
  await chooseTheme(page, '浅色');
  await page.getByRole('button', { name: '管理员账户', exact: true }).click();
  page.once('dialog', dialog => dialog.accept());
  await repeated.getByRole('button', { name: '退出登录' }).click();
  await expect(page.locator('.app-shell')).toHaveCount(0);
  await expect(page.locator('#admin-password')).toBeVisible();
  await page.locator('#admin-password').fill(fixturePassword);
  await page.getByRole('button', { name: '登录', exact: true }).click();
  await navigation(page).getByRole('button', { name: '服务设置' }).click();
  await page.getByRole('tab', { name: '扫描与匹配' }).click();
  await expect(page.getByRole('spinbutton', { name: /扫描间隔/ })).not.toHaveValue('76');
  expect(calls.filter(call => call === 'POST /api/auth/logout')).toHaveLength(1);
});

for (const [index, label] of ['运行概览', '字幕搜索', '任务记录', '服务设置'].entries()) {
  test('R3 viewport and scaling matrix for ' + label, async ({ page, fixture }) => {
    await page.setViewportSize({ width: 1280, height: 720 });
    await fixture({ showcase: true, paginationTasks: true });
    await page.goto('/');
    await navigation(page).getByRole('button', { name: label }).click();
    const combos = [[360, 800, 80], [430, 932, 150], [844, 390, 100], [768, 1024, 125], [1024, 768, 110],
      [1280, 720, 90], [1920, 1080, 150], [2560, 1440, 100], [3840, 2160, 100]];
    for (const [width, height, scale] of combos) {
      await page.setViewportSize({ width, height });
      const settings = await openViewPreferences(page);
      await settings.getByLabel('应用内缩放').selectOption(String(scale));
      await settings.getByLabel('显示密度').selectOption(['compact', 'standard', 'comfortable'][index % 3]);
      await page.keyboard.press('Escape');
      await expect.poll(() => page.evaluate(() => {
        const main = document.getElementById('main-content')!;
        return Math.max(document.documentElement.scrollWidth - document.documentElement.clientWidth, main.scrollWidth - main.clientWidth);
      })).toBeLessThanOrEqual(1);
    }
  });
}
