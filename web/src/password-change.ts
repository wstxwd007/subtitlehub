import { setupPasswordError } from './auth-setup.ts';

export function passwordChangeError(current: string, password: string, confirmation: string): string {
  if (!current || new TextEncoder().encode(current).length > 1024) return '请输入有效的当前密码';
  return setupPasswordError(password, confirmation);
}

export async function submitPasswordChange(current: string, password: string, confirmation: string, csrfToken: string, request: typeof fetch = fetch): Promise<void> {
  const validation = passwordChangeError(current, password, confirmation);
  if (validation) throw new Error(validation);
  if (!csrfToken) throw new Error('登录已失效，请重新登录');
  const response = await request('/api/auth/password', {
    method: 'POST',
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrfToken },
    body: JSON.stringify({ current_password: current, password, confirm_password: confirmation })
  });
  const payload = await response.json().catch(() => ({}));
  if (!response.ok || payload.ok !== true || payload.data?.authenticated !== false) {
    const messages: Record<number, string> = {
      400: '密码请求无效，请检查三个输入框',
      401: '登录已失效，请刷新页面后重新登录',
      403: '请求验证失败，请刷新页面后重试',
      422: '当前密码错误，请重新输入',
      429: '尝试次数过多，请稍后重试（最多等待 15 分钟）',
      500: '密码保存失败，请检查服务状态'
    };
    throw new Error(messages[response.status] || '密码修改结果未确认，请重新登录检查');
  }
}
