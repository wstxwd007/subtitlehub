import assert from 'node:assert/strict';
import test from 'node:test';

import { DEFAULT_MINIMUM_SCORE, normalizeSearchResponse, settledSearchState } from '../src/search-state.ts';

test('normalizes null search results and provider errors', () => {
  const response = normalizeSearchResponse<{ id: number }>({ results: null, provider_errors: null });
  assert.deepEqual(response.results, []);
  assert.deepEqual(response.providerErrors, {});
  assert.equal(response.minimumScore, DEFAULT_MINIMUM_SCORE);
  assert.equal(settledSearchState(response.results, response.providerErrors), 'empty');
});

test('normalizes the server threshold and rejects invalid compatibility values', () => {
  assert.equal(normalizeSearchResponse({ minimum_score: 70 }).minimumScore, 70);
  for (const minimum_score of [null, '70', 0, 101, 70.5, Number.NaN]) {
    assert.equal(normalizeSearchResponse({ minimum_score }).minimumScore, DEFAULT_MINIMUM_SCORE);
  }
});

test('all-low results remain a successful search rather than an empty state', () => {
  const response = normalizeSearchResponse<{ score: number }>({
    minimum_score: 70,
    results: Array.from({ length: 8 }, (_, index) => ({ score: 15 + index })),
    provider_errors: null
  });
  assert.equal(response.results.length, 8);
  assert.equal(settledSearchState(response.results, response.providerErrors), 'success');
});

test('keeps successful results when another provider fails', () => {
  const response = normalizeSearchResponse<{ id: number }>({
    results: [{ id: 1 }],
    provider_errors: { assrt: '请求频率超限' },
    provider_names: { assrt: 'ASSRT 备用源' }
  });
  assert.equal(settledSearchState(response.results, response.providerErrors), 'partial');
  assert.equal(response.providerNames.assrt, 'ASSRT 备用源');
});

test('treats provider-only failures as an error state', () => {
  assert.equal(settledSearchState([], { opensubtitles: '鉴权失败' }), 'error');
});

test('new grade thresholds and null reason arrays normalize safely',()=>{
  const response=normalizeSearchResponse<{match_grade?:string;match_grade_reasons: string[];score_reasons:string[]}>({
    minimum_match_grade:'b',results:[{match_grade:'s',match_grade_reasons:null,score_reasons:null},{match_grade:'bad'}]
  });
  assert.equal(response.minimumMatchGrade,'b');
  assert.deepEqual(response.results[0].match_grade_reasons,[]);
  assert.deepEqual(response.results[0].score_reasons,[]);
  assert.equal(response.results[1].match_grade,undefined);
  assert.equal(normalizeSearchResponse({minimum_match_grade:'reject'}).minimumMatchGrade,'a');
});
