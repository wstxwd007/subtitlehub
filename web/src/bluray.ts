export type DiscState = {
  container_kind?: string;
  playlist_selection_status?: string;
};
export function discActionsBlocked(item: DiscState): boolean {
  return item.container_kind === 'bluray_bdmv' && item.playlist_selection_status !== 'selected';
}
export function discStatus(item: DiscState): string {
  return ({ selected: '主影片已识别', ambiguous: '主影片版本待确认', unavailable: '播放列表损坏 / 缺失片段' } as Record<string,string>)[item.playlist_selection_status || ''] || '主影片版本待确认';
}
export function discDuration(seconds?: number): string {
  if (!seconds || seconds < 0) return '时长未知';
  const minutes = Math.round(seconds / 60);
  return minutes >= 60 ? `${Math.floor(minutes / 60)}小时${minutes % 60}分` : `${minutes}分钟`;
}
export function embeddedSubtitleLabel(stream: {index: number; codec: string; language: string; title: string; chinese: boolean}): string {
  if (stream.codec === 'hdmv_pgs_subtitle') {
    return `PGS 图像字幕 · ${stream.chinese ? '中文' : !stream.language || stream.language === 'und' ? '语言未知' : stream.language}${stream.title ? ' · ' + stream.title : ''}`;
  }
  return `内嵌 #${stream.index} ${stream.language || 'und'} ${stream.title || stream.codec}`;
}
