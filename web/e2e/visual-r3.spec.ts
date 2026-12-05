import type { Page } from '@playwright/test';
import { mkdirSync } from 'node:fs';
import { expect, test } from './fixture';
import { chooseTheme, openViewPreferences } from './shell-controls';

async function capture(page: Page, file: string) {
  await page.evaluate(async () => {
    document.getElementById('main-content')?.scrollTo(0, 0);
    await document.fonts.ready;
    await Promise.all([...document.images].filter(image => {
      const box = image.getBoundingClientRect();
      return box.bottom > 0 && box.top < innerHeight;
    }).map(image => image.decode().catch(() => {})));
  });
  await page.screenshot({ path: file, animations: 'disabled', caret: 'hide', scale: 'css' });
}

test('R3 review frames for shell, business pages, and display choices', async ({ page, fixture }, info) => {
  const out = '../.build/candidate-r3/visual/' + info.project.name;
  mkdirSync(out, { recursive: true });
  await page.setViewportSize({ width: 1440, height: 900 });
  await fixture({ showcase: true, paginationTasks: true });
  await page.goto('/');
  const nav = page.getByRole('navigation', { name: '主要导航' });
  await expect(nav).toBeVisible();
  const forPage = async (label: string) => {
    await nav.getByRole('button', { name: label }).click();
    await expect(page.getByRole('heading', { name: label, level: 1 })).toBeVisible();
  };
  await chooseTheme(page, '浅色');
  await expect(page.getByRole('heading', { name: '服务运行中' })).toBeVisible();
  await capture(page, out + '/01-desktop-expanded.png');
  await page.getByRole('button', { name: '折叠侧栏' }).click();
  await expect(nav).toHaveCSS('width', '64px');
  await capture(page, out + '/02-desktop-collapsed.png');
  await forPage('字幕搜索');
  await page.getByRole('button', { name: '全部媒体', exact: true }).click();
  await expect(page.locator('.media-poster img').first()).toBeVisible();
  await capture(page, out + '/03-search-posters.png');
  await forPage('任务记录');
  await expect(page.locator('#task-records .adaptive-record-row')).toHaveCount(20);
  await capture(page, out + '/04-task-records.png');
  await page.setViewportSize({ width: 1024, height: 768 });
  await forPage('服务设置');
  await expect(page.getByRole('heading', { name: '字幕源管理与顺序' })).toBeVisible();
  await capture(page, out + '/05-tablet-settings.png');
  await page.setViewportSize({ width: 768, height: 1024 });
  await chooseTheme(page, '深色');
  await page.getByRole('button', { name: '管理员账户', exact: true }).click();
  await capture(page, out + '/06-tablet-account.png');
  await page.keyboard.press('Escape');
  await page.setViewportSize({ width: 390, height: 844 });
  const preferences = await openViewPreferences(page);
  await preferences.getByLabel('应用内缩放').selectOption('125');
  await preferences.getByLabel('显示密度').selectOption('compact');
  await capture(page, out + '/07-phone-preferences.png');
  await page.keyboard.press('Escape');
  await forPage('字幕搜索');
  await capture(page, out + '/08-phone-search.png');
});

test('R3 review frames for error, empty results and login', async ({ page, fixture }, info) => {
  const out = '../.build/candidate-r3/visual/' + info.project.name;
  mkdirSync(out, { recursive: true });
  await page.setViewportSize({ width: 390, height: 844 });
  await fixture({ empty: true, configFailure: true });
  await page.goto('/');
  const nav = page.getByRole('navigation', { name: '主要导航' });
  await nav.getByRole('button', { name: '任务记录' }).click();
  await expect(page.getByText('暂无任务记录')).toBeVisible();
  await capture(page, out + '/09-phone-empty.png');
  await nav.getByRole('button', { name: '服务设置' }).click();
  await expect(page.getByRole('heading', { name: '服务设置加载失败' })).toBeVisible();
  await capture(page, out + '/10-phone-error.png');
  await page.getByRole('button', { name: '管理员账户', exact: true }).click();
  await page.getByRole('dialog', { name: '管理员账户' }).getByRole('button', { name: '退出登录' }).click();
  await expect(page.locator('#admin-password')).toBeVisible();
  await capture(page, out + '/11-phone-login.png');
});
