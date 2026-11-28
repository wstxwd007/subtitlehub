import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const css = readFileSync(new URL('../src/app.css', import.meta.url), 'utf8');
const app = readFileSync(new URL('../src/App.svelte', import.meta.url), 'utf8');

test('desktop workspace uses the available width instead of the legacy 1500px wrapper', () => {
  const content = css.match(/\.content\s*\{([^}]*)\}/)?.[1] || '';
  assert.match(content, /width:\s*100%/);
  assert.doesNotMatch(content, /min\(1500px,\s*100%\)|max-width:\s*1500px|margin:\s*0\s+auto/);
  assert.match(css, /main\s*\{[^}]*min-width:\s*0[^}]*margin-left:\s*var\(--sidebar-width\)/s);
});

test('desktop sidebar supports persistent collapse and a compact narrow viewport', () => {
  assert.match(app, /class:sidebar-collapsed=\{effectiveSidebarCollapsed\}/);
  assert.match(app, /aria-label=\{effectiveSidebarCollapsed \? '展开侧栏' : '折叠侧栏'\}/);
  assert.match(app, /safeLocalStorage\(typeof window !== 'undefined' \? window : null\)/);
  assert.match(app, /readSidebarPreference\(browserStorage\(\)\)/);
  assert.match(app, /writeSidebarPreference\(browserStorage\(\), sidebarCollapsed\)/);
  assert.doesNotMatch(app, /window\.localStorage|localStorage\.(?:getItem|setItem)/);
  assert.match(css, /\.app-shell\.sidebar-collapsed\s*\{[^}]*--sidebar-width:\s*72px/s);
  assert.match(css, /@media \(min-width:\s*761px\) and \(max-width:\s*1100px\)\s*\{[^}]*\.app-shell\s*\{[^}]*--sidebar-width:\s*72px/s);
  assert.match(css, /\.sidebar\.collapsed nav button:(?:hover|focus-visible)::after/);
});

test('mobile breakpoint hides the desktop sidebar and resets the workspace offset', () => {
  const mobile = css.slice(css.indexOf('@media (max-width: 760px)'));
  assert.match(mobile, /\.sidebar\s*\{[^}]*display:\s*none/s);
  assert.match(mobile, /main\s*\{[^}]*margin-left:\s*0/s);
  assert.match(mobile, /\.mobile-nav\s*\{[^}]*display:\s*grid[^}]*grid-template-columns:\s*repeat\(4,\s*1fr\)/s);
});

test('overview hero is a compact status strip on desktop and mobile', () => {
  const hero = css.match(/\.hero\s*\{([^}]*)\}/)?.[1] || '';
  assert.match(hero, /min-height:\s*96px/);
  assert.match(hero, /padding:\s*19px\s+28px/);
  assert.doesNotMatch(hero, /min-height:\s*178px/);
  assert.match(app, /aria-label="服务运行状态"/);
  assert.match(app, /运行时长/);
  assert.doesNotMatch(app, /按媒体目录管理，缺失字幕一目了然/);

  const mobile = css.slice(css.indexOf('@media (max-width: 760px)'));
  assert.match(mobile, /\.hero\s*\{[^}]*min-height:\s*0[^}]*flex-direction:\s*column/s);
  assert.match(mobile, /\.hero-kicker\s*\{[^}]*display:\s*none/s);
  assert.match(mobile, /\.hero::after\s*\{[^}]*display:\s*none/s);
});

test('mobile shell preserves safe-area navigation and accessible actions', () => {
  const mobile = css.slice(css.indexOf('@media (max-width: 760px)'));
  assert.match(mobile, /main\s*\{[^}]*padding-bottom:\s*calc\(72px \+ env\(safe-area-inset-bottom\)\)/s);
  assert.match(mobile, /\.mobile-nav\s*\{[^}]*padding-bottom:\s*env\(safe-area-inset-bottom\)/s);
  assert.match(mobile, /\.mobile-nav button small\s*\{[^}]*font-size:\s*10px/s);
  assert.match(app, /aria-label=\{scanning \? '扫描中' : '立即扫描'\}/);
  assert.match(app, /aria-current=\{section === item\.id \? 'page' : undefined\}/);
});

test('settings outer panels inherit the full-width workspace without a card max-width', () => {
  const settingsBlocks = [...css.matchAll(/\.settings-panel\s*\{([^}]*)\}/g)].map((match) => match[1]);
  assert.ok(settingsBlocks.length > 0);
  for (const block of settingsBlocks) {
    assert.doesNotMatch(block, /max-width\s*:|width\s*:\s*min\(/);
  }
  assert.match(css, /\.form-grid\s*\{[^}]*grid-template-columns:\s*repeat\(2,\s*minmax\(0,\s*1fr\)\)/s);
});

test('search evidence and result actions remain wrapped at the mobile breakpoint', () => {
  const mobile = css.slice(css.indexOf('@media (max-width: 760px)'));
  assert.match(css, /\.chips\s*\{[^}]*flex-wrap:\s*wrap/s);
  assert.match(app, /matchEvidenceChips\(result\)/);
  assert.match(mobile, /\.result-card\s*\{[^}]*grid-template-columns:\s*62px\s+minmax\(0,\s*1fr\)/s);
  assert.match(mobile, /\.result-card \.button\s*\{[^}]*grid-column:\s*1\s*\/\s*-1/s);
});

test('mobile movie actions span the card in a two-column grid', () => {
  const actionBlocks = [...css.matchAll(/\.media-item-actions\s*\{([^}]*)\}/g)];
  const mobileBlock = actionBlocks.at(-1)?.[1] || '';

  assert.match(mobileBlock, /grid-column:\s*1\s*\/\s*-1/);
  assert.match(mobileBlock, /grid-template-columns:\s*repeat\(2,\s*minmax\(0,\s*1fr\)\)/);
  assert.doesNotMatch(mobileBlock, /grid-column:\s*auto/);
  assert.match(css, /\.media-item-actions \.button,\s*\.media-item-actions \.text-button\s*\{[^}]*white-space:\s*nowrap/s);
});

test('series episode expansion uses native details instead of a detached state map', () => {
  assert.match(app, /<details class="series-details">/);
  assert.match(app, /<summary class="series-summary">/);
  assert.doesNotMatch(app, /expandedSeries|toggleSeries/);
  assert.match(css, /\.series-details\[open\] \.series-chevron/);
});

test('subtitle inventory is contextual and mobile navigation has four primary sections', () => {
  assert.match(css, /\.mobile-nav\s*\{[^}]*grid-template-columns:\s*repeat\(4,\s*1fr\)/s);
  assert.doesNotMatch(app, /id:\s*'subtitles',\s*label:\s*'字幕管理'/);
  assert.match(app, /管理已有字幕/);
  assert.match(app, /videoPaths=\{subtitleManagerPaths\}/);
});

test('task and download tables switch to cards at the mobile breakpoint', () => {
  const mobileStart = css.indexOf('@media (max-width: 760px)');
  assert.notEqual(mobileStart, -1);
  const mobile = css.slice(mobileStart);
  assert.match(mobile, /\.record-table\s*\{[^}]*display:\s*none/s);
  assert.match(mobile, /\.record-card-list\s*\{[^}]*display:\s*grid/s);
  assert.match(css, /\.record-card-heading\s*\{[^}]*grid-template-columns:\s*minmax\(0,\s*1fr\)\s+auto/s);
  assert.match(css, /\.record-details code\s*\{[^}]*white-space:\s*normal/s);
  assert.match(app, /class="record-card-list task-card-list"/);
  assert.match(app, /class="record-card-list download-card-list"/);
});

test('low-confidence controls stay compact and readable at the mobile breakpoint', () => {
  const mobileStart = css.indexOf('@media (max-width: 760px)');
  assert.notEqual(mobileStart, -1);
  const mobile = css.slice(mobileStart);
  assert.match(css, /\.low-confidence-toggle\s*\{[^}]*width:\s*100%/s);
  assert.match(css, /\.low-confidence-toggle:focus-visible/);
	assert.match(css, /\.low-confidence-toggle:focus-visible\s*\{[^}]*outline:\s*2px[^}]*18%[^}]*outline-offset:\s*1px/s);
  assert.match(mobile, /\.no-qualified-results,\s*\.low-confidence-toggle\s*\{[^}]*flex-direction:\s*column/s);
  assert.match(mobile, /\.low-confidence-toggle\s*\{[^}]*min-height:\s*72px/s);
  assert.match(app, /aria-expanded=\{lowConfidenceExpanded\}/);
  assert.match(app, /aria-controls="low-confidence-result-list"/);
});

test('provider diagnostics wrap without competing with the mobile status pill', () => {
  const narrow = css.slice(css.indexOf('@media (max-width: 430px)'));
  assert.match(css, /\.provider-name small\s*\{[^}]*overflow-wrap:\s*anywhere[^}]*white-space:\s*normal/s);
  assert.match(css, /\.health-pill,\s*\.status-label\s*\{[^}]*flex:\s*0 0 auto/s);
  assert.match(narrow, /\.provider-row\s*\{[^}]*align-items:\s*flex-start/s);
  assert.match(narrow, /\.provider-capabilities span\s*\{[^}]*overflow-wrap:\s*anywhere/s);
	assert.match(css, /\.provider-name \.provider-runtime-summary\s*\{[^}]*line-height:\s*1\.45/s);
	assert.match(app, /providerRuntimeSummary\(provider\)/);
});

test('grade cards keep neutral unknown and distinct mixed/conflict styles on narrow screens',()=>{
  assert.match(css,/\.release-level\.mixed\s*\{[^}]*var\(--amber\)/s);
  assert.match(css,/\.release-level\.conflict\s*\{[^}]*var\(--red\)/s);
  assert.match(css,/\.match-reason-groups\s*\{[^}]*overflow-wrap:\s*anywhere/s);
  assert.match(css,/\.result-content\s*\{[^}]*min-width:\s*0/s);
  assert.match(app,/最低自动下载等级/);
  assert.doesNotMatch(app,/bind:value=\{config\.settings\.minimum_score\}/);
});
