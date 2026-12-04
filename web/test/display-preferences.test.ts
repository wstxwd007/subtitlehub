import assert from 'node:assert/strict';
import test from 'node:test';
import { DEFAULT_VIEW, readViewPreferences, VIEW_PREFERENCES_KEY, writeViewPreferences } from '../src/display-preferences.ts';

function storage(init: Record<string, string> = {}) {
  const entries = new Map(Object.entries(init));
  return { getItem: (key: string) => entries.get(key) ?? null, setItem: (key: string, value: string) => entries.set(key, value) };
}

test('view preferences migrate old values without relying on storage availability', () => {
  assert.deepEqual(readViewPreferences(null), DEFAULT_VIEW);
  const previous = storage({ 'subtitlehub-theme': 'dark', 'subtitlehub-sidebar-collapsed': 'true' });
  assert.deepEqual(readViewPreferences(previous), { ...DEFAULT_VIEW, theme: 'dark', sidebar: 'collapsed' });
  previous.setItem(VIEW_PREFERENCES_KEY, 'not json');
  assert.equal(readViewPreferences(previous).theme, 'dark');
  previous.setItem(VIEW_PREFERENCES_KEY, '{"version":2,"zoom":150}');
  assert.equal(readViewPreferences(previous).zoom, 100);
});

test('invalid values fall back individually and reset updates both backed-up fields', () => {
  const previous = storage({ [VIEW_PREFERENCES_KEY]: '{"version":1,"theme":"bad","zoom":999,"density":"compact","sidebar":"bad"}' });
  assert.deepEqual(readViewPreferences(previous), { ...DEFAULT_VIEW, density: 'compact' });
  writeViewPreferences(previous, { theme: 'dark', zoom: 150, density: 'comfortable', sidebar: 'expanded' });
  assert.equal(previous.getItem('subtitlehub-sidebar-collapsed'), 'false');
  writeViewPreferences(previous, DEFAULT_VIEW);
  assert.deepEqual(readViewPreferences(previous), DEFAULT_VIEW);
  assert.equal(previous.getItem('subtitlehub-theme'), 'system');
});
