<script lang="ts">
 export let initialized = false;
 export let ready = false;
 export let setupAvailable = false;
 export let onInitialized: () => void;
 import { submitAdminSetup, setupPasswordError } from './auth-setup';
 let code = '';
 let confirmation = '';
 export let error = '';
 export let onAuthenticated: (csrfToken: string) => void;
 let password = '';
 let remember = true;
 let busy = false;
 let loginError = '';
 $: if (initialized) { code = ''; confirmation = ''; }

 function focusLogin(node: HTMLInputElement) {
  queueMicrotask(() => {
   if (node.isConnected && !matchMedia('(pointer: coarse)').matches && document.activeElement === document.body) {
    node.focus({ preventScroll: true });
   }
  });
 }

 async function setup() {
  if (busy || !setupAvailable) return;
  loginError = '';
  const validation = setupPasswordError(password, confirmation);
  if (validation) { loginError = validation; return; }
  busy = true;
  try {
   await submitAdminSetup(code, password, confirmation);
   code = ''; password = ''; confirmation = '';
   onInitialized();
  } catch (cause) {
   loginError = cause instanceof Error ? cause.message : '初始化失败';
  } finally { busy = false; }
 }

 async function login() {
  if (!password || busy) return;
  busy = true;
  loginError = '';
  try {
   const response = await fetch('/api/auth/login', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    credentials: 'same-origin',
    body: JSON.stringify({ password, remember })
   });
   const payload = await response.json().catch(() => ({}));
   if (!response.ok || payload.ok === false) {
    throw new Error(payload.error || '登录失败，请检查密码或稍后重试');
   }
   password = '';
   onAuthenticated(typeof payload.data?.csrf_token === 'string' ? payload.data.csrf_token : '');
  } catch (cause) {
   loginError = cause instanceof Error ? cause.message : '登录失败';
  } finally {
   busy = false;
  }
 }
</script>

<div class="auth-overlay">
 <section class="auth-panel" aria-labelledby="auth-title">
  <div class="auth-mark">S</div>
  <p class="eyebrow">SUBTITLE OPERATIONS</p>
  <h1 id="auth-title">{ready && !initialized && !error ? 'SubtitleHub 首次初始化' : 'SubtitleHub 管理员登录'}</h1>
  {#if error}
   <p class="auth-error" role="alert">{error}</p>
  {:else if !ready}
   <p class="auth-description" role="status">正在读取认证状态…</p>
  {:else if !initialized}
   {#if setupAvailable}
    <p class="auth-description">在 Portainer 的容器日志（Logs）中找到最新的 <code>SUBTITLEHUB_SETUP_CODE</code>，复制等号后的 48 位激活码。有效期 30 分钟，初始化成功后立即失效。</p>
    <form on:submit|preventDefault={setup}>
     <label for="setup-code">一次性激活码</label>
     <input id="setup-code" type="password" autocomplete="off" spellcheck={false} bind:value={code} required maxlength={48} />
     <label for="setup-password">管理员密码（至少 12 个字符）</label>
     <input id="setup-password" type="password" autocomplete="new-password" bind:value={password} required />
     <label for="setup-confirmation">确认密码</label>
     <input id="setup-confirmation" type="password" autocomplete="new-password" bind:value={confirmation} required />
     {#if loginError}<p class="auth-error" role="alert">{loginError}</p>{/if}
     <button class="auth-submit" type="submit" disabled={busy || !code || !password || !confirmation}>{busy ? '正在初始化…' : '初始化管理员'}</button>
    </form>
   {:else}
    <p class="auth-description">网页初始化暂不可用。若激活码过期或尝试次数用尽，请在 Portainer 重启容器，查看最新日志并刷新页面。也可以使用本地 CLI。</p>
   {/if}
   <p class="auth-description">请仅在可信局域网或 HTTPS 下操作，不要公开激活码或容器日志。</p>
   <details><summary>本地 CLI 备用方式</summary><p class="auth-command"><code>/usr/local/bin/subtitlehub admin init</code></p><p class="auth-description">以实际 PUID/PGID 执行，完成后重启容器。</p></details>
  {:else}
   <form on:submit|preventDefault={login}>
    <input class="sr-only-username" type="text" name="username" value="admin" autocomplete="username" readonly tabindex="-1" aria-hidden="true" />
    <label for="admin-password">管理员密码</label>
    <input id="admin-password" type="password" autocomplete="current-password" bind:value={password} required use:focusLogin />
    <label class="auth-remember">
     <input type="checkbox" bind:checked={remember} />
     <span>保持登录 30 天（重启容器不失效）</span>
    </label>
    {#if loginError}<p class="auth-error" role="alert">{loginError}</p>{/if}
    <button class="auth-submit" type="submit" disabled={busy || !password}>{busy ? '正在验证…' : '登录'}</button>
   </form>
  {/if}
  <p class="auth-footnote">会话由服务端验证；此浏览器不会保存管理员密码。</p>
 </section>
</div>

<style>
 .auth-overlay{overflow:auto;position:fixed;inset:0;z-index:10000;display:flex;justify-content:center;align-items:flex-start;padding:24px;background:var(--surface,#10151f);color:var(--text,#f4f6fa)}
 .auth-panel{margin:auto;box-sizing:border-box;width:min(100%,420px);padding:36px;border:1px solid var(--border,#303846);border-radius:20px;background:var(--panel,#171e2a);box-shadow:0 24px 80px #0005}
 .auth-mark{display:grid;place-items:center;width:48px;height:48px;margin-bottom:24px;border-radius:14px;background:var(--accent,#4263eb);color:white;font-size:25px;font-weight:800}
 .eyebrow{margin:0 0 8px;color:var(--muted,#98a2b3);font-size:11px;letter-spacing:.16em}
 h1{margin:0 0 24px;font-size:24px}
 label{display:block;margin-bottom:8px;font-size:13px}
 input:not([type="checkbox"]){box-sizing:border-box;width:100%;padding:13px 14px;border:1px solid var(--border,#394353);border-radius:10px;background:var(--surface,#10151f);color:inherit;font:inherit}
 input:not([type="checkbox"]) + label:not(.auth-remember){margin-top:14px}
 .sr-only-username{position:absolute;width:1px;height:1px;padding:0;margin:-1px;overflow:hidden;clip:rect(0,0,0,0);white-space:nowrap;border:0}
 .auth-remember{display:flex;align-items:center;gap:8px;margin:14px 0 0;color:var(--muted,#98a2b3);font-size:13px;cursor:pointer;user-select:none}
 .auth-remember input{width:16px;height:16px;margin:0;accent-color:var(--accent,#4263eb);cursor:pointer}
 details{font-size:13px;margin-top:12px}
 .auth-submit{width:100%;min-height:var(--touch-target);margin-top:18px;padding:13px;border:0;border-radius:10px;background:var(--accent,#4263eb);color:white;font:inherit;font-weight:700;cursor:pointer}
 .auth-submit:disabled{opacity:.55;cursor:not-allowed}
 .auth-description,.auth-footnote{color:var(--muted,#98a2b3);font-size:13px;line-height:1.7}
 .auth-command{padding:12px;border-radius:8px;background:var(--surface,#10151f);font-size:13px}
 .auth-error{color:#e87979;font-size:13px;line-height:1.6}
 .auth-footnote{margin:22px 0 0;font-size:11px}
</style>
