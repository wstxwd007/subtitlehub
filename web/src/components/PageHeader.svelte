<script lang="ts">
  import type { Snippet } from 'svelte';
  export let title: string;
  export let description = '';
  export let actions: Snippet | undefined = undefined;
</script>

<header class="page-header">
  <div>
    <h1>{title}</h1>
    {#if description}<p>{description}</p>{/if}
  </div>
  {#if actions}<div class="page-header-actions">{@render actions()}</div>{/if}
</header>
