<script lang="ts">
  import { tick } from 'svelte';
  import { DEFAULT_VIEW, DENSITIES, THEMES, ZOOM_LEVELS, type ViewPreferences } from '../display-preferences';
  import type { ServiceStatus, ShellAlert } from '../shell-status';

  export let preferences: ViewPreferences;
  export let onPreferences: (value: ViewPreferences) => void;
  export let status: ServiceStatus;
  export let checkedAt: string;
  export let alerts: ShellAlert[];
  export let diagnostics: { frontendVersion: string; frontendBundle: string; serverVersion?: string; serverBundle?: string };
  export let onOverview: () => void;
  export let onNotice: (target: ShellAlert['target']) => void;
  export let onAccount: () => void;
  export let onPassword: () => void;
  export let onLogout: () => void;

  type Panel = 'status' | 'theme' | 'alerts' | 'account' | 'preferences' | 'about';
  const titles: Record<Panel, string> = {
    status: '服务状态', theme: '主题', alerts: '当前运行异常',
    account: '管理员账户', preferences: '界面偏好', about: '关于 SubtitleHub'
  };
  let active: Panel | null = null;
  let opener: HTMLElement | null = null;
  let controls: HTMLDivElement;
  let panel: HTMLElement;
  let browserDetails: { viewport: string; pointer: string; reduced: boolean; transition: string } | null = null;
  $: themeLabel = THEMES.find(option => option.value === preferences.theme)?.label;

  function inspectDisplay() {
    const shell = controls.closest('.app-shell');
    const style = shell && getComputedStyle(shell);
    browserDetails = {
      viewport: innerWidth + ' × ' + innerHeight + ' CSS px',
      pointer: matchMedia('(pointer: coarse)').matches ? '触屏优先' : '精确指针',
      reduced: matchMedia('(prefers-reduced-motion: reduce)').matches,
      transition: style ? style.transitionProperty + ' · ' + style.transitionDuration : '未知'
    };
  }

  async function open(next: Panel, trigger?: HTMLElement) {
    if (trigger && active === next && opener === trigger) {
      await dismiss();
      return;
    }
    if (trigger) opener = trigger;
    active = next;
    if (next === 'about') inspectDisplay();
    await tick();
    panel?.querySelector<HTMLElement>('[data-panel-start]')?.focus({ preventScroll: true });
  }

  export function openAbout(trigger: HTMLElement) {
    void open('about', trigger);
  }

  async function dismiss(restore = true) {
    const trigger = opener;
    opener = null;
    active = null;
    if (restore && trigger?.isConnected) {
      await tick();
      trigger.focus({ preventScroll: true });
    }
  }

  function onOutside(event: MouseEvent) {
    if (!active) return;
    const path = event.composedPath();
    if (!path.includes(controls) && !(opener && path.includes(opener))) void dismiss();
  }

  function onKey(event: KeyboardEvent) {
    if (active && event.key === 'Escape') {
      event.preventDefault();
      void dismiss();
    }
  }

  function choose(action: () => void) {
    void dismiss();
    action();
  }

  function setPreference<K extends keyof ViewPreferences>(key: K, value: ViewPreferences[K]) {
    onPreferences({ ...preferences, [key]: value });
  }
</script>

<svelte:window on:click={onOutside} on:keydown={onKey} />

<div class="workspace-controls" aria-label="全局控制" bind:this={controls}>
  <button type="button" class="icon-button service-control" aria-label={'服务状态：' + status.label} title={status.label}
    aria-expanded={active === 'status'} aria-controls={active === 'status' ? 'global-control-panel' : undefined}
    on:click={event => open('status', event.currentTarget)}>
    <span class={'service-dot ' + status.tone} aria-hidden="true"></span>
    <span class="service-control-label" aria-hidden="true">{status.label}</span>
  </button>
  <button type="button" class="icon-button" aria-label={'切换主题，当前：' + themeLabel} title="主题"
    aria-expanded={active === 'theme'} aria-controls={active === 'theme' ? 'global-control-panel' : undefined}
    on:click={event => open('theme', event.currentTarget)}>
    <svg class="navigation-icon" aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round">
      {#if preferences.theme === 'dark'}<path d="M20.5 14.5A8.7 8.7 0 0 1 9.5 3.5a9 9 0 1 0 11 11Z"/>
      {:else if preferences.theme === 'light'}<circle cx="12" cy="12" r="4"/><path d="M12 2v2m0 16v2M2 12h2m16 0h2M5 5l2 2m10 10 2 2m0-14-2 2M7 17l-2 2"/>
      {:else}<circle cx="12" cy="12" r="8"/><path fill="currentColor" stroke="none" d="M12 4a8 8 0 0 1 0 16Z"/>
      {/if}
    </svg>
  </button>
  {#if alerts.length}
    <button type="button" class="icon-button notice-control" aria-label="当前运行异常" title="当前运行异常"
      aria-expanded={active === 'alerts'} aria-controls={active === 'alerts' ? 'global-control-panel' : undefined}
      on:click={event => open('alerts', event.currentTarget)}>
      <svg class="navigation-icon" aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round">
        <path d="M18 8a6 6 0 0 0-12 0c0 6-3 7-3 9h18c0-2-3-3-3-9m-8 12a2 2 0 0 0 4 0"/>
      </svg>
    </button>
  {/if}
  <button type="button" class="icon-button" aria-label="管理员账户" title="管理员账户"
    aria-expanded={active === 'account' || active === 'preferences' || active === 'about'}
    aria-controls={active === 'account' || active === 'preferences' || active === 'about' ? 'global-control-panel' : undefined}
    on:click={event => open('account', event.currentTarget)}>
    <svg class="navigation-icon" aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round">
      <circle cx="12" cy="8" r="3.5"/><path d="M5 20v-2a5 5 0 0 1 5-5h4a5 5 0 0 1 5 5v2"/>
    </svg>
  </button>

  {#if active}
    <div class="global-control-panel" role="dialog" aria-labelledby="global-control-title" id="global-control-panel" bind:this={panel}>
      <div class="global-panel-heading">
        {#if active === 'preferences' || (active === 'about' && opener?.closest('.workspace-controls'))}
          <button type="button" class="icon-button" aria-label="返回账户菜单" on:click={() => open('account')}>‹</button>
        {/if}
        <h2 id="global-control-title" tabindex="-1" data-panel-start>{titles[active]}</h2>
        <button type="button" class="icon-button" aria-label="关闭面板" on:click={() => dismiss()}>×</button>
      </div>
      {#if active === 'status'}
        <p class="global-status-detail"><span class={'service-dot ' + status.tone} aria-hidden="true"></span>{status.label}</p>
        {#if checkedAt}<p>最近一次响应 {checkedAt}</p>{/if}
        <p>状态基于概览接口的响应和扫描标志。</p>
        <button class="button secondary" type="button" on:click={() => choose(onOverview)}>查看运行概览</button>
      {:else if active === 'theme'}
        <div class="global-menu-list">
          {#each THEMES as option}
            <button type="button" aria-pressed={preferences.theme === option.value}
              on:click={() => { setPreference('theme', option.value); void dismiss(); }}>{option.label}</button>
          {/each}
        </div>
      {:else if active === 'alerts'}
        {#if alerts.length}
          <div class="global-menu-list">
            {#each alerts as alert (alert.id)}
              <button type="button" on:click={() => choose(() => onNotice(alert.target))}>
                <span class={'service-dot ' + alert.severity} aria-hidden="true"></span>
                <span>{alert.title}{#if alert.time}<small>{alert.time}</small>{/if}</span>
              </button>
            {/each}
          </div>
        {:else}
          <p>当前没有可确认的运行异常。</p>
        {/if}
      {:else if active === 'account'}
        <div class="global-menu-list">
          <button type="button" on:click={() => choose(onAccount)}>账户与安全</button>
          <button type="button" on:click={() => choose(onPassword)}>修改密码</button>
          <button type="button" on:click={() => open('preferences')}>界面偏好 <span aria-hidden="true">›</span></button>
          <button type="button" on:click={() => open('about')}>关于 SubtitleHub</button>
          <button type="button" class="global-danger" on:click={() => choose(onLogout)}>退出登录</button>
        </div>
      {:else if active === 'preferences'}
        <div class="view-preferences">
          <label>主题
            <select value={preferences.theme} on:change={event => setPreference('theme', event.currentTarget.value as ViewPreferences['theme'])}>
              {#each THEMES as option}<option value={option.value}>{option.label}</option>{/each}
            </select>
          </label>
          <label>应用内缩放
            <select value={preferences.zoom} on:change={event => setPreference('zoom', Number(event.currentTarget.value) as ViewPreferences['zoom'])}>
              {#each ZOOM_LEVELS as value}<option {value}>{value}%</option>{/each}
            </select>
          </label>
          <label>显示密度
            <select value={preferences.density} on:change={event => setPreference('density', event.currentTarget.value as ViewPreferences['density'])}>
              {#each DENSITIES as option}<option value={option.value}>{option.label}</option>{/each}
            </select>
          </label>
          <label>侧栏
            <select value={preferences.sidebar} on:change={event => setPreference('sidebar', event.currentTarget.value as ViewPreferences['sidebar'])}>
              <option value="auto">自动适应</option>
              <option value="expanded">有空间时展开</option>
              <option value="collapsed">保持折叠</option>
            </select>
          </label>
          <p>仅保存在此浏览器。浏览器原生缩放可独立使用。</p>
          <button class="button secondary" type="button" on:click={() => onPreferences({ ...DEFAULT_VIEW })}>重置显示偏好</button>
        </div>
      {:else}
        <dl class="about-details">
          <dt>服务版本</dt><dd>{diagnostics.serverVersion || '尚未取得'}</dd>
          <dt>前端版本</dt><dd>{diagnostics.frontendVersion}</dd>
          <dt>服务资源</dt><dd>{diagnostics.serverBundle || '未提供'}</dd>
          <dt>前端资源</dt><dd>{diagnostics.frontendBundle || '未提供'}</dd>
          {#if browserDetails}
            <dt>视口</dt><dd>{browserDetails.viewport}</dd>
            <dt>输入方式</dt><dd>{browserDetails.pointer}</dd>
            <dt>系统减少动态效果</dt><dd>{browserDetails.reduced ? '已开启' : '未开启'}</dd>
            <dt>侧栏过渡</dt><dd>{browserDetails.transition}</dd>
          {/if}
        </dl>
      {/if}
    </div>
  {/if}
</div>
