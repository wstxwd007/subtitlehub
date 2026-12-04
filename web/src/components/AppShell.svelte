<script lang="ts">
  import { onMount, type ComponentProps, type Snippet } from 'svelte';
  import AdaptiveNavigation from './AdaptiveNavigation.svelte';
  import GlobalControls from './GlobalControls.svelte';
  import type { ViewPreferences } from '../display-preferences';
  import { sidebarIsExpanded, SIDEBAR_AUTO_EXPANSION, SIDEBAR_EXPANSION } from '../sidebar-state';

  export let inert: boolean;
  export let navigation: { id: string; label: string }[];
  export let section: string;
  export let icon: Snippet<[string]>;
  export let onSelect: (id: string) => void;
  export let preferences: ViewPreferences;
  export let onPreferences: (value: ViewPreferences) => void;
  export let controls: Omit<ComponentProps<typeof GlobalControls>, 'preferences' | 'onPreferences'>;
  export let versionLabel: string;
  export let shortVersion: string;
  export let versionMismatch: boolean;
  export let notice: Snippet;
  export let children: Snippet;
  export let overlays: Snippet;

  const expansion = typeof window === 'undefined' ? null : matchMedia(SIDEBAR_EXPANSION);
  const autoExpansion = typeof window === 'undefined' ? null : matchMedia(SIDEBAR_AUTO_EXPANSION);
  let canExpand = expansion?.matches ?? false;
  let autoExpand = autoExpansion?.matches ?? false;
  let animateRail = false;
  let headerControls: GlobalControls;
  $: expanded = sidebarIsExpanded(preferences.sidebar, canExpand, autoExpand);
  $: compactVersion = shortVersion.match(/^v[0-9]+\.[0-9]+\.[0-9]+/)?.[0] ?? shortVersion;
  $: pageLabel = navigation.find(item => item.id === section)?.label;

  onMount(() => {
    if (!expansion || !autoExpansion) return;
    const supported = expansion;
    const automatic = autoExpansion;
    function updateViewport() {
      animateRail = false;
      canExpand = supported.matches;
      autoExpand = automatic.matches;
    }
    supported.addEventListener('change', updateViewport);
    automatic.addEventListener('change', updateViewport);
    return () => {
      supported.removeEventListener('change', updateViewport);
      automatic.removeEventListener('change', updateViewport);
    };
  });

  function updatePreferences(value: ViewPreferences) {
    if (value.zoom !== preferences.zoom) animateRail = false;
    else if (value.sidebar !== preferences.sidebar) animateRail = true;
    onPreferences(value);
  }
</script>

{#snippet brand()}
  <span class="brand-mark" aria-hidden="true">S</span>
  <strong class="brand-name">SubtitleHub</strong>
{/snippet}

<div {inert} class="app-shell" class:sidebar-expanded={expanded} class:animate-rail={animateRail}>
  <a class="skip-link" href="#main-content">跳到页面内容</a>
  <aside class="app-sidebar" aria-label="SubtitleHub 导航">
    <div class="app-brand" aria-label="SubtitleHub">{@render brand()}</div>
    <AdaptiveNavigation items={navigation} current={section} {icon} {onSelect} />
    <div class="sidebar-footer">
      <button class="sidebar-toggle icon-button" type="button" aria-label={expanded ? '折叠侧栏' : '展开侧栏'}
        title={expanded ? '折叠侧栏' : '展开侧栏'} aria-controls="main-navigation" aria-expanded={expanded}
        on:click={() => updatePreferences({ ...preferences, sidebar: expanded ? 'collapsed' : 'expanded' })}>
        <svg aria-hidden="true" width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="m14 5-7 7 7 7m5-14v14"/></svg>
        <span class="sidebar-action-label" aria-hidden="true">{expanded ? '折叠侧栏' : '展开侧栏'}</span>
      </button>
      <button class="sidebar-version" class:warning={versionMismatch} type="button" title={versionLabel}
        aria-label={'版本详情 ' + versionLabel} on:click={event => headerControls.openAbout(event.currentTarget)}>
        <span class="version-full">{shortVersion}</span><span class="version-compact">{compactVersion}</span>
      </button>
    </div>
  </aside>
  <div class="workspace">
    <header class="workspace-header">
      <div class="mobile-brand" aria-label="SubtitleHub">{@render brand()}</div>
      <span class="workspace-context">{pageLabel}</span>
      <GlobalControls bind:this={headerControls} {...controls} {preferences} onPreferences={updatePreferences} />
    </header>
    <main class="workspace-scroll" id="main-content" tabindex="-1">
      {@render notice()}
      <div class="content">{@render children()}</div>
    </main>
  </div>
  {@render overlays()}
</div>
