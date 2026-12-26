<script lang="ts">
  import { passwordChangeError, submitPasswordChange } from './password-change';
  export let csrfToken: string;
  export let onSuccess: () => void;
  export let onCancel: () => void;
  let current = '';
  let password = '';
  let confirmation = '';
  let busy = false;
  let error = '';

  function cancel() {
    current = password = confirmation = error = '';
    onCancel();
  }

  async function submit() {
    if (busy) return;
    error = passwordChangeError(current, password, confirmation);
    if (error) return;
    busy = true;
    try {
      await submitPasswordChange(current, password, confirmation, csrfToken);
      current = password = confirmation = error = '';
      onSuccess();
    } catch (cause) {
      current = password = confirmation = '';
      error = cause instanceof TypeError ? '连接中断，密码修改结果未确认，请重新登录检查' : cause instanceof Error ? cause.message : '密码修改失败';
    } finally {
      busy = false;
    }
  }
</script>

<form class="password-change-form" aria-label="修改管理员密码" on:submit|preventDefault={submit}>
  <input class="sr-only-username" type="text" name="username" value="admin" autocomplete="username" readonly tabindex="-1" aria-hidden="true" />
  <label for="change-current-password"><span>当前密码</span></label>
  <input id="change-current-password" type="password" autocomplete="current-password" bind:value={current} required disabled={busy} />
  <label for="change-new-password"><span>新密码（至少 12 个字符）</span></label>
  <input id="change-new-password" type="password" autocomplete="new-password" bind:value={password} required disabled={busy} />
  <label for="change-confirm-password"><span>确认新密码</span></label>
  <input id="change-confirm-password" type="password" autocomplete="new-password" bind:value={confirmation} required disabled={busy} />
  <p class="password-hint">修改成功后所有登录会话将失效，请使用新密码重新登录。请在可信局域网或 HTTPS 下操作。</p>
  {#if error}<p class="inline-error" role="alert">{error}</p>{/if}
  <div class="account-security-actions">
    <button class="button primary" type="submit" disabled={busy || !current || !password || !confirmation}>{busy ? '正在保存…' : '确认修改'}</button>
    <button class="button secondary" type="button" disabled={busy} on:click={cancel}>取消</button>
  </div>
</form>

<style>
  .password-change-form {display:grid;grid-template-columns:minmax(0,1fr);gap:8px;max-width:420px;margin-top:20px;min-width:0;}
  label {margin-top:6px;}
  label > span {margin-bottom:0;font-size:12px;}
  input {box-sizing:border-box;min-width:0;height:44px;font-size:16px;}
  .password-hint {color:var(--muted);font-size:12px;line-height:1.6;margin:4px 0;overflow-wrap:anywhere;}
  .inline-error {margin:0;}
  .account-security-actions {margin-top:4px;}
  .sr-only-username {position:absolute;width:1px;height:1px;padding:0;margin:-1px;overflow:hidden;clip:rect(0,0,0,0);white-space:nowrap;border:0;}
</style>
