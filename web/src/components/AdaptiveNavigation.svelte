<script lang="ts">
  import type { Snippet } from 'svelte';

  export let items: { id: string; label: string }[];
  export let current: string;
  export let icon: Snippet<[string]>;
  export let onSelect: (id: string) => void;
  let tooltip: HTMLSpanElement;

  function showFocusedLabel(event: FocusEvent, label: string) {
    const button = event.currentTarget as HTMLButtonElement;
    if (!button.matches(':focus-visible') || !matchMedia('(width >= 600px)').matches ||
      button.closest('.sidebar-expanded') || !tooltip.showPopover) return;
    const bounds = button.getBoundingClientRect();
    tooltip.textContent = label;
    tooltip.style.left = bounds.right + 8 + 'px';
    tooltip.style.top = bounds.top + bounds.height / 2 + 'px';
    tooltip.showPopover();
  }

  function hideFocusedLabel() {
    tooltip?.hidePopover?.();
  }
</script>

<svelte:window on:resize={hideFocusedLabel} />
<nav id="main-navigation" class="adaptive-navigation" aria-label="主要导航" on:scroll={hideFocusedLabel}>
  {#each items as item (item.id)}
    <button type="button" aria-current={current === item.id ? 'page' : undefined} aria-label={item.label} title={item.label}
      on:focus={event => showFocusedLabel(event, item.label)} on:blur={hideFocusedLabel}
      on:click={() => { hideFocusedLabel(); onSelect(item.id); }}>
      <span class="nav-icon" aria-hidden="true">{@render icon(item.id)}</span>
      <span class="nav-label" aria-hidden="true">{item.label}</span>
    </button>
  {/each}
</nav>
<span class="nav-tooltip" popover="manual" aria-hidden="true" bind:this={tooltip}></span>
