<script lang="ts">
  import type { Snippet } from 'svelte';
  export let label: string;
  export let children: Snippet;
</script>

<div class="action-bar" role="group" aria-label={label}>
  {@render children()}
</div>
