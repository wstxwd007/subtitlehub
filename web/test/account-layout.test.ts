import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const css = readFileSync(new URL('../src/app.css', import.meta.url), 'utf8');
const app = readFileSync(new URL('../src/App.svelte', import.meta.url), 'utf8');

test('account actions are in settings even while service config is unavailable', () => {
  const header = app.match(/<header class="topbar">[\s\S]*?<\/header>/)?.[0] || '';
  assert.doesNotMatch(header, /changeAdminPassword|logoutAdmin/);
  assert.match(header, /toggleTheme/);
  assert.match(header, /class="button secondary scan-action"[^>]*on:click=\{startScan\}/);
  const settings = app.slice(app.indexOf("{:else if section === 'settings'}"));
  const account = settings.match(/<section class="panel settings-panel account-security-panel"[\s\S]*?<\/section>/)?.[0] || '';
  assert.match(account, /账户与安全/);
  assert.match(account, /on:click=\{changeAdminPassword\}/);
  assert.match(account, /on:click=\{logoutAdmin\}/);
  assert.ok(settings.indexOf('account-security-panel') < settings.indexOf('{#if configLoading && !config}'));
});

test('mobile header keeps scan text visible and both controls centered', () => {
  const mobile = css.slice(css.indexOf('@media (max-width: 760px)'));
  assert.doesNotMatch(mobile, /\.top-actions \.button\s*\{[^}]*font-size:\s*0/);
  assert.match(css, /\.top-actions \.icon-button\s*\{[^}]*place-items:\s*center/);
  assert.match(css, /\.scan-action-icon\s*\{[^}]*width:\s*16px[^}]*height:\s*16px/);
  assert.match(mobile, /\.top-actions \.scan-action\s*\{[^}]*min-height:\s*44px[^}]*font-size:\s*12px/);
  assert.match(mobile, /\.topbar-heading\s*\{[^}]*flex-direction:\s*column/);
  assert.match(mobile, /\.account-security-actions \.button\s*\{[^}]*min-height:\s*44px/);
});
