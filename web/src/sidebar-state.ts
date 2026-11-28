export const SIDEBAR_STORAGE_KEY = 'subtitlehub-sidebar-collapsed';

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

export function readSidebarPreference(storage: SidebarStorage | null | undefined): boolean {
  return readStorageValue(storage, SIDEBAR_STORAGE_KEY) === 'true';
}

export function writeSidebarPreference(storage: SidebarStorage | null | undefined, collapsed: boolean): void {
  writeStorageValue(storage, SIDEBAR_STORAGE_KEY, String(collapsed));
}
