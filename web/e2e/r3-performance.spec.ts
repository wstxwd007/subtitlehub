import { mkdirSync, writeFileSync } from 'node:fs';
import { expect, test } from './fixture';

test.use({ reducedMotion: 'no-preference', viewport: { width: 1440, height: 900 } });

test('R3 review compares the same media and task workload on frozen builds', async ({ page, fixture }, info) => {
  const { calls } = await fixture({ showcase: true, paginationTasks: true, nativeClock: true });
  await page.goto('/');
  const nav = page.getByRole('navigation', { name: '主要导航' });
  const evidence = [];
  for (const title of ['字幕搜索', '任务记录']) {
    const lookupStart = calls.length;
    await nav.getByRole('button', { name: title, exact: true }).click();
    if (title === '字幕搜索') {
      await page.getByRole('button', { name: '全部媒体', exact: true }).click();
      await expect(page.locator('.media-poster img').first()).toBeVisible();
    } else {
      await expect(page.locator('#task-records .adaptive-record-row')).toHaveCount(20);
    }
    const result = await page.evaluate(async () => {
      const nav = document.getElementById('main-navigation')!;
      const toggle = document.querySelector<HTMLButtonElement>('.sidebar-toggle')!;
      const content = document.querySelector('.content')!;
      const supportsLongTasks = window.PerformanceObserver?.supportedEntryTypes.includes('longtask') ?? false;
      const longTasks: number[] = [];
      const listener = supportsLongTasks ? new PerformanceObserver(list => longTasks.push(...list.getEntries().map(item => item.duration))) : null;
      listener?.observe({ entryTypes: ['longtask'] });
      const frames: { ms: number; width: number }[][] = [];
      for (const target of [64, 208]) {
        const points = [{ ms: 0, width: nav.getBoundingClientRect().width }];
        const start = performance.now();
        toggle.click();
        do {
          await new Promise<void>(resolve => requestAnimationFrame(() => resolve()));
          const frame = { ms: performance.now() - start, width: nav.getBoundingClientRect().width };
          points.push(frame);
          if (frame.width === target) break;
        } while (points.at(-1)!.ms < 3000);
        if (points.at(-1)!.width !== target) throw new Error('Rail did not reach ' + target);
        frames.push(points);
      }
      longTasks.push(...(listener?.takeRecords().map(item => item.duration) ?? []));
      listener?.disconnect();
      return { frames, elements: content.querySelectorAll('*').length, longTasks: supportsLongTasks ? longTasks : null };
    });
    evidence.push({ title, requests: calls.slice(lookupStart).filter(call => call.startsWith('GET /api/')).length, ...result });
  }
  const out = '../.build/candidate-r3/performance';
  mkdirSync(out, { recursive: true });
  const mode = process.env.ADAPTIVE_R3_REFERENCE === '1' ? 'r2' : 'r3';
  writeFileSync(out + '/' + mode + '-' + info.project.name + '.json', JSON.stringify(evidence, null, 2) + '\n');
});
