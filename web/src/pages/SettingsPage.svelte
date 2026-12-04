<script lang="ts">
  import type { Snippet } from 'svelte';
  import PageHeader from '../components/PageHeader.svelte';
  import SplitView from '../components/SplitView.svelte';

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
</script>

<div class="settings-page">
  <PageHeader {title}>
    {#snippet actions()}
      {#if configured}<button type="button" class="button primary" disabled={saving} on:click={onSave}>{saving ? '保存中…' : '保存配置'}</button>{/if}
    {/snippet}
  </PageHeader>
  <SplitView variant="settings">
    {#snippet leading()}
      <nav class="settings-navigation" aria-label="设置分类">
        {#each categories as item}
          <button type="button" aria-current={category === item.id ? 'true' : undefined} aria-controls={'settings-' + item.id} on:click={() => onCategory(item.id)}>{item.label}</button>
        {/each}
      </nav>
    {/snippet}
    {#if category !== 'account'}{@render status()}{/if}
    <div id="settings-providers" hidden={category !== 'providers'}>{@render providers()}</div>
    <div id="settings-scan" hidden={category !== 'scan'}>{@render scan()}</div>
    <div id="settings-account" hidden={category !== 'account'}>{@render account()}</div>
  </SplitView>
</div>
