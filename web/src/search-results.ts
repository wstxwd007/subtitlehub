export type MatchGrade = 's' | 'a' | 'b' | 'c';
export type CandidateGrade = MatchGrade | 'reject';
export type ReleaseLevel = 'exact' | 'good' | 'compatible' | 'unknown' | 'mixed' | 'conflict';
export type SearchResultConfidence = 'match' | 'low' | 'conflict';
export type ConfidenceResult = {
  score?: number;
  match_grade?: CandidateGrade;
  release_fit_level?: ReleaseLevel;
  identity_fit?: { strong_conflict?: boolean };
};
export type RankedResult<T> = { result: T; rank: number };
const ranks: Record<CandidateGrade, number> = { s: 4, a: 3, b: 2, c: 1, reject: 0 };

export function normalizedGrade(value: unknown): CandidateGrade | undefined {
  return typeof value === 'string' && Object.hasOwn(ranks, value) ? value as CandidateGrade : undefined;
}
export function minimumGrade(value: unknown): MatchGrade {
  const grade = normalizedGrade(value);
  return grade && grade !== 'reject' ? grade : 'a';
}
export function hasStrongIdentityConflict(result: ConfidenceResult): boolean {
  return result.match_grade === 'reject' || result.identity_fit?.strong_conflict === true;
}
export function meetsGrade(grade: CandidateGrade, minimum: MatchGrade): boolean {
  return grade !== 'reject' && ranks[grade] >= ranks[minimum];
}
export function searchResultConfidence(result: ConfidenceResult, minimum: MatchGrade, legacyMinimumScore = 70): SearchResultConfidence {
  if (hasStrongIdentityConflict(result)) return 'conflict';
  if (result.match_grade) return meetsGrade(result.match_grade, minimum) ? 'match' : 'low';
  // Only legacy responses lack grade; do not invent one from their score.
  return (result.score || 0) >= legacyMinimumScore ? 'match' : 'low';
}
export function searchResultStatusLabel(result: ConfidenceResult): string {
  if (hasStrongIdentityConflict(result)) return '身份冲突';
  switch (result.match_grade) {
    case 's': return '高置信匹配';
    case 'a': return '可靠匹配';
    case 'b': return '建议人工确认';
    case 'c': return '弱候选';
    default: return result.score ? `历史评分 ${result.score}` : '证据不足';
  }
}
export function releaseFitStatusLabel(level?: string): string {
  return ({ exact: '高度适配', good: '适配良好', compatible: '基本兼容',
    unknown: '片源信息不足', mixed: '存在片源差异', conflict: '明确版本冲突'
  } as Record<string,string>)[level || ''] || '片源信息不足';
}
export function groupSearchResults<T extends ConfidenceResult>(results: T[], minimum: MatchGrade, legacyMinimumScore = 70) {
  const qualified: RankedResult<T>[] = [];
  const lowConfidence: RankedResult<T>[] = [];
  results.forEach((result,index) => {
    const entry = { result, rank: index+1 };
    (searchResultConfidence(result,minimum,legacyMinimumScore) === 'match' ? qualified : lowConfidence).push(entry);
  });
  const autoEligibleCount = results.filter((result) => result.match_grade &&
    meetsGrade(result.match_grade,minimum) && !hasStrongIdentityConflict(result) && result.release_fit_level !== 'conflict').length;
  const releaseConflictCount = qualified.filter(({result}) => result.release_fit_level === 'conflict').length;
  return { qualified, lowConfidence, autoEligibleCount, releaseConflictCount };
}
export function lowConfidenceConflictSummary(total: number, conflicts: number): string {
  if (!total || !conflicts) return '';
  return conflicts >= total ? '全部身份冲突' : `其中 ${conflicts} 个身份冲突`;
}
export function manualSaveWarning(result: ConfidenceResult, minimum: MatchGrade, legacyMinimumScore = 70): string {
  const warnings: string[] = [];
  if (hasStrongIdentityConflict(result)) warnings.push('当前候选存在明确身份冲突，可能不是目标影片/集数。');
  else if (result.match_grade && !meetsGrade(result.match_grade,minimum)) {
    warnings.push(`当前候选匹配等级为 ${result.match_grade.toUpperCase()}，低于自动下载等级 ${minimum.toUpperCase()}。建议确认片名、年份和集数后再保存。`);
  } else if (!result.match_grade && (result.score || 0) < legacyMinimumScore) {
    warnings.push(`当前候选仅有历史评分 ${result.score || 0}，低于旧版门槛 ${legacyMinimumScore}。`);
  }
  if (result.release_fit_level === 'conflict') warnings.push('当前字幕与视频存在明确版本差异，时间轴可能不适配。');
  return warnings.length ? warnings.join('\n')+'\n仍要手动保存吗？' : '';
}
export function confirmManualSave(result: ConfidenceResult, minimum: MatchGrade, confirm: (message: string) => boolean, legacyMinimumScore = 70): boolean {
  const warning = manualSaveWarning(result,minimum,legacyMinimumScore);
  return !warning || confirm(warning);
}
