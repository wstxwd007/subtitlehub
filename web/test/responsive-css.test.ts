import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const css = readFileSync(new URL('../src/app.css', import.meta.url), 'utf8');
const app = readFileSync(new URL('../src/App.svelte', import.meta.url), 'utf8');

// Shell, viewport, account and record behavior is exercised in e2e/adaptive.spec.ts.
test('series episode expansion uses native details instead of a detached state map', () => {
  assert.match(app, /<details class="series-details">/);
  assert.match(app, /<summary class="series-summary">/);
  assert.doesNotMatch(app, /expandedSeries|toggleSeries/);
  assert.match(css, /\.series-details\[open\] \.series-chevron/);
});

test('grade cards keep neutral unknown and distinct mixed/conflict styles on narrow screens',()=>{
  assert.match(css,/\.release-level\.mixed\s*\{[^}]*var\(--amber\)/s);
  assert.match(css,/\.release-level\.conflict\s*\{[^}]*var\(--red\)/s);
  assert.match(css,/\.match-reason-groups\s*\{[^}]*overflow-wrap:\s*anywhere/s);
  assert.match(css,/\.result-content\s*\{[^}]*min-width:\s*0/s);
  assert.match(app,/最低自动下载等级/);
  assert.doesNotMatch(app,/bind:value=\{config\.settings\.minimum_score\}/);
});
