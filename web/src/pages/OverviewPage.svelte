<script lang="ts">
  import type { Snippet } from 'svelte';
  import PageHeader from '../components/PageHeader.svelte';
  import StatCard from '../components/StatCard.svelte';

  import SectionCard from '../components/SectionCard.svelte';
  import { providerRuntimeSummary } from '../provider-status';
  import { taskStatusLabel, taskTypeLabel } from '../task-records';
  import type { Overview, ProviderStatus } from '../workspace-model';
  import { formatTime, hasTimestamp } from '../presentation';

  export let title: string;
  export let overview: Overview | null;
  export let loading: boolean;
  export let error: string;
  export let metrics: { label: string; value: number; hint: string; tone: string; action: string }[];
  export let icon: Snippet<[string]>;
  export let onMetric: (action: string) => void;
  export let onRetry: () => void;
  export let testingProviders: boolean;
  export let onTestProviders: () => void;
  export let onOpenProviders: () => void;
  export let onOpenTasks: () => void;
  export let scan: Snippet;

	function notApplicable(message?: string) {
		return Boolean(message?.startsWith('不适用'));
	}

  function uptime(seconds: number) {
    const days = Math.floor(seconds / 86400);
    const hours = Math.floor((seconds % 86400) / 3600);
    const minutes = Math.floor((seconds % 3600) / 60);
    return days ? days + ' 天 ' + hours + ' 小时' : hours ? hours + ' 小时 ' + minutes + ' 分' : minutes + ' 分钟';
  }

	function providerStateLabel(provider: ProviderStatus) {
		return ({
			healthy: '正常',
			degraded: '部分异常',
			unavailable: '暂时不可用',
			unchecked: hasTimestamp(provider.checked_at) ? '待验证' : '未检测',
			unconfigured: '未配置',
			disabled: '停用'
		} as Record<string, string>)[provider.state] || '未检测';
	}
</script>

<PageHeader {title} />
{#if loading && !overview}
  <div class="loading-grid" role="status" aria-label="正在加载运行概览"><div></div><div></div><div></div><div></div></div>
{:else if overview}
  {#if error}
    <div class="inline-error page-error" role="status"><span>概览刷新失败，当前显示上次成功数据：{error}</span><button type="button" on:click={onRetry}>重试</button></div>
  {/if}
        <section class="hero" aria-label="服务运行状态">
          <div class="hero-status">

			<div class="hero-status-title">
			  <span class:active={overview.scanning} class="hero-status-dot"></span>
			  <h2>{overview.scanning ? '正在扫描媒体库' : '服务运行中'}</h2>
			</div>
          </div>
          <div class="hero-meta">
			<span><small>运行时长</small><strong>{uptime(overview.uptime_seconds)}</strong></span>
			<span><small>{overview.scanning ? '本次扫描开始' : '上次扫描'}</small><strong>{formatTime(overview.counters.last_scan_at)}</strong></span>
          </div>
          <div class="hero-actions">{@render scan()}</div>
        </section>
  <div class="stat-grid">
    {#each metrics as metric (metric.label)}
      <StatCard label={metric.label} value={metric.value} hint={metric.hint} tone={metric.tone} {icon} onSelect={() => onMetric(metric.action)} />
    {/each}
  </div>
  <div class="overview-sections">
            <SectionCard title="字幕源状态">
              {#snippet actions()}
                <button class="text-button" type="button" disabled={testingProviders} on:click={onTestProviders}>{testingProviders ? '检测中…' : '检测全部'}</button>
                <button class="text-button" type="button" on:click={onOpenProviders}>管理字幕源 →</button>
              {/snippet}
              {#if !overview.provider_status.length}<div class="empty-state"><b>暂无字幕源状态</b></div>{/if}
            <div class="provider-list">
              {#each overview.provider_status as provider}
				{@const runtimeSummary = providerRuntimeSummary(provider)}
                <div class="provider-row">
                  <div class="provider-icon">{provider.kind === 'subhd' ? 'S' : provider.kind === 'assrt' ? '射' : 'O'}</div>
                  <div class="provider-name">
                    <strong>{provider.name}</strong>
					<small class="provider-summary">{provider.message}{hasTimestamp(provider.checked_at) ? ' · ' + formatTime(provider.checked_at) : ''}</small>
					{#if runtimeSummary}<small class="provider-runtime-summary">{runtimeSummary}</small>{/if}
					<div class="provider-capabilities">
						<span class:ok={hasTimestamp(provider.search_checked_at) && provider.search_healthy} class:bad={hasTimestamp(provider.search_checked_at) && !provider.search_healthy}>
							搜索：{provider.search_message || '待检测'}
						</span>
						<span class:ok={provider.auth_verified && provider.auth_healthy} class:bad={provider.auth_verified && !provider.auth_healthy} class:missing={!provider.auth_verified && !notApplicable(provider.auth_message)} class:not-applicable={notApplicable(provider.auth_message)}>
							鉴权：{provider.auth_message || '待检测'}
						</span>
						<span class:ok={provider.link_verified && provider.link_healthy} class:bad={provider.link_verified && !provider.link_healthy} class:missing={!provider.link_verified && !notApplicable(provider.link_message)} class:not-applicable={notApplicable(provider.link_message)}>
							下载链接：{provider.link_message || '待验证'}
						</span>
						<span class:ok={provider.file_verified && provider.file_healthy} class:bad={provider.file_verified && !provider.file_healthy} class:missing={!provider.file_verified && !notApplicable(provider.file_message)} class:not-applicable={notApplicable(provider.file_message)}>
							文件获取：{provider.file_message || '待验证'}
						</span>
					</div>
				  </div>
				  <span class="health-pill {provider.state || 'unchecked'}">
					{providerStateLabel(provider)}
				  </span>
                </div>
              {/each}
            </div>
            </SectionCard>

            <SectionCard title="最近任务">
              {#snippet actions()}<button class="text-button" type="button" on:click={onOpenTasks}>查看全部 →</button>{/snippet}
          {#if overview.recent_tasks.length}
            <div class="activity-list">
              {#each overview.recent_tasks as task}
                <div class="activity-row">
                  <span class="status-label {task.status}">{taskStatusLabel(task.status)}</span>
                  <div>
                    <strong>{taskTypeLabel(task.type)}</strong>
					<small>{task.message}{(task.occurrences || 1) > 1 ? ' · 影响 ' + task.occurrences + ' 个视频' : ''}</small>
                  </div>
                  <time datetime={task.started_at}>{formatTime(task.started_at)}</time>
                </div>
              {/each}
            </div>
          {:else}
            <div class="empty-state"><b>暂无任务</b><span>在运行概览点击“立即扫描”后，字幕扫描与处理记录会显示在这里；刷新媒体目录只更新索引。</span></div>
          {/if}
            </SectionCard>
  </div>
{:else}
  <section class="load-error panel">
    <div class="error-symbol" aria-hidden="true">!</div>
    <h2>运行概览加载失败</h2>
    <p>{error || '暂时无法连接 SubtitleHub 管理接口。'}</p>
    <button type="button" class="button primary" on:click={onRetry}>重新加载概览</button>
  </section>
{/if}
