/** Only transient form state; never persist bootstrap codes or passwords. */
export function setupPasswordError(password: string, confirmation: string): string {
  if (Array.from(password).length < 12 || new TextEncoder().encode(password).length > 1024) {
    return '密码至少 12 个字符，最多 1024 字节';
  }
  if (password !== confirmation) return '两次输入的密码不一致';
  return '';
}

export async function submitAdminSetup(code: string, password: string, confirmation: string, request: typeof fetch = fetch): Promise<void> {
  const error = setupPasswordError(password, confirmation);
  if (error) throw new Error(error);
  if (!/^[0-9a-f]{48}$/.test(code.trim())) throw new Error('请输入日志中的 48 位激活码');
  const response = await request('/api/auth/setup', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    credentials: 'same-origin',
    body: JSON.stringify({ code: code.trim(), password, confirm_password: confirmation })
  });
  const payload = await response.json().catch(() => ({}));
  if (!response.ok || payload.ok !== true || payload.data?.initialized !== true) {
    // Do not render arbitrary response content that may contain request secrets.
    const messages: Record<number, string> = {
      400: '初始化请求无效，请检查密码',
      401: '激活码无效，请检查容器最新日志',
      403: '请求来源被拒绝，请使用 SubtitleHub 的正常访问地址',
      409: '初始化不可用，请刷新页面；如未设置密码，请在本地重启容器',
      500: '初始化保存失败，请检查数据目录权限'
    };
    throw new Error(messages[response.status] || '初始化失败，请刷新页面并检查容器日志');
  }
}
