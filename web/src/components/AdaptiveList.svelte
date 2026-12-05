<script lang="ts" generics="Item extends { id: string }">
  import type { Snippet } from 'svelte';
  import RenderBoundary from '../RenderBoundary.svelte';
  export let items: Item[];
  export let selected: string;
  export let columns: string[];
  export let row: Snippet<[Item]>;
  export let detail: Snippet<[Item]>;
  export let onSelect: (id: string) => void;
  export let label: string;
  export let entity: 'task' | 'download';
  export let onRenderError: (section: string, id: string, error: unknown) => void;
  $: activeItem = items.find(item => item.id === selected);
</script>

<div class="adaptive-list" class:has-selection={Boolean(activeItem)}>
  <div class="adaptive-records" aria-label={label}>
    <div class="adaptive-record-head" aria-hidden="true">
      {#each columns as column}<span>{column}</span>{/each}
    </div>
    {#each items as item (item.id)}
      <div class="adaptive-record">
        <RenderBoundary section={entity} entityId={item.id} onError={onRenderError}>
        <button type="button" class="adaptive-record-row" aria-expanded={selected === item.id} aria-controls={selected === item.id ? `${entity}-detail ${entity}-side` : undefined} on:click={() => onSelect(selected === item.id ? '' : item.id)}>
          {@render row(item)}
        </button>
        {#if selected === item.id}
          <section id={entity + '-detail'} class="adaptive-record-detail" aria-label={label + '详情'}>{@render detail(item)}</section>
        {/if}
        </RenderBoundary>
      </div>
    {/each}
  </div>
  {#if activeItem}
    <section id={entity + '-side'} class="adaptive-record-side adaptive-record-detail" aria-label={label + '详情'}>
      <RenderBoundary section={entity} entityId={activeItem.id} onError={onRenderError}>
        {@render detail(activeItem)}
      </RenderBoundary>
    </section>
  {/if}
</div>
