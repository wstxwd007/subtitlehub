<script lang="ts">
  import type { Snippet } from 'svelte';
  export let variant: 'settings' | 'media';
  export let leading: Snippet;
  export let children: Snippet;
</script>

<div class="split-container">
  <div class="split-view split-{variant}">
    <div class="split-leading">{@render leading()}</div>
    <div class="split-main">{@render children()}</div>
  </div>
</div>
