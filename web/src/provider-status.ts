export type ProviderTestStatus = {
  name: string;
  state: 'healthy' | 'degraded' | 'unavailable' | 'unchecked' | 'unconfigured' | 'disabled';
  message: string;
  search_healthy: boolean;
  search_message: string;
  download_healthy: boolean;
  download_verified: boolean;
  last_success_at?: string;
  last_failure_at?: string;
  failure_since?: string;
  retry_at?: string;
  consecutive_failures?: number;
};

export type ProviderTestNotice = {
  message: string;
  kind: 'success' | 'error';
};

export function providerTestNotice(status: ProviderTestStatus): ProviderTestNotice {
  if (status.state === 'healthy') {
    return { message: `${status.name} 检测正常`, kind: 'success' };
  }
  if (status.state === 'unchecked') {
    return { message: withProviderName(status.name, status.message), kind: 'success' };
  }
  if (!status.search_healthy && status.search_message.trim()) {
    return { message: withProviderName(status.name, status.search_message), kind: 'error' };
  }
  if (status.search_healthy && !status.download_verified) {
    return { message: withProviderName(status.name, status.message), kind: 'success' };
  }
  return { message: withProviderName(status.name, status.message), kind: 'error' };
}

export function providerRuntimeSummary(status: ProviderTestStatus, now = new Date()): string {
  if (status.state === 'healthy' || !status.failure_since) return '';
  const failureSince = parseTimestamp(status.failure_since);
  if (!failureSince) return '';
  const parts = [`故障持续 ${formatElapsed(now.getTime() - failureSince.getTime())}`];
  const retryAt = parseTimestamp(status.retry_at);
  if (retryAt && retryAt.getTime() > now.getTime()) {
    const retryMinutes = Math.max(1, Math.ceil((retryAt.getTime() - now.getTime()) / 60000));
    parts.push(`约 ${retryMinutes} 分钟后自动重试`);
  }
  return parts.join(' · ');
}

function parseTimestamp(value?: string): Date | null {
  if (!value || value.startsWith('0001-')) return null;
  const parsed = new Date(value);
  return Number.isNaN(parsed.getTime()) ? null : parsed;
}

function formatElapsed(milliseconds: number): string {
  const minutes = Math.max(1, Math.floor(Math.max(0, milliseconds) / 60000));
  if (minutes < 60) return `${minutes} 分钟`;
  const hours = Math.floor(minutes / 60);
  const remainingMinutes = minutes % 60;
  return remainingMinutes ? `${hours} 小时 ${remainingMinutes} 分钟` : `${hours} 小时`;
}

function withProviderName(name: string, rawDetail: string): string {
  let detail = rawDetail.trim();
  if (detail.startsWith(name)) detail = detail.slice(name.length).trim();
  return detail ? `${name}：${detail}` : name;
}
