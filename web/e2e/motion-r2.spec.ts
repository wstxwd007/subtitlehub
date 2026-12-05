import type { Page } from '@playwright/test';
import { mkdirSync, writeFileSync } from 'node:fs';
import { expect, test } from './fixture';
import { openViewPreferences } from './shell-controls';

const r3Evidence = process.env.ADAPTIVE_R3_BUILD === '1';
test.use({
  reducedMotion: 'no-preference',
  viewport: { width: 1440, height: 900 },
  video: r3Evidence || process.env.ADAPTIVE_R2_BUILD === '1' ? { mode: 'on', size: { width: 1440, height: 900 } } : 'off'
});

test.beforeEach(async ({ page, fixture }) => {
  // Use the browser's rendering frames and timeline for CSS transition evidence.
  await fixture({ nativeClock: true, showcase: true, paginationTasks: true });
  await page.goto('/');
  await expect(page.locator('.sidebar-toggle')).toHaveAttribute('aria-expanded', 'true');
  await expect(page.getByRole('navigation', { name: '主要导航' })).toBeVisible();
});

function exerciseRail(page: Page, mode: 'natural' | 'reverse' | 'rapid', scale = 1) {
  return page.evaluate(async ({ mode, scale }) => {
    const button = document.querySelector<HTMLButtonElement>('.sidebar-toggle')!;
    const shell = document.querySelector<HTMLElement>('.app-shell')!;
    const nav = document.querySelector<HTMLElement>('#main-navigation')!;
    const main = document.querySelector<HTMLElement>('.workspace')!;
    const icon = nav.querySelector<HTMLElement>('.nav-icon')!;
    const logo = document.querySelector<HTMLElement>('.app-brand .brand-mark')!;
    const controls = document.querySelector<HTMLElement>('.workspace-controls')!;
    const label = nav.querySelector<HTMLElement>('.nav-label')!;
    const sidebar = document.querySelector<HTMLElement>('.app-sidebar')!;
    const inspected = [sidebar, nav, logo.parentElement!, document.querySelector('.sidebar-footer')!, button];
    const small = 64 * scale;
    const large = 208 * scale;
    const read = (ms = 0) => {
      const toggle = button.getBoundingClientRect();
      const hit = document.elementFromPoint(toggle.x + toggle.width / 2, toggle.y + toggle.height / 2);
      return {
        ms,
        rail: nav.getBoundingClientRect().width,
        workspaceLeft: main.getBoundingClientRect().left,
        iconLeft: icon.getBoundingClientRect().left,
        logoLeft: logo.getBoundingClientRect().left,
        controlsRight: controls.getBoundingClientRect().right,
        toggleTop: toggle.top,
        toggleInset: toggle.left - sidebar.getBoundingClientRect().right,
        toggleHit: button.contains(hit),
        horizontalOverflow: inspected.map(element => element.scrollWidth - element.clientWidth),
        labelOpacity: Number(getComputedStyle(label).opacity),
        expanded: button.getAttribute('aria-expanded') === 'true'
      };
    };

    async function click() {
      button.click();
      await Promise.resolve();
      return read();
    }

    const nextFrame = () => new Promise<void>(resolve => requestAnimationFrame(() => resolve()));

    async function sample(target: number, data: ReturnType<typeof read>[]) {
      const start = performance.now();
      while (performance.now() - start < 3000) {
        await nextFrame();
        const frame = read(performance.now() - start);
        data.push(frame);
        if (frame.rail === target && frame.labelOpacity === (target === large ? 1 : 0)) return data;
      }
      throw new Error('Rail did not settle: ' + JSON.stringify({ target, last: data.slice(-3) }));
    }

    function cssTransition(element: Element, property: string) {
      const transition = element.getAnimations().find(animation =>
        animation instanceof CSSTransition && animation.transitionProperty === property);
      const duration = transition?.effect?.getComputedTiming().activeDuration;
      if (!transition || !duration) throw new Error('Expected an active CSS transition for ' + property);
      return { transition, duration };
    }

    function sampleTransition() {
      const { duration } = cssTransition(shell, 'grid-template-columns');
      // Seek the shared rail/workspace grid and the label on the same timeline.
      const animations = [...shell.getAnimations(), ...label.getAnimations()];
      for (const animation of animations) animation.pause();
      const frames = [0.1, 0.25, 0.4].map(fraction => {
        const elapsed = duration * fraction;
        for (const animation of animations) animation.currentTime = elapsed;
        return read(elapsed);
      });
      return { frames, animations };
    }

    if (mode === 'natural') {
      async function record(target: number) {
        await Promise.all([...shell.getAnimations(), ...label.getAnimations()].map(animation => animation.finished));
        // Establish the initial painted state, then send the click on a new frame.
        await nextFrame();
        await nextFrame();
        const before = read();
        await click();
        const width = cssTransition(shell, 'grid-template-columns');
        const opacity = cssTransition(label, 'opacity');
        if (width.duration !== 260 || opacity.duration !== 150) {
          throw new Error('Unexpected natural transition duration');
        }
        const frames = await sample(target, [before]);
        await Promise.all([width.transition.finished, opacity.transition.finished]);
        return frames;
      }
      return [await record(small), await record(large)];
    }

    if (mode === 'reverse') {
      await click();
      const outgoing = sampleTransition();
      await click();
      const returning = sampleTransition();
      for (const animation of returning.animations) animation.play();
      return [outgoing.frames, returning.frames, await sample(large, [])];
    }

    const clicks = [await click(), await click(), await click()];
    return [await sample(small, clicks)];
  }, { mode, scale });
}

type RailFrame = Awaited<ReturnType<typeof exerciseRail>>[number][number];

function expectLayout(frames: RailFrame[], scale = 1) {
  for (const frame of frames) {
    expect(frame.rail).toBeGreaterThanOrEqual(64 * scale);
    expect(frame.rail).toBeLessThanOrEqual(208 * scale);
    expect(frame.labelOpacity).toBeGreaterThanOrEqual(0);
    expect(frame.labelOpacity).toBeLessThanOrEqual(1);
    expect(frame.toggleHit).toBe(true);
    expect(frame.horizontalOverflow, `sidebar, navigation, brand, footer and toggle at ${frame.rail}px`).toEqual([0, 0, 0, 0, 0]);
  }
  expect(Math.max(...frames.map(frame => Math.abs(frame.rail - frame.workspaceLeft)))).toBeLessThan(2);
  expect(Math.max(...frames.map(frame => Math.abs(frame.iconLeft - frames[0].iconLeft)))).toBeLessThan(1);
  expect(Math.max(...frames.map(frame => Math.abs(frame.logoLeft - frames[0].logoLeft)))).toBeLessThan(1);
  expect(Math.max(...frames.map(frame => Math.abs(frame.controlsRight - frames[0].controlsRight)))).toBeLessThan(1);
  expect(Math.max(...frames.map(frame => Math.abs(frame.toggleTop - frames[0].toggleTop)))).toBeLessThan(1);
  expect(Math.max(...frames.map(frame => Math.abs(frame.toggleInset - frames[0].toggleInset)))).toBeLessThan(1);
}

function expectSettled(frame: RailFrame, expanded: boolean, scale = 1) {
  expect(frame.rail).toBe((expanded ? 208 : 64) * scale);
  expect(frame.labelOpacity).toBe(expanded ? 1 : 0);
  expect(frame.expanded).toBe(expanded);
}

test('R2 rail naturally collapses and expands in sync with the workspace', async ({ page }, info) => {
  const [collapse, expand] = await exerciseRail(page, 'natural');
  if (r3Evidence) {
    const workloads = [];
    const nav = page.getByRole('navigation', { name: '主要导航' });
    for (const title of ['字幕搜索', '任务记录']) {
      await nav.getByRole('button', { name: title, exact: true }).click();
      if (title === '字幕搜索') {
        await page.getByRole('button', { name: '全部媒体', exact: true }).click();
        await expect(page.locator('.media-poster img').first()).toBeVisible();
      } else {
        await expect(page.locator('#task-records .adaptive-record-row')).toHaveCount(20);
      }
      const count = await page.locator('.content').evaluate(el => el.querySelectorAll('*').length);
      const series = await exerciseRail(page, 'natural');
      series.forEach(expectLayout);
      workloads.push({ title, elements: count, frames: series });
    }
    const out = '../.build/candidate-r3/motion';
    mkdirSync(out, { recursive: true });
    writeFileSync(out + '/' + info.project.name + '-rail-frames.json', JSON.stringify({ collapse, expand, workloads }, null, 2) + '\n');
  } else if (process.env.ADAPTIVE_R2_BUILD === '1') {
    const out = '../.build/candidate-r2/motion';
    mkdirSync(out, { recursive: true });
    writeFileSync(out + '/' + info.project.name + '-rail-frames.json', JSON.stringify({ collapse, expand }, null, 2) + '\n');
  }
  expectSettled(collapse[0], true);
  expectSettled(collapse.at(-1)!, false);
  expectSettled(expand[0], false);
  expectSettled(expand.at(-1)!, true);
  // Check every native frame. Interior checkpoints and their order are tested at fixed times separately.
  expectLayout(collapse);
  expectLayout(expand);
});

test('R2 rail reverses a CSS transition from an intermediate width', async ({ page }) => {
  const [outgoing, returning, settled] = await exerciseRail(page, 'reverse');
  const before = outgoing.at(-1)!;
  const duringReturn = returning.at(-1)!;
  expect(before.expanded).toBe(false);
  expect(duringReturn.expanded).toBe(true);
  expect(duringReturn.rail).toBeGreaterThan(before.rail + .5);
  for (const frames of [outgoing, returning]) {
    expect(frames.filter(frame => frame.rail > 66 && frame.rail < 206)).toHaveLength(3);
  }
  expect(outgoing[0].rail).toBeGreaterThan(outgoing[1].rail);
  expect(outgoing[1].rail).toBeGreaterThan(outgoing[2].rail);
  expect(returning[0].rail).toBeLessThan(returning[1].rail);
  expect(returning[1].rail).toBeLessThan(returning[2].rail);
  const frames = [...outgoing, ...returning, ...settled];
  expect(frames.some(frame => frame.labelOpacity > 0 && frame.labelOpacity < 1)).toBe(true);
  expectSettled(settled.at(-1)!, true);
  expectLayout(frames);
});

test('R2 rapid sidebar clicks settle, including with reduced motion', async ({ page }) => {
  const [frames] = await exerciseRail(page, 'rapid');
  expect(frames.slice(0, 3).map(frame => frame.expanded)).toEqual([false, true, false]);
  expectSettled(frames.at(-1)!, false);
  expectLayout(frames);

  const toggle = page.locator('.sidebar-toggle');
  const rail = page.locator('#main-navigation');
  const shell = page.locator('.app-shell');
  await page.setViewportSize({ width: 834, height: 1194 });
  await expect(toggle).toHaveAttribute('aria-expanded', 'false');
  await expect(shell).toHaveCSS('transition-duration', '0s');
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await toggle.click();
  await expect(toggle).toHaveAttribute('aria-expanded', 'true');
  await expect(rail).toHaveCSS('width', '208px');
  await expect(shell).toHaveCSS('transition-duration', '0s');
  await expect(page.locator('.workspace')).toHaveJSProperty('offsetLeft', 208);
  await expect(rail.locator('.nav-label').first()).toHaveCSS('opacity', '1');
});

test('R3 sidebar overflow and edge anchor hold during a reversal at 150% in a tall viewport', async ({ page }) => {
  await page.setViewportSize({ width: 1080, height: 2100 });
  const preferences = await openViewPreferences(page);
  await preferences.getByLabel('应用内缩放').selectOption('150');
  await preferences.getByLabel('显示密度').selectOption('comfortable');
  await page.keyboard.press('Escape');
  await expect(page.locator('#main-navigation')).toHaveCSS('width', '312px');
  const [outgoing, returning, settled] = await exerciseRail(page, 'reverse', 1.5);
  for (const frames of [outgoing, returning]) {
    expect(frames.filter(frame => frame.rail > 96 && frame.rail < 312)).toHaveLength(3);
  }
  expect(outgoing[2].rail).toBeLessThan(outgoing[0].rail);
  expect(returning[2].rail).toBeGreaterThan(returning[0].rail);
  expectSettled(settled.at(-1)!, true, 1.5);
  expectLayout([...outgoing, ...returning, ...settled], 1.5);
});
