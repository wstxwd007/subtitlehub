<script lang="ts">
  import { onMount, type Snippet } from 'svelte';
  import AdaptiveNavigation from './AdaptiveNavigation.svelte';
  import { readSidebarPreference, safeLocalStorage, sidebarIsExpanded, SIDEBAR_AUTO_EXPANSION, SIDEBAR_EXPANSION, writeSidebarPreference } from '../sidebar-state';

  export let inert: boolean;
  export let navigation: { id: string; label: string }[];
  export let section: string;
  export let icon: Snippet<[string]>;
  export let onSelect: (id: string) => void;
  export let themeControl: Snippet;
  export let versionLabel: string;
  export let shortVersion: string;
  export let versionMismatch: boolean;
  export let notice: Snippet;
  export let children: Snippet;
  export let overlays: Snippet;

  const storage = safeLocalStorage(typeof window === 'undefined' ? null : window);
  const expansion = typeof window === 'undefined' ? null : matchMedia(SIDEBAR_EXPANSION);
  const autoExpansion = typeof window === 'undefined' ? null : matchMedia(SIDEBAR_AUTO_EXPANSION);
  let preference = readSidebarPreference(storage);
  let canExpand = expansion?.matches ?? false;
  let autoExpand = autoExpansion?.matches ?? false;
  let animateRail = false;
  $: expanded = sidebarIsExpanded(preference, canExpand, autoExpand);

  onMount(() => {
    function updateViewport() {
      animateRail = false;
      canExpand = expansion!.matches;
      autoExpand = autoExpansion!.matches;
    }
    expansion!.addEventListener('change', updateViewport);
    autoExpansion!.addEventListener('change', updateViewport);
    return () => {
      expansion!.removeEventListener('change', updateViewport);
      autoExpansion!.removeEventListener('change', updateViewport);
    };
  });

  function toggleSidebar() {
    animateRail = true;
    preference = expanded ? 'collapsed' : 'expanded';
    writeSidebarPreference(storage, preference);
  }
</script>

<div {inert} class="app-shell" class:sidebar-expanded={expanded} class:animate-rail={animateRail}>
  <a class="skip-link" href="#main-content">跳到页面内容</a>
  <header class="app-brand">
    <div class="brand-identity">
      <span class="brand-mark" aria-hidden="true">S</span>
      <strong>SubtitleHub</strong>
      <span class="topbar-version" class:warning={versionMismatch} title={versionLabel} aria-label={versionLabel}>{shortVersion}</span>
    </div>
    <div class="workspace-controls">
      <button class="sidebar-toggle icon-button" type="button" aria-label={expanded ? '折叠侧栏' : '展开侧栏'} aria-controls="main-navigation" aria-expanded={expanded} on:click={toggleSidebar}>
        <svg aria-hidden="true" width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="m14 5-7 7 7 7m5-14v14"/></svg>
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
