<script lang="ts">
  import type { Snippet } from 'svelte';
  import AdaptiveNavigation from './AdaptiveNavigation.svelte';

  export let inert: boolean;
  export let navigation: { id: string; label: string }[];
  export let section: string;
  export let icon: Snippet<[string]>;
  export let onSelect: (id: string) => void;
  export let collapsed: boolean;
  export let onToggle: () => void;
  export let themeControl: Snippet;
  export let versionLabel: string;
  export let shortVersion: string;
  export let versionMismatch: boolean;
  export let notice: Snippet;
  export let children: Snippet;
  export let overlays: Snippet;
</script>

<div {inert} class="app-shell" class:sidebar-collapsed={collapsed}>
  <a class="skip-link" href="#main-content">跳到页面内容</a>
  <header class="app-brand">
    <div class="brand-identity">
      <span class="brand-mark" aria-hidden="true">S</span>
      <strong>SubtitleHub</strong>
      <span class="topbar-version" class:warning={versionMismatch} title={versionLabel} aria-label={versionLabel}>{shortVersion}</span>
    </div>
    <div class="workspace-controls">
      <button class="sidebar-toggle icon-button" type="button" aria-label={collapsed ? '展开侧栏' : '折叠侧栏'} aria-expanded={!collapsed} on:click={onToggle}>
        <svg aria-hidden="true" width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="5" width="18" height="14" rx="2"/><path d="M9 5v14"/></svg>
      </button>
      {@render themeControl()}
    </div>
  </header>
  <AdaptiveNavigation items={navigation} current={section} {icon} {onSelect} />
  <main class="workspace" id="main-content" tabindex="-1">
    {@render notice()}
    <div class="content">{@render children()}</div>
  </main>
  {@render overlays()}
</div>
