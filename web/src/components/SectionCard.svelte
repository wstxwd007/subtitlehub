<script lang="ts">
  import type { Snippet } from 'svelte';
  export let title: string;
  export let actions: Snippet | undefined = undefined;
  export let children: Snippet;
</script>

<section class="panel section-card" aria-label={title}>
  <header class="panel-heading">
    <h2>{title}</h2>
    {#if actions}<div class="panel-heading-actions">{@render actions()}</div>{/if}
  </header>
  {@render children()}
</section>
