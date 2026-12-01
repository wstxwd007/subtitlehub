<script lang="ts">
 export let initialized = false;
 export let error = '';
 export let onAuthenticated: (csrfToken: string) => void;
 let password = '';
 let busy = false;
 let loginError = '';

 async function login() {
  if (!password || busy) return;
  busy = true;
  loginError = '';
  try {
   const response = await fetch('/api/auth/login', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    credentials: 'same-origin',
    body: JSON.stringify({ password })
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
  <h1 id="auth-title">SubtitleHub 管理员登录</h1>
  {#if error}
   <p class="auth-error" role="alert">{error}</p>
  {:else if !initialized}
   <p class="auth-description">管理员账户尚未初始化。为防止网络访问者抢占账户，请在 QNAP 本地终端执行容器管理员命令，然后刷新本页面。命令必须以应用配置的 PUID/PGID 运行（默认 1000:1000），以确保凭据文件归服务进程所有。</p>
   <p class="auth-command"><code>/usr/local/bin/subtitlehub admin init</code></p>
  {:else}
   <form on:submit|preventDefault={login}>
    <label for="admin-password">管理员密码</label>
    <input id="admin-password" type="password" autocomplete="current-password" bind:value={password} required autofocus />
    {#if loginError}<p class="auth-error" role="alert">{loginError}</p>{/if}
    <button class="auth-submit" type="submit" disabled={busy || !password}>{busy ? '正在验证…' : '登录'}</button>
   </form>
  {/if}
  <p class="auth-footnote">会话由服务端验证；此浏览器不会保存管理员密码。</p>
 </section>
</div>

<style>
 .auth-overlay{position:fixed;inset:0;z-index:10000;display:grid;place-items:center;padding:24px;background:var(--surface,#10151f);color:var(--text,#f4f6fa)}
 .auth-panel{width:min(100%,420px);padding:36px;border:1px solid var(--border,#303846);border-radius:20px;background:var(--panel,#171e2a);box-shadow:0 24px 80px #0005}
 .auth-mark{display:grid;place-items:center;width:48px;height:48px;margin-bottom:24px;border-radius:14px;background:var(--accent,#4263eb);color:white;font-size:25px;font-weight:800}
 .eyebrow{margin:0 0 8px;color:var(--muted,#98a2b3);font-size:11px;letter-spacing:.16em}
 h1{margin:0 0 24px;font-size:24px}
 label{display:block;margin-bottom:8px;font-size:13px}
 input{box-sizing:border-box;width:100%;padding:13px 14px;border:1px solid var(--border,#394353);border-radius:10px;background:var(--surface,#10151f);color:inherit;font:inherit}
 .auth-submit{width:100%;margin-top:18px;padding:13px;border:0;border-radius:10px;background:var(--accent,#4263eb);color:white;font:inherit;font-weight:700;cursor:pointer}
 .auth-submit:disabled{opacity:.55;cursor:not-allowed}
 .auth-description,.auth-footnote{color:var(--muted,#98a2b3);font-size:13px;line-height:1.7}
 .auth-command{padding:12px;border-radius:8px;background:var(--surface,#10151f);font-size:13px}
 .auth-error{color:#e87979;font-size:13px;line-height:1.6}
 .auth-footnote{margin:22px 0 0;font-size:11px}
</style>
