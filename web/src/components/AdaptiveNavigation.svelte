<script lang="ts">
  import type { Snippet } from 'svelte';

  export let items: { id: string; label: string }[];
  export let current: string;
  export let icon: Snippet<[string]>;
  export let onSelect: (id: string) => void;
</script>

<nav id="main-navigation" class="adaptive-navigation" aria-label="主要导航">
  {#each items as item (item.id)}
    <button type="button" aria-current={current === item.id ? 'page' : undefined} aria-label={item.label} title={item.label} on:click={() => onSelect(item.id)}>
      <span class="nav-icon" aria-hidden="true">{@render icon(item.id)}</span>
      <span class="nav-label" aria-hidden="true">{item.label}</span>
    </button>
  {/each}
</nav>
