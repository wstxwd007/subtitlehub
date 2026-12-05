<script lang="ts">
  import type { Snippet } from 'svelte';
  export let label: string;
  export let value: number;
  export let hint: string;
  export let tone = 'blue';
  export let icon: Snippet<[string]> | undefined = undefined;
  export let onSelect: (() => void) | undefined = undefined;
</script>

{#snippet display()}
  <span class="stat-card-label">{#if icon}<span class="stat-card-icon">{@render icon(tone)}</span>{/if}{label}</span>
  <strong>{value}</strong>
  <small>{hint}{#if onSelect}<span aria-hidden="true">↗</span>{/if}</small>
{/snippet}

{#if onSelect}
  <button type="button" class="stat-card {tone}" on:click={onSelect}>{@render display()}</button>
{:else}
  <div class="stat-card {tone}">{@render display()}</div>
{/if}
