export function formatTime(value?: string) {
    if (!value || value.startsWith('0001-')) return '尚未运行';
    const date = new Date(value);
    if (!Number.isFinite(date.getTime())) return '时间未知';
    return new Intl.DateTimeFormat('zh-CN', {
      timeZone: 'Asia/Shanghai',
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit'
    }).format(date);
  }

export function hasTimestamp(value?: string): boolean {
  return Boolean(value && !value.startsWith('0001-'));
}
