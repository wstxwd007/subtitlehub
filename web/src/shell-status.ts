import type { ProviderStatus } from './workspace-model';

export type StatusTone = 'neutral' | 'connected' | 'busy' | 'warning' | 'error';
export type ServiceStatus = { label: string; tone: StatusTone };
export type ShellAlert = { id: string; title: string; time?: string; severity: 'warning' | 'error'; target: 'providers' | 'library' };

export function serviceStatus(loading: boolean, connectedAt: number | null, error: string, scanning: boolean, expired = false): ServiceStatus {
  if (error || expired) return connectedAt !== null ? { label: '数据已过期', tone: 'warning' } : { label: '连接失败', tone: 'error' };
  if (connectedAt) return scanning ? { label: '扫描中', tone: 'busy' } : { label: '服务可达', tone: 'connected' };
  return loading ? { label: '读取服务状态', tone: 'neutral' } : { label: '状态未知', tone: 'neutral' };
}

export function currentShellAlerts(providers: ProviderStatus[], libraryError: boolean): ShellAlert[] {
  const alerts = new Map<string, ShellAlert>();
  for (const provider of providers) {
    if (provider.state !== 'unavailable' && provider.state !== 'degraded') continue;
    if (!provider.failure_since && !provider.last_failure_at && !provider.consecutive_failures) continue;
    alerts.set(provider.id, {
      id: provider.id, title: provider.name + (provider.state === 'unavailable' ? ' 暂时不可用' : ' 部分异常'),
      time: provider.last_failure_at || provider.failure_since, target: 'providers',
      severity: provider.state === 'unavailable' ? 'error' : 'warning'
    });
  }
  if (libraryError) alerts.set('library', { id: 'library', title: '媒体索引状态异常', target: 'library', severity: 'warning' });
  return [...alerts.values()].sort((a, b) => {
    if (a.severity !== b.severity) return a.severity === 'error' ? -1 : 1;
    return (b.time || '').localeCompare(a.time || '');
  });
}
