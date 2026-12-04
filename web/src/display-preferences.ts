import { readSidebarPreference, readStorageValue, writeSidebarPreference, writeStorageValue, type SidebarPreference } from './sidebar-state.ts';

export type Theme = 'system' | 'light' | 'dark';
export const VIEW_PREFERENCES_KEY = 'subtitlehub-view-preferences-v1';
export const ZOOM_LEVELS = [80, 90, 100, 110, 125, 150] as const;
export const DENSITIES = [
  { value: 'compact', label: '紧凑' }, { value: 'standard', label: '标准' }, { value: 'comfortable', label: '舒适' }
] as const;
export const THEMES = [
  { value: 'system', label: '跟随系统' }, { value: 'light', label: '浅色' }, { value: 'dark', label: '深色' }
] as const;

export type ViewPreferences = {
  theme: Theme;
  zoom: typeof ZOOM_LEVELS[number];
  density: typeof DENSITIES[number]['value'];
  sidebar: SidebarPreference;
};
type Storage = Parameters<typeof readStorageValue>[0];
export const DEFAULT_VIEW: ViewPreferences = { theme: 'system', zoom: 100, density: 'standard', sidebar: 'auto' };

function themeValue(value: unknown): Theme {
  return value === 'light' || value === 'dark' ? value : 'system';
}

export function readViewPreferences(storage: Storage): ViewPreferences {
  const legacy = {
    ...DEFAULT_VIEW, theme: themeValue(readStorageValue(storage, 'subtitlehub-theme')), sidebar: readSidebarPreference(storage)
  };
  try {
    const raw = JSON.parse(readStorageValue(storage, VIEW_PREFERENCES_KEY) || 'null');
    if (raw?.version !== 1) return legacy;
    return {
      theme: THEMES.find(option => option.value === raw.theme)?.value ?? legacy.theme,
      zoom: ZOOM_LEVELS.find(value => value === raw.zoom) ?? DEFAULT_VIEW.zoom,
      density: DENSITIES.find(option => option.value === raw.density)?.value ?? DEFAULT_VIEW.density,
      sidebar: raw.sidebar === 'expanded' || raw.sidebar === 'collapsed' || raw.sidebar === 'auto' ? raw.sidebar : legacy.sidebar
    };
  } catch {
    return legacy;
  }
}

export function writeViewPreferences(storage: Storage, preferences: ViewPreferences) {
  writeStorageValue(storage, VIEW_PREFERENCES_KEY, JSON.stringify({ version: 1, ...preferences }));
  writeStorageValue(storage, 'subtitlehub-theme', preferences.theme);
  writeSidebarPreference(storage, preferences.sidebar);
}

export function applyViewPreferences(root: HTMLElement, preferences: ViewPreferences) {
  if (preferences.theme === 'system') delete root.dataset.theme;
  else root.dataset.theme = preferences.theme;
  root.dataset.density = preferences.density;
  root.style.setProperty('--ui-scale', String(preferences.zoom / 100));
}
