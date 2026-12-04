import { mkdirSync, writeFileSync } from 'node:fs';
import { expect, test } from './fixture';

test.use({
  reducedMotion: 'no-preference',
  viewport: { width: 1440, height: 900 },
  video: process.env.ADAPTIVE_R2_BUILD === '1' ? { mode: 'on', size: { width: 1440, height: 900 } } : 'off'
});

test('R2 rail moves continuously with workspace and reverses during rapid clicks', async ({ page, fixture }, info) => {
  await fixture();
  await page.goto('/');
  const toggle = page.locator('.sidebar-toggle');
  await expect(toggle).toHaveAttribute('aria-expanded', 'true');
  const frames = await page.evaluate(async () => {
    const button = document.querySelector<HTMLButtonElement>('.sidebar-toggle')!;
    const nav = document.querySelector<HTMLElement>('#main-navigation')!;
    const main = document.querySelector<HTMLElement>('.workspace')!;
    const icon = nav.querySelector<HTMLElement>('.nav-icon')!;
    const label = nav.querySelector<HTMLElement>('.nav-label')!;
    const read = (ms: number) => ({
      ms,
      rail: nav.getBoundingClientRect().width,
      workspaceLeft: main.getBoundingClientRect().left,
      iconLeft: icon.getBoundingClientRect().left,
      labelOpacity: Number(getComputedStyle(label).opacity)
    });
    async function record(target: number, reverse = false) {
      await Promise.all(nav.getAnimations().map(animation => animation.finished.catch(() => {})));
      const start = performance.now();
      const data = [read(0)];
      let phase = 0;
      let reversalWidth = 0;
      button.click();
      while (performance.now() - start < 3000) {
        await new Promise<void>(resolve => requestAnimationFrame(() => resolve()));
        const frame = read(performance.now() - start);
        data.push(frame);
        if (reverse && phase === 0 && frame.rail < 206 && frame.rail > 66) {
          reversalWidth = frame.rail;
          phase = 1;
          button.click();
        } else if (reverse && phase === 1 && frame.rail > reversalWidth + .5 && frame.rail < 207.5) {
          phase = 2;
          button.click();
        }
        if ((!reverse || phase === 2) && frame.rail === target && frame.labelOpacity === (target === 208 ? 1 : 0)) {
          return data;
        }
      }
      throw new Error('Rail did not settle after the requested movement: ' + JSON.stringify({ target, phase, first: data.slice(0, 14), last: data.slice(-3) }));
    }
    return { collapse: await record(64), expand: await record(208), reverse: await record(64, true) };
  });
  if (process.env.ADAPTIVE_R2_BUILD === '1') {
    const out = '../.build/candidate-r2/motion';
    mkdirSync(out, { recursive: true });
    writeFileSync(out + '/' + info.project.name + '-rail-frames.json', JSON.stringify(frames, null, 2) + '\n');
  }
  expect(frames.collapse[0].rail).toBe(208);
  expect(frames.collapse.at(-1)!.rail).toBe(64);
  expect(frames.expand.at(-1)!.rail).toBe(208);
  expect(frames.reverse.at(-1)!.rail).toBe(64);
  for (const data of Object.values(frames)) {
    expect(data.filter(frame => frame.rail > 66 && frame.rail < 206).length).toBeGreaterThanOrEqual(3);
    expect(data.some(frame => frame.labelOpacity > 0 && frame.labelOpacity < 1)).toBe(true);
    expect(Math.max(...data.map(frame => Math.abs(frame.rail - frame.workspaceLeft)))).toBeLessThan(2);
    expect(Math.max(...data.map(frame => Math.abs(frame.iconLeft - data[0].iconLeft)))).toBeLessThan(1);
  }
  expect(frames.reverse.some((frame, index, data) => index && frame.rail > data[index - 1].rail + .5)).toBe(true);
  await expect(toggle).toHaveAttribute('aria-expanded', 'false');
  await page.setViewportSize({ width: 834, height: 1194 });
  await expect(toggle).toHaveAttribute('aria-expanded', 'false');
  await expect(page.locator('#main-navigation')).toHaveCSS('transition-duration', '0s');
});
