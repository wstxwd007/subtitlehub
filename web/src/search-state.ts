import { minimumGrade, normalizedGrade, type MatchGrade } from './search-results.ts';
export type SearchState = 'idle' | 'searching' | 'success' | 'empty' | 'partial' | 'error';

export type NormalizedSearchResponse<T> = {
  results: T[];
  providerErrors: Record<string, string>;
  providerNames: Record<string, string>;
  minimumScore: number;
  minimumMatchGrade: MatchGrade;
};

export const DEFAULT_MINIMUM_SCORE = 70;

function stringRecord(value: unknown): Record<string, string> {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return {};
  return Object.fromEntries(
    Object.entries(value).filter((entry): entry is [string, string] => typeof entry[1] === 'string')
  );
}

export function normalizeSearchResponse<T>(value: unknown): NormalizedSearchResponse<T> {
  const response = value && typeof value === 'object' && !Array.isArray(value)
    ? value as Record<string, unknown>
    : {};
  return {
    results: Array.isArray(response.results)
      ? response.results.flatMap((item) => item && typeof item === 'object' && !Array.isArray(item)
        ? [{ ...item, match_grade: normalizedGrade((item as Record<string,unknown>).match_grade),
            match_grade_reasons: Array.isArray((item as Record<string,unknown>).match_grade_reasons) ? (item as Record<string,unknown>).match_grade_reasons : [],
            score_reasons: Array.isArray((item as Record<string, unknown>).score_reasons)
            ? (item as Record<string, unknown>).score_reasons
            : [] } as T]
        : [])
      : [],
    providerErrors: stringRecord(response.provider_errors),
    providerNames: stringRecord(response.provider_names),
    minimumMatchGrade: minimumGrade(response.minimum_match_grade),
    minimumScore: Number.isInteger(response.minimum_score) && Number(response.minimum_score) >= 1 && Number(response.minimum_score) <= 100
      ? Number(response.minimum_score)
      : DEFAULT_MINIMUM_SCORE
  };
}

export function settledSearchState(results: unknown[], providerErrors: Record<string, string>): SearchState {
  const hasResults = results.length > 0;
  const hasErrors = Object.keys(providerErrors).length > 0;
  if (hasResults && hasErrors) return 'partial';
  if (hasResults) return 'success';
  if (hasErrors) return 'error';
  return 'empty';
}
