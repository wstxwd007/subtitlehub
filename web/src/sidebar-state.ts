export const SIDEBAR_STORAGE_KEY = 'subtitlehub-sidebar-collapsed';
export const SIDEBAR_EXPANSION = '(width >= 720px)';
export const SIDEBAR_AUTO_EXPANSION = '(width >= 840px)';
export type SidebarPreference = 'auto' | 'expanded' | 'collapsed';

type SidebarStorage = {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
};

type StorageHost = {
  readonly localStorage: SidebarStorage;
};

export function safeLocalStorage(host: StorageHost | null | undefined): SidebarStorage | null {
  if (!host) return null;
  try {
    return host.localStorage;
  } catch {
    return null;
  }
}

export function readStorageValue(storage: SidebarStorage | null | undefined, key: string): string | null {
  if (!storage) return null;
  try {
    return storage.getItem(key);
  } catch {
    return null;
  }
}

export function writeStorageValue(storage: SidebarStorage | null | undefined, key: string, value: string): void {
  if (!storage) return;
  try {
    storage.setItem(key, value);
  } catch {
    // Storage can be unavailable in private or restricted browser contexts.
  }
}

export function readSidebarPreference(storage: SidebarStorage | null | undefined): SidebarPreference {
  const value = readStorageValue(storage, SIDEBAR_STORAGE_KEY);
  if (value === 'true') return 'collapsed';
  if (value === 'false') return 'expanded';
  return 'auto';
}

export function writeSidebarPreference(storage: SidebarStorage | null | undefined, preference: SidebarPreference): void {
  const value = preference === 'auto' ? 'auto' : String(preference === 'collapsed');
  writeStorageValue(storage, SIDEBAR_STORAGE_KEY, value);
}

export function sidebarIsExpanded(preference: SidebarPreference, canExpand: boolean, autoExpand: boolean): boolean {
  return canExpand && (preference === 'expanded' || (preference === 'auto' && autoExpand));
}
