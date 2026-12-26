import { normalizeArray } from './admin-state.ts';

export type TaskStatus = 'running' | 'success' | 'partial' | 'failed';

export type TaskSummary = {
  indexed?: number;
  processed?: number;
  manual_only?: number;
  external_chinese?: number;
  embedded_chinese?: number;
  missing?: number;
  deferred?: number;
  ignored?: number;
  matched?: number;
  downloaded?: number;
  failed?: number;
  uploaded?: number;
  unmatched?: number;
};

export type TaskSummaryMetric = { label: string; value: number };

export function newestTasksFirst<T extends { started_at: string }>(items: T[]): T[] {
  return [...items].sort((first, second) => (Date.parse(second.started_at) || 0) - (Date.parse(first.started_at) || 0));
}

export function newestDownloadsFirst<T extends { created_at: string }>(items: T[]): T[] {
  return [...items].sort((first, second) => (Date.parse(second.created_at) || 0) - (Date.parse(first.created_at) || 0));
}

const summaryKeys: Array<keyof TaskSummary> = [
  'indexed', 'processed', 'manual_only', 'external_chinese', 'embedded_chinese',
  'missing', 'deferred', 'ignored', 'matched', 'downloaded', 'failed', 'uploaded', 'unmatched'
];

function objectValue(value: unknown): Record<string, unknown> | null {
  return value && typeof value === 'object' && !Array.isArray(value)
    ? value as Record<string, unknown>
    : null;
}

function normalizeSummary(value: unknown): TaskSummary | undefined {
  const source = objectValue(value);
  if (!source) return undefined;
  const summary: TaskSummary = {};
  for (const key of summaryKeys) {
    const value = source[key];
    if (typeof value === 'number' && Number.isFinite(value)) summary[key] = value;
  }
  return summary;
}

// Normalize complete records at the API boundary. Old databases may omit new
// fields and an old server may encode nil slices as null; neither is allowed to
// break a table, card or details disclosure in the view layer.
export function normalizeTaskRecords<T extends { targets?: unknown; summary?: unknown }>(value: unknown): T[] {
  return normalizeArray<unknown>(value).flatMap((item, index) => {
    const source = objectValue(item);
    if (!source) return [];
    const summary = normalizeSummary(source.summary);
    return [{
      ...source,
      id: typeof source.id === 'string' && source.id ? source.id : `invalid-task-${index}`,
      type: typeof source.type === 'string' ? source.type : 'unknown',
      status: typeof source.status === 'string' ? source.status : 'failed',
      target: typeof source.target === 'string' ? source.target : '',
      message: typeof source.message === 'string' ? source.message : '任务记录字段不完整',
      started_at: typeof source.started_at === 'string' ? source.started_at : '',
      targets: normalizeArray<unknown>(source.targets).filter((target): target is string => typeof target === 'string'),
      match_grade_reasons: normalizeArray<unknown>(source.match_grade_reasons).filter((reason): reason is string => typeof reason === 'string'),
      ...(summary ? { summary } : {})
    } as unknown as T];
  });
}

export function normalizeDownloadRecords<T>(value: unknown): T[] {
  return normalizeArray<unknown>(value).flatMap((item, index) => {
    const source = objectValue(item);
    if (!source) return [];
    return [{
      ...source,
      id: typeof source.id === 'string' && source.id ? source.id : `invalid-download-${index}`,
      name: typeof source.name === 'string' ? source.name : '字幕记录字段不完整',
      provider: typeof source.provider === 'string' ? source.provider : '',
      client: typeof source.client === 'string' ? source.client : '',
      created_at: typeof source.created_at === 'string' ? source.created_at : ''
    } as T];
  });
}

export function taskTypeLabel(type: string) {
  return ({
    scan: '字幕扫描',
    download: '自动字幕下载',
    'media-download': '手动字幕下载',
    upload: '本地字幕上传',
    'subtitle-delete': '字幕删除',
    'media-refresh': '媒体目录刷新'
  } as Record<string, string>)[type] || '其他任务';
}

export function taskStatusLabel(status: string) {
  return ({ running: '进行中', success: '成功', partial: '部分完成', failed: '失败' } as Record<string, string>)[status] || status;
}

export function taskSummaryMetrics(type: string, summary?: TaskSummary): TaskSummaryMetric[] {
  if (!summary) return [];
  const metric = (label: string, key: keyof TaskSummary): TaskSummaryMetric => ({ label, value: summary[key] || 0 });
  if (type === 'scan') {
    return [
      metric('索引', 'indexed'), metric('实际处理', 'processed'), metric('仅手动', 'manual_only'),
      metric('外挂中文', 'external_chinese'), metric('内嵌中文', 'embedded_chinese'), metric('缺少字幕', 'missing'),
      metric('延后重试', 'deferred'), metric('已忽略', 'ignored'), metric('匹配', 'matched'),
      metric('下载', 'downloaded'), metric('失败', 'failed')
    ];
  }
  if (type === 'upload') {
    return [metric('成功上传', 'uploaded'), metric('失败', 'failed'), metric('未匹配', 'unmatched')];
  }
  return [];
}

export function taskTargetPaths(task: { target?: string; targets?: string[] }) {
  const paths = normalizeArray<string>(task.targets).filter(Boolean);
  if (paths.length) return paths;
  return task.target ? [task.target] : [];
}

export function shortTaskTarget(task: { type: string; target?: string; targets?: string[] }) {
  const paths = taskTargetPaths(task);
  if (task.type === 'scan') return `范围：${paths.length || (task.target ? 1 : 0)} 个媒体目录`;
  const target = task.target || paths[0] || '';
  return target.split(/[\\/]/).filter(Boolean).pop() || '未记录目标';
}
