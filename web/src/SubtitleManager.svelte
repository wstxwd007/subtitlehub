<script lang="ts">
  import { onMount } from 'svelte';
  import {
    filterSubtitleInventory,
    isLowConfidenceSubtitle,
    normalizeSubtitleInventory,
    subtitleEpisodeLabel,
    subtitleSourceLabel,
    type SubtitleInventory,
    type SubtitleInventoryFilter,
    type SubtitleInventoryItem
  } from './subtitle-management';

  type ApiRequest = <T>(url: string, options?: RequestInit, timeoutMs?: number) => Promise<T>;
  type DeleteResult = { deleted: number; failed: number; outcomes: Array<{ message: string }> };

  export let request: ApiRequest;
  export let notify: (message: string, kind: 'success' | 'error') => void;
  export let onChanged: () => void | Promise<void> = () => {};
  export let videoPaths: string[] = [];
  export let heading = '外挂字幕管理';
  export let compact = false;

  let inventory: SubtitleInventory = normalizeSubtitleInventory(null);
  let loading = true;
  let loaded = false;
  let error = '';
  let query = '';
  let filter: SubtitleInventoryFilter = 'all';
  let threshold = 70;
  let selected: Record<string, boolean> = {};
  let deleting = false;

  $: pathScope = new Set(videoPaths);
  $: scopedItems = pathScope.size
    ? inventory.items.filter((item) => pathScope.has(item.video_path))
    : inventory.items;
  $: filtered = filterSubtitleInventory(scopedItems, query, filter, threshold, inventory.minimum_match_grade);
  $: selectedItems = scopedItems.filter((item) => selected[item.id] && item.can_delete);
  $: lowScoreItems = scopedItems.filter((item) => item.can_delete && isLowConfidenceSubtitle(item, inventory.minimum_match_grade, threshold));
  $: scopedManaged = scopedItems.filter((item) => item.managed).length;
  $: scopedUploaded = scopedItems.filter((item) => item.source === 'upload').length;
  $: scopedUnknown = scopedItems.filter((item) => !item.match_grade && !item.score_known).length;
  $: scopedChinese = scopedItems.filter((item) => item.chinese).length;

  onMount(() => void loadInventory());

  async function loadInventory() {
    loading = !loaded;
    error = '';
    try {
      const next = normalizeSubtitleInventory(await request<unknown>('/api/admin/subtitles', {}, 15000));
      inventory = next;
      if (!loaded) threshold = next.minimum_score || 70;
      selected = Object.fromEntries(Object.entries(selected).filter(([id]) => next.items.some((item) => item.id === id)));
      loaded = true;
    } catch (caught) {
      error = messageOf(caught);
    } finally {
      loading = false;
    }
  }

  function setFilter(next: SubtitleInventoryFilter) {
    filter = next;
  }

  function toggleSelection(id: string) {
    selected = { ...selected, [id]: !selected[id] };
  }

  function selectRows(items: SubtitleInventoryItem[]) {
    const next = { ...selected };
    for (const item of items) if (item.can_delete) next[item.id] = true;
    selected = next;
  }

  function clearSelection() {
    selected = {};
  }

  async function deleteItems(items: SubtitleInventoryItem[]) {
    const targets = items.filter((item) => item.can_delete);
    if (!targets.length || deleting) return;
    const label = targets.length === 1 ? `“${targets[0].name}”` : `${targets.length} 个外挂字幕文件`;
    if (!window.confirm(`确定永久删除${label}吗？\n\n只会删除视频旁且已在当前媒体索引中关联的字幕；下载历史仍会保留。`)) return;
    deleting = true;
    try {
      const result = await request<DeleteResult>('/api/admin/subtitles/delete', {
        method: 'POST',
        body: JSON.stringify({
          items: targets.map((item) => ({ video_path: item.video_path, subtitle_path: item.subtitle_path }))
        })
      }, 120000);
      if (result.deleted) notify(`已删除 ${result.deleted} 个字幕，相关影片可重新匹配`, 'success');
      if (result.failed) notify(`${result.failed} 个字幕未删除，请查看列表或日志`, 'error');
      clearSelection();
      await loadInventory();
      await onChanged();
    } catch (caught) {
      notify(messageOf(caught), 'error');
    } finally {
      deleting = false;
    }
  }

  function messageOf(value: unknown) {
    return value instanceof Error ? value.message : String(value || '请求失败');
  }

  function formatBytes(bytes: number) {
    if (!bytes) return '0 B';
    const units = ['B', 'KB', 'MB', 'GB'];
    const index = Math.min(units.length - 1, Math.floor(Math.log(bytes) / Math.log(1024)));
    return (bytes / Math.pow(1024, index)).toFixed(index ? 1 : 0) + ' ' + units[index];
  }

  function formatTime(value?: string) {
    if (!value || value.startsWith('0001-')) return '时间未知';
    return new Intl.DateTimeFormat('zh-CN', {
      timeZone: 'Asia/Shanghai', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit'
    }).format(new Date(value));
  }
</script>

<section class:compact class="page-intro subtitle-manager-intro">
  <div>
    <span class="section-tag">SUBTITLE INVENTORY</span>
    <h2>{heading}</h2>
    <p>{pathScope.size ? `当前操作范围包含 ${pathScope.size} 个视频；` : ''}查看字幕来源和匹配等级，安全处理低可信外挂字幕。</p>
  </div>
  <button class="button secondary" disabled={loading || deleting} on:click={loadInventory}>{loading ? '读取中…' : '刷新清单'}</button>
</section>

{#if error}
  <div class="inline-error page-error"><span>{error}</span><button on:click={loadInventory}>重试</button></div>
{/if}

<style>
  .subtitle-manager-intro { margin-bottom: 18px; }
  .subtitle-manager-intro.compact { margin: 0; padding: 18px 20px; }
  .subtitle-manager-loader { min-height: 240px; }
  .subtitle-manager-summary {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: 13px;
    margin-bottom: 18px;
  }
  .subtitle-manager-summary > div {
    min-height: 108px;
    display: flex;
    flex-direction: column;
    justify-content: center;
    border: 1px solid var(--border);
    border-radius: 14px;
    padding: 18px;
    background: var(--panel);
    box-shadow: var(--shadow);
  }
  .subtitle-manager-summary span { color: var(--muted); font-size: 10px; font-weight: 750; }
  .subtitle-manager-summary strong { margin: 5px 0 3px; font-size: 27px; }
  .subtitle-manager-summary small { color: var(--faint); font-size: 9px; }
  .subtitle-manager-summary .green strong { color: var(--green); }
  .subtitle-manager-summary .amber strong { color: var(--amber); }
  .subtitle-manager-panel { padding: 0; overflow: hidden; }
  .subtitle-manager-toolbar {
    display: grid;
    grid-template-columns: minmax(280px, 1fr) 130px;
    gap: 14px;
    padding: 18px;
    border-bottom: 1px solid var(--border);
  }
  .subtitle-manager-search,
  .score-threshold { display: grid; gap: 7px; color: var(--muted); font-size: 9px; font-weight: 750; }
  .subtitle-manager-search input,
  .score-threshold input {
    min-width: 0;
    height: 42px;
    border: 1px solid var(--border);
    border-radius: 10px;
    padding: 0 13px;
    color: var(--text);
    background: var(--panel-soft);
  }
  .subtitle-manager-filters {
    grid-column: 1 / -1;
    display: flex;
    flex-wrap: wrap;
    gap: 7px;
  }
  .subtitle-manager-filters button {
    min-height: 34px;
    border: 1px solid var(--border);
    border-radius: 9px;
    padding: 0 12px;
    color: var(--muted);
    background: var(--panel);
    font-size: 10px;
    font-weight: 750;
    cursor: pointer;
  }
  .subtitle-manager-filters button.active { border-color: var(--primary); color: #fff; background: var(--primary); }
  .subtitle-manager-actions {
    min-height: 55px;
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 13px;
    padding: 9px 18px;
    border-bottom: 1px solid var(--border);
    background: var(--panel-soft);
  }
  .subtitle-manager-actions > span { margin-right: auto; color: var(--muted); font-size: 10px; }
  .subtitle-inventory-list { display: grid; }
  .subtitle-inventory-row {
    min-width: 0;
    display: grid;
    grid-template-columns: 28px minmax(190px, 1.1fr) minmax(220px, 1.25fr) minmax(120px, 0.6fr) 72px 48px;
    align-items: center;
    gap: 13px;
    padding: 14px 18px;
    border-bottom: 1px solid var(--border);
    background: var(--panel);
  }
  .subtitle-inventory-row:last-child { border-bottom: 0; }
  .subtitle-inventory-row.selected { background: color-mix(in srgb, var(--primary-soft) 45%, var(--panel)); }
  .subtitle-select { display: grid; place-items: center; }
  .subtitle-select input { width: 16px; height: 16px; accent-color: var(--primary); }
  .subtitle-video-copy,
  .subtitle-file-copy,
  .subtitle-source-copy { min-width: 0; display: grid; gap: 5px; }
  .subtitle-video-copy strong,
  .subtitle-file-copy strong { overflow: hidden; font-size: 11px; text-overflow: ellipsis; white-space: nowrap; }
  .subtitle-video-copy small,
  .subtitle-file-copy small,
  .subtitle-source-copy small { overflow: hidden; color: var(--faint); font-size: 8px; text-overflow: ellipsis; white-space: nowrap; }
  .subtitle-source-copy span { color: var(--primary); font-size: 10px; font-weight: 750; }
  .subtitle-score {
    min-height: 48px;
    display: grid;
    place-items: center;
    align-content: center;
    border-radius: 10px;
    color: var(--green);
    background: var(--green-soft);
  }
  .subtitle-score strong { font-size: 18px; }
  .subtitle-score small { font-size: 7px; }
  .subtitle-score.low { color: var(--amber); background: var(--amber-soft); }
  .subtitle-score.unknown { color: var(--faint); background: var(--panel-soft); }

  @media (max-width: 1100px) {
    .subtitle-inventory-row { grid-template-columns: 28px minmax(180px, 1fr) minmax(200px, 1fr) 68px 45px; }
    .subtitle-source-copy { grid-column: 2 / 4; grid-row: 2; display: flex; gap: 8px; }
  }

  @media (max-width: 760px) {
    .subtitle-manager-summary { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 9px; }
    .subtitle-manager-summary > div { min-height: 86px; padding: 14px; }
    .subtitle-manager-summary strong { font-size: 22px; }
    .subtitle-manager-toolbar { grid-template-columns: minmax(0, 1fr) 96px; padding: 15px; }
    .subtitle-manager-filters { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); }
    .subtitle-manager-actions { align-items: stretch; flex-wrap: wrap; padding: 12px 15px; }
    .subtitle-manager-actions > span { width: 100%; margin-right: 0; }
    .subtitle-manager-actions .text-button { flex: 1; min-height: 32px; }
    .subtitle-manager-actions .button { width: 100%; }
    .subtitle-inventory-list { gap: 10px; padding: 10px; background: var(--panel-soft); }
    .subtitle-inventory-row {
      grid-template-columns: 24px minmax(0, 1fr) 64px;
      gap: 10px;
      border: 1px solid var(--border);
      border-radius: 12px;
      padding: 13px;
    }
    .subtitle-select { grid-column: 1; grid-row: 1; }
    .subtitle-video-copy { grid-column: 2; grid-row: 1; }
    .subtitle-score { grid-column: 3; grid-row: 1 / 3; }
    .subtitle-file-copy { grid-column: 1 / -1; grid-row: 2; }
    .subtitle-source-copy { grid-column: 1 / 3; grid-row: 3; display: grid; }
    .subtitle-inventory-row > .text-button { grid-column: 3; grid-row: 3; }
  }
</style>

{#if loading && !loaded}
  <div class="panel-loader subtitle-manager-loader" aria-label="正在读取外挂字幕清单"><span></span><span></span><span></span></div>
{:else}
  <section class="subtitle-manager-summary">
    <div><span>外挂字幕</span><strong>{scopedItems.length}</strong><small>{pathScope.size ? '当前影片/剧集' : '当前媒体索引'}</small></div>
    <div class="green"><span>SubtitleHub 管理</span><strong>{scopedManaged}</strong><small>下载或本地上传</small></div>
    <div class="amber"><span>低于 {inventory.minimum_match_grade.toUpperCase()} 级</span><strong>{lowScoreItems.length}</strong><small>旧记录沿用 {threshold} 分</small></div>
    <div><span>评分未知</span><strong>{scopedUnknown}</strong><small>绝不自动选中</small></div>
  </section>

  {#if !inventory.index_ready}
    <div class="inline-warning"><span>媒体索引尚未建立，完成“刷新变更”后才能列出外挂字幕。</span></div>
  {:else if inventory.index_refreshing}
    <div class="inline-warning"><span>媒体索引正在后台更新；当前先显示上一次完整结果。</span></div>
  {/if}

  <section class="panel subtitle-manager-panel">
    <div class="subtitle-manager-toolbar">
      <label class="subtitle-manager-search"><span>筛选视频或字幕</span><input bind:value={query} placeholder="输入片名、剧名、字幕名、来源或路径" /></label>
      <label class="score-threshold"><span>旧记录低分阈值</span><input type="number" min="1" max="100" bind:value={threshold} /></label>
      <div class="subtitle-manager-filters" aria-label="外挂字幕筛选">
        <button class:active={filter === 'all'} on:click={() => setFilter('all')}>全部 {scopedItems.length}</button>
        <button class:active={filter === 'low-score'} on:click={() => setFilter('low-score')}>低可信 {lowScoreItems.length}</button>
        <button class:active={filter === 'managed'} on:click={() => setFilter('managed')}>已管理 {scopedManaged}</button>
        <button class:active={filter === 'upload'} on:click={() => setFilter('upload')}>本地上传 {scopedUploaded}</button>
        <button class:active={filter === 'unknown'} on:click={() => setFilter('unknown')}>评分未知 {scopedUnknown}</button>
        <button class:active={filter === 'chinese'} on:click={() => setFilter('chinese')}>中文字幕 {scopedChinese}</button>
      </div>
    </div>

    <div class="subtitle-manager-actions">
      <span>当前显示 {filtered.length} 个 · 已选择 {selectedItems.length} 个</span>
      <button class="text-button" disabled={!filtered.some((item) => item.can_delete)} on:click={() => selectRows(filtered)}>选择当前结果</button>
      <button class="text-button" disabled={!lowScoreItems.length} on:click={() => selectRows(lowScoreItems)}>选择全部低可信</button>
      <button class="text-button" disabled={!selectedItems.length} on:click={clearSelection}>清除选择</button>
      <button class="button danger compact" disabled={!selectedItems.length || deleting} on:click={() => deleteItems(selectedItems)}>{deleting ? '删除中…' : `删除所选 ${selectedItems.length}`}</button>
    </div>

    {#if filtered.length}
      <div class="subtitle-inventory-list">
        {#each filtered as item (item.id)}
          <article class:selected={selected[item.id]} class="subtitle-inventory-row">
            <label class="subtitle-select" title={item.can_delete ? '选择字幕' : '该字幕不满足安全删除条件'}>
              <input type="checkbox" checked={Boolean(selected[item.id])} disabled={!item.can_delete || deleting} on:change={() => toggleSelection(item.id)} />
            </label>
            <div class="subtitle-video-copy">
              <strong>{item.series_title || item.video_title || '未命名视频'} {subtitleEpisodeLabel(item)}</strong>
              <small title={item.video_path}>{item.video_path}</small>
            </div>
            <div class="subtitle-file-copy">
              <strong>{item.name}</strong>
              <small title={item.subtitle_path}>{item.language || 'und'} · {item.format.toUpperCase()} · {formatBytes(item.size_bytes)} · {item.detection || '未记录判断依据'}</small>
            </div>
            <div class="subtitle-source-copy">
              <span>{subtitleSourceLabel(item)}</span>
              <small>{item.downloaded_at ? formatTime(item.downloaded_at) : formatTime(item.modified_at)}</small>
            </div>
            <div class:unknown={!item.match_grade && !item.score_known} class:low={isLowConfidenceSubtitle(item, inventory.minimum_match_grade, threshold)} class="subtitle-score">
              {#if item.match_grade}<strong>{item.match_grade === "reject" ? "!" : item.match_grade.toUpperCase()}</strong><small>{item.match_grade === "reject" ? "身份冲突" : "匹配等级"}</small>{:else if item.score_known}<strong>{item.score}</strong><small>历史评分</small>{:else}<strong>—</strong><small>评分未知</small>{/if}
            </div>
            <button class="text-button danger" disabled={!item.can_delete || deleting} title={item.can_delete ? '删除这个外挂字幕' : '只允许删除视频旁且与视频同名的普通字幕文件'} on:click={() => deleteItems([item])}>删除</button>
          </article>
        {/each}
      </div>
    {:else}
      <div class="empty-state large"><b>没有符合条件的外挂字幕</b><span>调整筛选、关键词或评分阈值后重试。</span></div>
    {/if}
  </section>
{/if}
