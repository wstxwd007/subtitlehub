import assert from 'node:assert/strict';
import test from 'node:test';

import {
  readStorageValue,
  readSidebarPreference,
  safeLocalStorage,
  SIDEBAR_STORAGE_KEY,
  writeSidebarPreference,
  writeStorageValue
} from '../src/sidebar-state.ts';

test('localStorage getter access is protected before any read or write', () => {
  const available = { localStorage: { getItem: () => null, setItem() {} } };
  assert.equal(safeLocalStorage(available), available.localStorage);
  assert.equal(safeLocalStorage(null), null);

  const blocked = Object.defineProperty({}, 'localStorage', {
    get() { throw new Error('security error'); }
  });
  assert.doesNotThrow(() => safeLocalStorage(blocked as typeof available));
  assert.equal(safeLocalStorage(blocked as typeof available), null);
});

test('sidebar preference reads only the explicit collapsed value', () => {
  assert.equal(readSidebarPreference({ getItem: () => 'true', setItem() {} }), true);
  assert.equal(readSidebarPreference({ getItem: () => 'false', setItem() {} }), false);
  assert.equal(readSidebarPreference({ getItem: () => 'invalid', setItem() {} }), false);
  assert.equal(readSidebarPreference(null), false);
});

test('sidebar preference safely tolerates unavailable browser storage', () => {
  assert.equal(readSidebarPreference({ getItem() { throw new Error('blocked'); }, setItem() {} }), false);
  assert.doesNotThrow(() => writeSidebarPreference({
    getItem: () => null,
    setItem() { throw new Error('blocked'); }
  }, true));
});

test('generic storage helpers protect theme reads and writes', () => {
  const blocked = {
    getItem() { throw new Error('blocked'); },
    setItem() { throw new Error('blocked'); }
  };
  assert.equal(readStorageValue(blocked, 'subtitlehub-theme'), null);
  assert.doesNotThrow(() => writeStorageValue(blocked, 'subtitlehub-theme', 'dark'));
});

test('sidebar preference writes the stable storage key and boolean value', () => {
  const writes: Array<[string, string]> = [];
  writeSidebarPreference({
    getItem: () => null,
    setItem(key, value) { writes.push([key, value]); }
  }, true);
  assert.deepEqual(writes, [[SIDEBAR_STORAGE_KEY, 'true']]);
});
