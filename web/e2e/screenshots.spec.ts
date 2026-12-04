import { mkdirSync } from 'node:fs';
import { expect, test, version } from './fixture';

const layouts = [
  ['phone', 390, 844],
  ['tablet-portrait', 834, 1194],
  ['tablet-landscape', 1194, 834],
  ['desktop', 1440, 900]
] as const;
const pages = [
  ['overview', '运行概览', '字幕源状态'],
  ['search', '字幕搜索', '媒体字幕库'],
  ['tasks', '任务记录', '下载记录'],
  ['settings', '服务设置', '字幕源管理与顺序']
] as const;

for (const [device, width, height] of layouts) {
  for (const theme of ['light', 'dark'] as const) {
    test(device + ' ' + theme + ' four pages', async ({ page, fixture }, info) => {
      const stage = process.env.ADAPTIVE_BASELINE === '1' ? 'baseline' : 'adaptive';
      await page.setViewportSize({ width, height });
      await page.emulateMedia({ colorScheme: theme });
      await page.addInitScript(value => localStorage.setItem('subtitlehub-theme', value), theme);
      await fixture();
      await page.goto('/');
      await expect(page.getByRole('heading', { name: '运行概览', exact: true })).toBeVisible();
      const out = '../.build/adaptive-ui/screenshots/' + stage + '/' + info.project.name;
      mkdirSync(out, { recursive: true });
      for (const [key, label, marker] of pages) {
        if (key !== 'overview') {
          const nav = page.getByRole('navigation', { name: /主要导航|移动端导航/ }).filter({ visible: true });
          await nav.getByRole('button', { name: label, exact: true }).click();
        }
        await expect(page.getByRole('heading', { name: label, level: 1 })).toBeVisible();
        await expect(page.getByRole('heading', { name: marker, exact: true }).first()).toBeVisible();
        await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
        await expect(page.getByText('v' + version, { exact: true }).filter({ visible: true }).first()).toBeVisible();
        await page.evaluate(async () => {
          window.scrollTo(0, 0);
          await document.fonts.ready;
          await Promise.all(Array.from(document.images, img => img.decode().catch(() => {})));
        });
        const path = out + '/' + device + '-' + theme + '-' + key + '.png';
        await page.screenshot({ path, animations: 'disabled', caret: 'hide', scale: 'css' });
        await info.attach(device + '-' + theme + '-' + key, { path, contentType: 'image/png' });
      }
    });
  }
}
