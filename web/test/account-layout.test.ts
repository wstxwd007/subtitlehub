import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const css = readFileSync(new URL('../src/app.css', import.meta.url), 'utf8');
const app = readFileSync(new URL('../src/App.svelte', import.meta.url), 'utf8');

test('account actions are in settings even while service config is unavailable', () => {
  const header = app.match(/<header class="topbar">[\s\S]*?<\/header>/)?.[0] || '';
  assert.doesNotMatch(header, /changeAdminPassword|logoutAdmin/);
  assert.match(header, /toggleTheme/);
  assert.doesNotMatch(header, /startScan|scanButton|scan-action/);
  const settings = app.slice(app.indexOf("{:else if section === 'settings'}"));
  const account = settings.match(/<section class="panel settings-panel account-security-panel"[\s\S]*?<\/section>/)?.[0] || '';
  assert.match(account, /账户与安全/);
  assert.match(account, /on:click=\{changeAdminPassword\}/);
  assert.match(account, /on:click=\{logoutAdmin\}/);
  assert.ok(settings.indexOf('account-security-panel') < settings.indexOf('{#if configLoading && !config}'));
});

test('mobile context actions keep scan text visible and controls centered', () => {
  const mobile = css.slice(css.indexOf('@media (max-width: 760px)'));
  assert.doesNotMatch(mobile, /\.top-actions \.button\s*\{[^}]*font-size:\s*0/);
  assert.match(css, /\.top-actions \.icon-button\s*\{[^}]*place-items:\s*center/);
  assert.match(css, /\.scan-action-icon\s*\{[^}]*width:\s*16px[^}]*height:\s*16px/);
  assert.match(mobile, /\.scan-action\s*\{[^}]*min-height:\s*44px[^}]*font-size:\s*13px/);
  assert.match(css, /\.topbar-title\s*\{[^}]*flex-wrap:\s*wrap/);
  assert.match(mobile, /\.account-security-actions \.button\s*\{[^}]*min-height:\s*44px/);
});

test('scan is available in overview and library only, preserving the same handler', () => {
  const scan = app.match(/\{#snippet scanButton\(prominent: boolean\)\}[\s\S]*?\{\/snippet\}/)?.[0] || '';
  assert.match(scan, /disabled=\{scanning\} on:click=\{startScan\}/);
  assert.match(app, /class="hero-actions">\{@render scanButton\(false\)\}/);
  assert.match(app, /aria-label="媒体索引与字幕扫描">[\s\S]*?\{@render scanButton\(true\)\}/);
  assert.equal((app.match(/\{@render scanButton\(/g) || []).length, 2);
  assert.match(app, /startMediaRefresh\(false\)/);
  assert.match(app, /startMediaRefresh\(true\)/);
});

test('version is shortened visually while full version and mismatch warning remain available', () => {
  assert.match(app, /class="topbar-version" title=\{versionLabel\}>\{shortVersion\}/);
  assert.match(app, /shortVersion = .*replace\(/);
  assert.match(app, /class="version-mismatch" role="alert"/);
  assert.match(app, /overview\.version !== frontendVersion/);
  assert.equal('0.2.25-candidate.418b7f246666f8087cf02708413a9041a16851a1'.replace(/\.[0-9a-f]{40}$/i,''), '0.2.25-candidate');
});

test('tablet viewport has labeled compact navigation and independent layout rules', () => {
  assert.equal((app.match(/matchMedia\('\(min-width: 761px\) and \(max-width: 1280px\)'\)/g) || []).length, 2);
  const tablet = css.slice(css.indexOf('@media (min-width: 761px) and (max-width: 1280px)'), css.indexOf('@media (max-width: 1100px)'));
  assert.match(tablet, /\.sidebar\.collapsed \.nav-label\s*\{[^}]*display:\s*block/);
  assert.match(tablet, /\.metric-grid, \.media-summary\s*\{[^}]*repeat\(2, minmax\(0, 1fr\)\)/);
  assert.match(tablet, /\.media-toolbar\s*\{[^}]*grid-template-columns:\s*minmax\(0, 1fr\)/);
  assert.match(tablet, /\.record-card-list\s*\{[^}]*display:\s*grid/);
  assert.match(tablet, /\.provider-order-columns\s*\{[^}]*minmax\(0,1fr\)/);
});

test('page title and actions are contextual, account controls remain independent', () => {
  assert.equal((app.match(/class="page-intro workspace-intro"/g) || []).length, 5);
  const tasks = app.slice(app.indexOf("{:else if section === 'tasks'}"), app.indexOf("{:else if section === 'settings'}"));
  assert.match(tasks, /on:click=\{refreshRecords\}/);
  assert.doesNotMatch(tasks, /\{@render scanButton/);
  const settings = app.slice(app.indexOf("{:else if section === 'settings'}"));
  assert.match(settings, /on:click=\{saveConfig\}/);
  assert.match(settings, /on:click=\{testProviders\}/);
  assert.match(settings, /<PasswordChange /);
  assert.doesNotMatch(settings, /\{@render scanButton/);
});
