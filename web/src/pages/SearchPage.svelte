<script lang="ts">
  import type { Snippet } from 'svelte';
  import PageHeader from '../components/PageHeader.svelte';
  export let title: string;
  export let description = '';
  export let actions: Snippet;
  export let children: Snippet;
</script>

<div class="search-workspace">
  <PageHeader {title} {description} {actions} />
  {@render children()}
</div>
