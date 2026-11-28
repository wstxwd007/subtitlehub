import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { matchEvidenceChips } from '../src/match-evidence.ts';

test('maps every supported match method to a stable chip', () => {
  const expected = {
    moviehash: { label: 'MovieHash 命中', tone: 'positive', category: 'method' },
    imdb: { label: 'IMDb 检索', tone: 'neutral', category: 'method' },
    tmdb: { label: 'TMDB 检索', tone: 'neutral', category: 'method' },
    title: { label: '标题检索', tone: 'neutral', category: 'method' }
  };
  for (const [match_method, chip] of Object.entries(expected)) {
    assert.deepEqual(matchEvidenceChips({ match_method }), [chip]);
  }
});

test('separates WAAA title retrieval from actual title evidence', () => {
  const chips = matchEvidenceChips({
    match_method: 'title',
    identity_fit: { title: 'none', imdb: 'unknown', tmdb: 'unknown', year: 'unknown', season: 'unknown', episode: 'unknown' }
  });
  assert.deepEqual(chips, [
    { label: '标题检索', tone: 'neutral', category: 'method' },
    { label: '片名无直接相似证据', tone: 'neutral', category: 'identity' }
  ]);
  assert.equal(chips.some((chip) => chip.label === '标题匹配'), false);
  assert.equal(chips.some((chip) => chip.label === '片名相似'), false);
});

test('title retrieval and genuine title similarity remain independent', () => {
  assert.deepEqual(matchEvidenceChips({ match_method: 'title', identity_fit: { title: 'similar', year: 'exact' } }), [
    { label: '标题检索', tone: 'neutral', category: 'method' },
    { label: '片名相似', tone: 'positive', category: 'identity' },
    { label: '年份一致', tone: 'positive', category: 'identity' }
  ]);
});

test('IMDb and TMDB retrieval do not fabricate exact identity evidence', () => {
  assert.deepEqual(matchEvidenceChips({ match_method: 'imdb', identity_fit: { imdb: 'exact' } }), [
    { label: 'IMDb 检索', tone: 'neutral', category: 'method' },
    { label: 'IMDb 一致', tone: 'positive', category: 'identity' }
  ]);
  assert.deepEqual(matchEvidenceChips({ match_method: 'imdb', identity_fit: { imdb: 'conflict' } }), [
    { label: 'IMDb 检索', tone: 'neutral', category: 'method' },
    { label: 'IMDb 冲突', tone: 'negative', category: 'identity' }
  ]);
  assert.deepEqual(matchEvidenceChips({ match_method: 'tmdb' }), [
    { label: 'TMDB 检索', tone: 'neutral', category: 'method' }
  ]);
});

test('renders exact, family and conflict release evidence without parsing score reasons', () => {
  assert.deepEqual(matchEvidenceChips({
    score_reasons: ['文案可以变化'],
    release_fit: { source: 'family', resolution: 'exact', release_group: 'different', edition: 'conflict' }
  }), [
    { label: '片源同族', tone: 'positive', category: 'release' },
    { label: '分辨率一致', tone: 'positive', category: 'release' },
    { label: '发布组不同', tone: 'warning', category: 'release' },
    { label: '剪辑版本不同', tone: 'negative', category: 'release' }
  ]);
});

test('renders edition evidence and remains compatible with old responses', () => {
  assert.deepEqual(matchEvidenceChips({ release_fit: { edition: 'exact' } }), [
    { label: '版本一致', tone: 'positive', category: 'release' }
  ]);
  assert.deepEqual(matchEvidenceChips({ release_fit: { edition: 'conflict' } }), [
    { label: '剪辑版本不同', tone: 'negative', category: 'release' }
  ]);
  assert.deepEqual(matchEvidenceChips({ release_fit: { edition: 'unknown' } }), []);
  assert.deepEqual(matchEvidenceChips({ release_fit: { edition: null } }), []);
  assert.deepEqual(matchEvidenceChips({ release_fit: {} }), []);
});

test('unknown or missing evidence produces no chip', () => {
  assert.deepEqual(matchEvidenceChips({ release_fit: {
    source: 'unknown', resolution: 'unknown', release_group: 'unknown'
  } }), []);
  assert.deepEqual(matchEvidenceChips({ score_reasons: [] }), []);
  assert.deepEqual(matchEvidenceChips({ match_method: 'title' }), [
    { label: '标题检索', tone: 'neutral', category: 'method' }
  ]);
  assert.deepEqual(matchEvidenceChips(null), []);
});

test('result cards keep wrapped mobile chips and structured grade reasons', () => {
  const css = readFileSync(new URL('../src/app.css', import.meta.url), 'utf8');
  const app = readFileSync(new URL('../src/App.svelte', import.meta.url), 'utf8');
  assert.match(css, /\.chips\s*\{[^}]*flex-wrap:\s*wrap/s);
  assert.match(app, /result\.match_grade_reasons\.join/);
  assert.match(app, /matchEvidenceChips\(result\)/);
});
