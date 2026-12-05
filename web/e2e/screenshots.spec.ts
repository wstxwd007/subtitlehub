import { existsSync, mkdirSync } from 'node:fs';
import { expect, showcaseCount, showcaseTitle, test, version } from './fixture';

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

const baseline = process.env.ADAPTIVE_BASELINE === '1';
const reference = process.env.ADAPTIVE_R1_REFERENCE === '1';
const r2 = process.env.ADAPTIVE_R2_BUILD === '1';
const r3 = process.env.ADAPTIVE_R3_BUILD === '1';
const compare = process.env.ADAPTIVE_VISUAL_COMPARE === '1';
const imageOptions = { animations: 'disabled', caret: 'hide', scale: 'css' } as const;
if (compare && (baseline || reference)) throw new Error('Compare requires the current application');

for (const [device, width, height] of layouts) {
  test.describe(device, () => {
    test.use({ hasTouch: device !== 'desktop' });
    for (const theme of ['light', 'dark'] as const) {
      test(device + ' ' + theme + ' four pages', async ({ page, fixture }, info) => {
        const stage = reference ? 'before' : 'adaptive';
        await page.setViewportSize({ width, height });
        await page.emulateMedia({ colorScheme: theme });
        await page.addInitScript(value => localStorage.setItem('subtitlehub-theme', value), theme);
        await fixture({ showcase: !baseline });
        await page.goto('/');
        await expect(page.getByRole('heading', { name: '运行概览', exact: true })).toBeVisible();
        const evidence = r3 ? '../.build/candidate-r3' : r2 ? '../.build/candidate-r2' : '../.build/candidate-r1';
        const root = baseline ? '../.build/adaptive-ui/screenshots/baseline' : evidence + '/screenshots/' + stage;
        const out = root + '/' + info.project.name;
        mkdirSync(out, { recursive: true });
        for (const [key, label, marker] of pages) {
          if (key !== 'overview') {
            const nav = page.getByRole('navigation', { name: /主要导航|移动端导航/ }).filter({ visible: true });
            await nav.getByRole('button', { name: label, exact: true }).click();
          }
          await expect(page.getByRole('heading', { name: label, level: 1 })).toBeVisible();
          await expect(page.getByRole('heading', { name: marker, exact: true }).first()).toBeVisible();
          await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
          if (r3) {
            if (device === 'phone') {
              await page.getByRole('button', { name: '管理员账户', exact: true }).click();
              await page.getByRole('button', { name: '关于 SubtitleHub' }).click();
            } else {
              await page.getByRole('button', { name: /^版本详情/ }).click();
            }
            await expect(page.getByRole('dialog', { name: '关于 SubtitleHub' }).locator('.about-details dd')).toHaveText('v' + version.replace(/\.[0-9a-f]{40}$/i, ''));
            await page.keyboard.press('Escape');
          } else {
            await expect(page.getByText('v' + version, { exact: true }).filter({ visible: true }).first()).toBeVisible();
          }
          if (!baseline && key === 'search') {
            await expect(page.locator('[aria-label="媒体库统计"]')).toContainText(String(showcaseCount));
            await expect(page.locator('.media-folder-card')).toHaveCount(4);
          }
          if (!baseline && key === 'tasks') await expect(page.locator('#task-records .count-badge')).toHaveText('500 条记录');
          await capture(key);
          if (!baseline && key === 'search') {
            await page.getByRole('button', { name: '全部媒体', exact: true }).click();
            await page.getByRole('button', { name: /^全部 \d/ }).click();
            const filter = page.getByRole('textbox', { name: '筛选视频或字幕文件' });
            await filter.fill(showcaseTitle);
            await filter.blur();
            await expect(page.getByRole('heading', { name: showcaseTitle, exact: true })).toBeVisible();
            await capture('search-poster');
          }
        }

        async function capture(key: string) {
          await page.evaluate(async () => {
            document.getElementById('main-content')?.scrollTo(0, 0);
            window.scrollTo(0, 0);
            await document.fonts.ready;
            const visibleImages = Array.from(document.images).filter(img => {
              const rect = img.getBoundingClientRect();
              return rect.bottom > 0 && rect.top < innerHeight;
            });
            await Promise.all(visibleImages.map(img => img.decode().catch(() => {})));
          });
          const file = device + '-' + theme + '-' + key + '.png';
          const path = out + '/' + file;
          const image = await page.screenshot({ path, ...imageOptions });
          await info.attach(file, { path, contentType: 'image/png' });
          if (compare) {
            // Also fail on browsers where on-demand snapshot creation would mask missing reviews.
            if (!existsSync(info.snapshotPath(file, { kind: 'snapshot' }))) throw new Error('Missing approved visual baseline: ' + file);
            expect(image).toMatchSnapshot(file, { maxDiffPixels: 0, threshold: 0 });
          }
        }
      });
    }
  });
}
