import type { Page, TestInfo } from '@playwright/test';
import { mkdirSync } from 'node:fs';
import { expect, test } from './fixture';
import { chooseTheme } from './shell-controls';

const shellPages = ['运行概览', '字幕搜索', '任务记录', '服务设置'] as const;

function navigation(page: Page) {
  return page.getByRole('navigation', { name: '主要导航' });
}

async function visit(page: Page, label: string) {
  await navigation(page).getByRole('button', { name: label, exact: true }).click();
  await expect(page.getByRole('heading', { name: label, level: 1 })).toBeVisible();
}

async function capture(page: Page, info: TestInfo, frame: string, resetScroll = true) {
  if (process.env.ADAPTIVE_R2_BUILD !== '1') return;
  const path = '../.build/candidate-r2/screenshots/r2-details/' + info.project.name;
  mkdirSync(path, { recursive: true });
  await page.evaluate(async top => {
    if (top) document.getElementById('main-content')?.scrollTo(0, 0);
    await document.fonts.ready;
  }, resetScroll);
  await page.screenshot({ path: path + '/' + frame + '.png', animations: 'disabled', caret: 'hide', scale: 'css' });
}

async function noOverflow(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(1);
}

test('R2 rail preference, reduced motion and space recovery on all four pages', async ({ page, fixture }, info) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await fixture({ showcase: true });
  await page.goto('/');
  const toggle = page.locator('.sidebar-toggle');
  const rail = navigation(page);
  const workspace = page.locator('.workspace');
  const anchor = rail.locator('.nav-icon').first();
  for (const [index, label] of shellPages.entries()) {
    if (index) await visit(page, label);
    await expect(toggle).toHaveAttribute('aria-expanded', 'true');
    await expect(rail).toHaveCSS('width', '208px');
    const iconLeft = (await anchor.boundingBox())!.x;
    const expandedWidth = (await workspace.boundingBox())!.width;
    await capture(page, info, 'desktop-' + index + '-expanded');
    await toggle.click();
    await expect(toggle).toHaveAttribute('aria-expanded', 'false');
    await expect(rail).toHaveCSS('width', '64px');
    expect(parseFloat(await rail.evaluate(el => getComputedStyle(el).transitionDuration))).toBe(0);
    expect((await anchor.boundingBox())!.x).toBeCloseTo(iconLeft, 1);
    expect((await workspace.boundingBox())!.width - expandedWidth).toBeCloseTo(144, 0);
    await expect(rail.getByRole('button', { name: label })).toHaveAttribute('aria-current', 'page');
    await noOverflow(page);
    await capture(page, info, 'desktop-' + index + '-collapsed');
    await toggle.click();
  }
  await page.setViewportSize({ width: 690, height: 910 });
  await expect(toggle).toBeHidden();
  await expect(rail).toHaveCSS('width', '64px');
  await page.setViewportSize({ width: 768, height: 1024 });
  await expect(toggle).toHaveAttribute('aria-expanded', 'true');
  await toggle.click();
  await expect(rail).toHaveCSS('width', '64px');
  await page.reload();
  await expect(toggle).toHaveAttribute('aria-expanded', 'false');
  await page.setViewportSize({ width: 1180, height: 820 });
  await expect(rail).toHaveCSS('width', '64px');
  await chooseTheme(page, '浅色');
  await expect(rail).toHaveCSS('width', '64px');
  await page.setViewportSize({ width: 430, height: 932 });
  await expect(toggle).toBeHidden();
  await expect(rail).toHaveCSS('width', '430px');
  await noOverflow(page);
});

test('R2 task pagination filters before slicing, preserves scope counts and clamps on refresh', async ({ page, fixture }, info) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const { setTaskCount, calls } = await fixture({ paginationTasks: true });
  await page.goto('/');
  await visit(page, '任务记录');
  const panel = page.locator('#task-records');
  const rows = panel.locator('.adaptive-record-row');
  const pager = page.getByRole('navigation', { name: '任务记录分页' });
  const size = pager.getByRole('combobox', { name: '每页' });
  const next = pager.getByRole('button', { name: '下一页' });
  const previous = pager.getByRole('button', { name: '上一页' });
  const last = pager.getByRole('button', { name: '末页' });
  const failed = panel.getByRole('button', { name: /^失败 287 条$/ });
  const range = (value: string) => expect(pager.getByText(value, { exact: true })).toBeVisible();
  await expect(size).toHaveValue('20');
  await expect(rows).toHaveCount(20);
  await expect(rows.first()).toContainText('失败 ×3');
  await expect(panel.getByText(/失败影响 434 个视频，涉及 287 条记录/)).toBeVisible();
  await expect(panel.getByRole('button', { name: '成功 213 条' })).toBeVisible();
  await capture(page, info, 'tasks-page-one');
  await pager.scrollIntoViewIfNeeded();
  await capture(page, info, 'desktop-task-pagination-controls', false);
  await next.click();
  await range('显示 21–40 条 · 筛选结果 500 条');
  await expect(panel.getByRole('heading', { name: '处理记录' })).toBeFocused();
  await previous.click();
  await range('显示 1–20 条 · 筛选结果 500 条');
  await pager.getByRole('button', { name: '第 3 页', exact: true }).click();
  await range('显示 41–60 条 · 筛选结果 500 条');
  await last.click();
  await range('显示 481–500 条 · 筛选结果 500 条');
  await expect(next).toBeDisabled();
  await failed.click();
  await range('显示 1–20 条 · 筛选结果 287 条');
  await expect(panel.getByText('已加载 500 条')).toBeVisible();
  await last.click();
  await expect(rows).toHaveCount(7);
  await range('显示 281–287 条 · 筛选结果 287 条');
  await capture(page, info, 'tasks-failed-last-page');
  await page.locator('.sidebar-toggle').click();
  await chooseTheme(page, '深色');
  await page.setViewportSize({ width: 390, height: 844 });
  await range('显示 281–287 条 · 筛选结果 287 条');
  await noOverflow(page);
  await capture(page, info, 'phone-tasks-failed-last-page');
  await pager.scrollIntoViewIfNeeded();
  await capture(page, info, 'phone-task-pagination-controls', false);
  await page.setViewportSize({ width: 1440, height: 900 });
  await pager.getByRole('button', { name: '首页' }).click();
  await rows.first().click();
  await expect(panel.getByRole('region', { name: '任务记录详情' }).filter({ visible: true })).toContainText('详细诊断');
  await size.selectOption('50');
  await expect(rows).toHaveCount(50);
  await size.selectOption('100');
  await expect(rows).toHaveCount(100);
  await last.click();
  await expect(rows).toHaveCount(87);

  const refresh = page.getByRole('button', { name: '刷新记录' });
  await refresh.click();
  await range('显示 201–287 条 · 筛选结果 287 条');
  setTaskCount(155);
  await refresh.click();
  await range('显示 101–154 条 · 筛选结果 154 条');
  await expect(rows).toHaveCount(54);
  await panel.getByRole('button', { name: '最近一次扫描' }).click();
  await range('显示 1–1 条 · 筛选结果 1 条');
  await panel.getByRole('button', { name: '部分完成 0 条' }).click();
  await expect(rows).toHaveCount(0);
  await expect(panel.getByText('当前筛选没有任务记录')).toBeVisible();
  await range('显示 0–0 条 · 筛选结果 0 条');
  await page.reload();
  await page.getByRole('button', { name: /本次处理失败/ }).click();
  await expect(panel.getByRole('button', { name: '最近一次扫描' })).toHaveAttribute('aria-pressed', 'true');
  await expect(size).toHaveValue('100');
  await range('显示 1–1 条 · 筛选结果 1 条');
  expect(calls.filter(call => call === 'GET /api/admin/tasks').length).toBeGreaterThanOrEqual(4);
});

test.describe('R2 settings on a touch-capable screen', () => {
  test.use({ hasTouch: true, viewport: { width: 768, height: 1024 } });
  test('horizontal tabs keep drafts and reflow independent provider queues', async ({ page, fixture }, info) => {
    const { calls } = await fixture();
    await page.goto('/');
    await visit(page, '服务设置');
    const tabs = page.getByRole('tablist', { name: '设置分类' });
    const providers = tabs.getByRole('tab', { name: '字幕源' });
    const scan = tabs.getByRole('tab', { name: '扫描与匹配' });
    const account = tabs.getByRole('tab', { name: '账户与安全' });
    const columns = page.locator('.provider-order-columns');
    const toggle = page.locator('.sidebar-toggle');
    const labels = await tabs.getByRole('tab').evaluateAll(items => items.map(tab => Math.round(tab.getBoundingClientRect().top)));
    expect(new Set(labels).size).toBe(1);
    const layout = () => columns.evaluate(el => getComputedStyle(el).gridTemplateColumns.split(' ').length);
    await expect.poll(layout).toBe(2);
    await toggle.tap();
    await expect.poll(layout).toBe(1);
    const search = page.getByRole('heading', { name: '搜索结果顺序' }).locator('..');
    const download = page.getByRole('heading', { name: '自动下载顺序' }).locator('..');
    const downloadBefore = await download.locator('.provider-order-list').innerText();
    await search.locator('.provider-order-list > div').nth(1).getByRole('button', { name: /^上移 / }).tap();
    await expect(search.locator('.provider-order-list > div').first()).toContainText('ASSRT');
    expect(await download.locator('.provider-order-list').innerText()).toBe(downloadBefore);
    await providers.focus();
    await providers.press('ArrowRight');
    await expect(scan).toBeFocused();
    await expect(scan).toHaveAttribute('aria-selected', 'true');
    const interval = page.getByRole('spinbutton', { name: /扫描间隔/ });
    await interval.fill('75');
    await account.tap();
    await expect(page.getByRole('button', { name: '修改密码' })).toBeVisible();
    await expect(page.getByRole('button', { name: '保存配置' })).toBeHidden();
    await chooseTheme(page, '浅色');
    await toggle.tap();
    await page.setViewportSize({ width: 390, height: 844 });
    await scan.tap();
    await expect(interval).toHaveValue('75');
    await interval.blur();
    await noOverflow(page);
    await capture(page, info, 'phone-settings-scan');
    await providers.tap();
    await expect(search.locator('.provider-order-list > div').first()).toContainText('ASSRT');
    await page.getByRole('button', { name: '检测连接', exact: true }).tap();
    await expect.poll(() => calls.filter(call => /POST .*providers.*test/.test(call)).length).toBeGreaterThan(0);
    await page.getByRole('button', { name: '保存配置', exact: true }).tap();
    await expect.poll(() => calls.filter(call => call === 'PUT /api/admin/config').length).toBe(1);
    await scan.tap();
    await expect(interval).toHaveValue('75');
  });
});
