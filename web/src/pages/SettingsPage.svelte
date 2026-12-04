<script lang="ts">
  import type { Snippet } from 'svelte';
  import PageHeader from '../components/PageHeader.svelte';

  type Category = 'providers' | 'scan' | 'account';
  export let title: string;
  export let category: Category;
  export let configured: boolean;
  export let saving: boolean;
  export let onSave: () => void;
  export let onCategory: (category: Category) => void;
  export let status: Snippet;
  export let providers: Snippet;
  export let scan: Snippet;
  export let account: Snippet;

  const categories = [
    { id: 'providers', label: '字幕源' },
    { id: 'scan', label: '扫描与匹配' },
    { id: 'account', label: '账户与安全' }
  ] as const;

  let tabList: HTMLDivElement;

  function moveTab(event: KeyboardEvent) {
    const index = categories.findIndex(item => item.id === category);
    const offsets: Record<string, number> = { ArrowRight: index + 1, ArrowLeft: index - 1, Home: 0, End: categories.length - 1 };
    if (!Object.hasOwn(offsets, event.key)) return;
    event.preventDefault();
    const next = categories[(offsets[event.key] + categories.length) % categories.length];
    onCategory(next.id);
    tabList.querySelector<HTMLButtonElement>('#settings-tab-' + next.id)?.focus();
  }
</script>

<div class="settings-page">
  <PageHeader {title}>
    {#snippet actions()}
      {#if configured && category !== 'account'}<button type="button" class="button primary" disabled={saving} on:click={onSave}>{saving ? '保存中…' : '保存配置'}</button>{/if}
    {/snippet}
  </PageHeader>
  <div class="settings-navigation" role="tablist" aria-label="设置分类" bind:this={tabList}>
    {#each categories as item (item.id)}
      <button type="button" role="tab" id={'settings-tab-' + item.id} aria-selected={category === item.id} aria-controls={'settings-' + item.id}
        tabindex={category === item.id ? 0 : -1} on:click={() => onCategory(item.id)} on:keydown={moveTab}>{item.label}</button>
    {/each}
  </div>
  {#if category !== 'account'}{@render status()}{/if}
  <div id="settings-providers" role="tabpanel" aria-labelledby="settings-tab-providers" hidden={category !== 'providers'}>{@render providers()}</div>
  <div id="settings-scan" role="tabpanel" aria-labelledby="settings-tab-scan" hidden={category !== 'scan'}>{@render scan()}</div>
  <div id="settings-account" role="tabpanel" aria-labelledby="settings-tab-account" hidden={category !== 'account'}>{@render account()}</div>
</div>
