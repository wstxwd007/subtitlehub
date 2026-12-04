<script lang="ts">
  import { PAGE_SIZES, pageCount, parsePageSize, visiblePageNumbers, type PageSize } from '../pagination';

  export let label: string;
  export let page: number;
  export let size: PageSize;
  export let total: number;
  export let onPage: (page: number) => void;
  export let onSize: (size: PageSize) => void;

  $: count = pageCount(total, size);
  $: numbers = visiblePageNumbers(page, count, 5);
  $: compactNumbers = visiblePageNumbers(page, count, 3);
  $: start = total ? (page - 1) * size + 1 : 0;
  $: end = Math.min(page * size, total);
</script>

<nav class="adaptive-pagination" aria-label={label}>
  <div class="adaptive-pagination-meta">
    <span aria-live="polite">显示 {start}–{end} 条 · 筛选结果 {total} 条</span>
    <label>每页
      <select value={size} on:change={event => onSize(parsePageSize(event.currentTarget.value))}>
        {#each PAGE_SIZES as option}<option value={option}>{option} 条</option>{/each}
      </select>
    </label>
  </div>
  <div class="adaptive-pagination-controls">
    <button class="page-edge" type="button" aria-label="首页" title="首页" disabled={page === 1} on:click={() => onPage(1)}>«</button>
    <button type="button" aria-label="上一页" title="上一页" disabled={page === 1} on:click={() => onPage(page - 1)}>‹</button>
    {#each numbers as number (number)}
      <button class="page-number" class:page-extra={!compactNumbers.includes(number)} type="button" aria-label={'第 ' + number + ' 页'}
        aria-current={number === page ? 'page' : undefined} on:click={() => onPage(number)}>{number}</button>
    {/each}
    <span class="page-position">第 {page} / {count} 页</span>
    <button type="button" aria-label="下一页" title="下一页" disabled={page === count} on:click={() => onPage(page + 1)}>›</button>
    <button class="page-edge" type="button" aria-label="末页" title="末页" disabled={page === count} on:click={() => onPage(count)}>»</button>
  </div>
</nav>
