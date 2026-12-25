<script lang="ts">
  import { tick } from 'svelte';
  import PageHeader from '../components/PageHeader.svelte';
  import AdaptiveList from '../components/AdaptiveList.svelte';
  import AdaptivePagination from '../components/AdaptivePagination.svelte';
  import { clampPage, parsePageSize, slicePage, type PageSize } from '../pagination';
  import { readStorageValue, safeLocalStorage, writeStorageValue } from '../sidebar-state';
  import { formatTime } from '../presentation';
  import { matchEvidenceChips } from '../match-evidence';
  import { releaseFitStatusLabel } from '../search-results';
  import { newestDownloadsFirst, shortTaskTarget, taskStatusLabel, taskSummaryMetrics, taskTargetPaths, taskTypeLabel } from '../task-records';
  import type { DownloadRecord, RecordFocus, Task, TaskStatusFilter } from '../workspace-model';

  export let title: string;
  export let recordFocus: RecordFocus;
  export let canScope: boolean;
  export let taskCurrentScan: boolean;
  export let taskStatusFilter: TaskStatusFilter;
  export let taskStatusCounts: Record<TaskStatusFilter, number>;
  export let failedTaskOccurrences: number;
  export let loadedTaskCount: number;
  export let scopedTaskCount: number;
  export let tasksLoading: boolean;
  export let tasksLoaded: boolean;
  export let tasksError: string;
  export let filteredTaskCount: number;
  export let visibleTasks: Task[];
  export let taskPage: number;
  export let taskPageSize: PageSize;
  export let selectedTask: string;
  export let downloadsLoading: boolean;
  export let downloadsLoaded: boolean;
  export let downloadsError: string;
  export let downloads: DownloadRecord[];
  export let selectedDownload: string;
  export let onRefresh: () => void;
  export let onScope: (current: boolean) => void;
  export let onStatusFilter: (status: TaskStatusFilter) => void;
  export let onPage: (page: number) => void;
  export let onPageSize: (size: PageSize) => void;
  export let onTaskSelect: (id: string) => void;
  export let onDownloadSelect: (id: string) => void;
  export let onLoadTasks: () => void;
  export let onLoadDownloads: () => void;
  export let onRenderError: (section: string, entityId: string, error: unknown) => void;

  const taskFilters: { id: TaskStatusFilter; label: string }[] = [
    { id: 'all', label: '全部' }, { id: 'failed', label: '失败' }, { id: 'partial', label: '部分完成' },
    { id: 'success', label: '成功' }, { id: 'running', label: '进行中' }
  ];

  let taskHeading: HTMLHeadingElement;
  let downloadHeading: HTMLHeadingElement;
  const downloadStorage = safeLocalStorage(typeof window === 'undefined' ? null : window);
  const downloadPageKey = 'subtitlehub-download-page-size';
  let downloadPage = 1;
  let downloadPageSize = parsePageSize(readStorageValue(downloadStorage, downloadPageKey));
  $: orderedDownloads = newestDownloadsFirst(downloads);
  $: downloadPage = clampPage(downloadPage, orderedDownloads.length, downloadPageSize);
  $: visibleDownloads = slicePage(orderedDownloads, downloadPage, downloadPageSize);

  function setDownloadPageSize(size: PageSize) {
    downloadPageSize = size;
    downloadPage = 1;
    writeStorageValue(downloadStorage, downloadPageKey, String(size));
  }

  async function goToDownloadPage(page: number) {
    const nextPage = clampPage(page, orderedDownloads.length, downloadPageSize);
    if (nextPage === downloadPage) return;
    downloadPage = nextPage;
    await tick();
    downloadHeading?.scrollIntoView({ block: 'start' });
    downloadHeading?.focus({ preventScroll: true });
  }
  async function goToTaskPage(page: number) {
    if (page === taskPage) return;
    onPage(page);
    await tick();
    taskHeading?.scrollIntoView({ block: 'start' });
    taskHeading?.focus({ preventScroll: true });
  }
</script>

{#snippet taskMatchEvidence(task: Task)}
  {#if task.match_grade}<div><b>匹配等级</b><p>{task.match_grade.toUpperCase()}</p></div>{:else if task.score}<div><b>历史评分</b><p>{task.score}</p></div>{/if}
  {#if task.release_fit_level}<div><b>片源适配</b><p>{releaseFitStatusLabel(task.release_fit_level)}</p></div>{/if}
  <div class="chips">{#each matchEvidenceChips(task) as chip}<span class="evidence-chip" class:positive={chip.tone === 'positive'} class:negative={chip.tone === 'negative'} class:warning={chip.tone === 'warning'}>{chip.label}</span>{/each}</div>
  {#if task.match_grade_reasons?.length}<div><b>等级依据</b>{#each task.match_grade_reasons as reason}<p>{reason}</p>{/each}</div>{/if}
{/snippet}

<PageHeader {title} description="记录时间均为北京时间。">
  {#snippet actions()}
    <button type="button" class="button secondary" disabled={tasksLoading || downloadsLoading} on:click={onRefresh}>{tasksLoading || downloadsLoading ? '刷新中…' : '刷新记录'}</button>
  {/snippet}
</PageHeader>
		<section class="panel" id="task-records" class:record-focus={recordFocus === 'tasks'}>
          <div class="panel-heading">
			<h2 bind:this={taskHeading} tabindex="-1">处理记录</h2>
			<div class="record-counts">
			  {#if loadedTaskCount !== filteredTaskCount}<span>已加载 {loadedTaskCount} 条</span>{/if}
			  <span class="count-badge">{filteredTaskCount} 条记录</span>
			</div>
		  </div>
          <div class="task-filter-bar">
            <div class="task-filter-group" role="group" aria-label="时间范围">
              <span>时间范围</span>
              <button type="button" class:active={!taskCurrentScan} aria-pressed={!taskCurrentScan} on:click={() => onScope(false)}>已加载历史</button>
              <button type="button" class:active={taskCurrentScan} aria-pressed={taskCurrentScan} disabled={!canScope} on:click={() => onScope(true)}>最近一次扫描</button>
            </div>
            <div class="task-status-filter" role="group" aria-label="记录状态">
              <span>记录状态</span>
              {#each taskFilters as filter (filter.id)}
                <button type="button" class:active={taskStatusFilter === filter.id} aria-pressed={taskStatusFilter === filter.id} on:click={() => onStatusFilter(filter.id)}>{filter.label} {taskStatusCounts[filter.id]} 条</button>
              {/each}
            </div>
          </div>
          {#if failedTaskOccurrences > 0}
            <p class="record-scope-note">{taskCurrentScan ? '本次扫描' : '已加载记录中'}失败影响 {failedTaskOccurrences} 个视频，涉及 {taskStatusCounts.failed} 条记录。</p>
          {/if}
          {#if tasksError}
            <div class="inline-error"><span>{tasksError}</span><button on:click={onLoadTasks}>重试</button></div>
          {/if}
          {#if tasksLoading && !tasksLoaded}
            <div class="panel-loader" aria-label="正在加载任务记录"><span></span><span></span><span></span></div>
          {:else if tasksError && !tasksLoaded}
            <div class="empty-state"><b>任务记录暂时不可用</b><span>这不会影响字幕搜索和服务设置。</span></div>
          {:else if visibleTasks.length}
            <AdaptiveList items={visibleTasks} selected={selectedTask} onSelect={onTaskSelect} label="任务记录" entity="task" {onRenderError} columns={['状态', '任务与目标', '来源', '时间']}>
              {#snippet row(task)}
                <span class="status-label {task.status}">{taskStatusLabel(task.status)}{(task.occurrences || 1) > 1 ? ' ×' + task.occurrences : ''}</span>
                <span class="record-row-title"><strong>{taskTypeLabel(task.type)}</strong><small>{shortTaskTarget(task)}</small></span>
                <span class="record-row-source">{task.provider_name_snapshot || task.provider || '—'}</span>
                <time>{formatTime(task.started_at)}</time>
              {/snippet}
              {#snippet detail(task)}
                  <h3>{taskTypeLabel(task.type)}详情</h3>
                  <p>{task.message}</p>
                  {#if taskSummaryMetrics(task.type, task.summary).length}
                    <div class="task-summary-grid">
                      {#each taskSummaryMetrics(task.type, task.summary) as metric}<span><b>{metric.value}</b>{metric.label}</span>{/each}
                    </div>
                  {/if}
                  <div class="record-details">
                    {@render taskMatchEvidence(task)}
                    {#if taskTargetPaths(task).length}<div><b>{task.type === 'scan' ? '媒体目录' : '目标路径'}</b>{#each taskTargetPaths(task) as target}<code>{target}</code>{/each}</div>{/if}
                    {#if (task.occurrences || 0) > taskTargetPaths(task).length && (task.occurrences || 0) > 1}<small>其余受影响路径未保存在当前记录中。</small>{/if}
                  </div>
              {/snippet}
            </AdaptiveList>
		  {:else if scopedTaskCount}
			<div class="empty-state"><b>当前筛选没有任务记录</b><span>切换状态筛选可查看其他记录。</span></div>
		  {:else}
			<div class="empty-state"><b>暂无任务记录</b><span>尚未执行字幕扫描。刷新媒体目录只更新索引；在运行概览点击“立即扫描”后会生成任务记录。</span></div>
          {/if}
          {#if tasksLoaded}
            <AdaptivePagination label="任务记录分页" page={taskPage} size={taskPageSize} total={filteredTaskCount}
              onPage={goToTaskPage} onSize={onPageSize} />
          {/if}
        </section>

		<section class="panel" id="download-records" class:record-focus={recordFocus === 'downloads'}>
          <div class="panel-heading"><h2 tabindex="-1" bind:this={downloadHeading}>下载记录</h2><span class="count-badge">{downloads.length} 条记录</span></div>
          {#if downloadsError}
            <div class="inline-error"><span>{downloadsError}</span><button on:click={onLoadDownloads}>重试</button></div>
          {/if}
          {#if downloadsLoading && !downloadsLoaded}
            <div class="panel-loader" aria-label="正在加载下载记录"><span></span><span></span><span></span></div>
          {:else if downloadsError && !downloadsLoaded}
            <div class="empty-state"><b>下载记录暂时不可用</b><span>其他页面仍可正常使用。</span></div>
          {:else if downloads.length}
            <AdaptiveList items={visibleDownloads} selected={selectedDownload} onSelect={onDownloadSelect} label="下载记录" entity="download" {onRenderError} columns={['状态', '字幕', '来源', '时间']}>
              {#snippet row(record)}
                <span class="status-label {record.deleted_at ? 'failed' : 'success'}">{record.deleted_at ? '字幕已删除' : record.saved_path ? '已保存' : '已返回客户端'}</span>
                <span class="record-row-title"><strong>{record.name || '字幕文件'}</strong><small>{record.match_grade ? record.match_grade.toUpperCase() : record.score ? '历史评分 ' + record.score : '匹配等级未知'}</small></span>
                <span class="record-row-source">{record.provider_name_snapshot || record.provider || '未知'}</span>
                <time>{formatTime(record.created_at)}</time>
              {/snippet}
              {#snippet detail(record)}
                  <h3>下载详情</h3>
                  <div class="record-details">
                    <div><b>调用方</b><p>{record.client || '未知'}</p></div>
                    {#if record.video_path}<div><b>目标视频</b><code>{record.video_path}</code></div>{/if}
                    <div><b>保存位置</b><code>{record.saved_path || '直接返回客户端'}</code></div>
                  </div>
              {/snippet}
            </AdaptiveList>
          {:else}
            <div class="empty-state"><b>暂无下载记录</b><span>字幕成功下载后会记录来源和保存位置；仅刷新目录不会生成下载记录。</span></div>
          {/if}
          {#if downloadsLoaded && downloads.length}
            <AdaptivePagination label="下载记录分页" page={downloadPage} size={downloadPageSize} total={downloads.length}
              onPage={goToDownloadPage} onSize={setDownloadPageSize} />
          {/if}
        </section>
