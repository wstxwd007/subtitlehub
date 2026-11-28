<script lang="ts">
  import type { Snippet } from 'svelte';

  type Props = {
    section: string;
    entityId: string;
    children: Snippet;
    onError?: (section: string, entityId: string, error: unknown) => void;
  };

  let { section, entityId, children, onError }: Props = $props();

  function handleError(error: unknown) {
    onError?.(section, entityId, error);
  }
</script>

{#snippet failed(_error: unknown, reset: () => void)}
  <article class="render-fallback" role="alert">
    <strong>该条信息暂时无法显示</strong>
    <span>其他媒体和记录不受影响，诊断信息已写入服务日志。</span>
    <button type="button" onclick={reset}>重试显示</button>
  </article>
{/snippet}

<svelte:boundary onerror={handleError} failed={failed}>
  {@render children()}
</svelte:boundary>

<style>
  .render-fallback {
    display: grid;
    gap: 7px;
    border: 1px solid color-mix(in srgb, var(--red) 32%, var(--border));
    border-radius: 12px;
    padding: 15px;
    color: var(--text);
    background: var(--red-soft);
  }
  .render-fallback span { color: var(--muted); font-size: 10px; }
  .render-fallback button {
    width: max-content;
    border: 0;
    padding: 0;
    color: var(--primary);
    background: transparent;
    font: inherit;
    font-weight: 800;
    cursor: pointer;
  }
</style>
