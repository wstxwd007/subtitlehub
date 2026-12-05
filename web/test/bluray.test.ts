import assert from 'node:assert/strict';
import test from 'node:test';
import {readFileSync} from 'node:fs';
import {discActionsBlocked,discStatus,discDuration,embeddedSubtitleLabel} from '../src/bluray.ts';
import {normalizeMediaItems} from '../src/admin-state.ts';
import {matchEvidenceChips} from '../src/match-evidence.ts';
import {groupSearchResults} from '../src/search-results.ts';
import {normalizeTaskRecords} from '../src/task-records.ts';

test('BDMV actions require a selected main feature; ordinary videos remain unchanged',()=>{
  assert.equal(discActionsBlocked({}),false);
  for(const status of ['ambiguous','unavailable',undefined]) assert.equal(discActionsBlocked({container_kind:'bluray_bdmv',playlist_selection_status:status}),true);
  assert.equal(discActionsBlocked({container_kind:'bluray_bdmv',playlist_selection_status:'selected'}),false);
  assert.equal(discStatus({playlist_selection_status:'ambiguous'}),'主影片版本待确认');
  assert.equal(discDuration(7200),'2小时0分');
});
test('PGS remains an image track and unknown language never becomes Chinese',()=>{
  const pgs={index:2,codec:'hdmv_pgs_subtitle',language:'und',title:'',chinese:false};
  assert.match(embeddedSubtitleLabel(pgs),/PGS 图像字幕 · 语言未知/);
  assert.match(embeddedSubtitleLabel({...pgs,chinese:true,language:'zho'}),/PGS 图像字幕 · 中文/);
});
test('disc and failed-task arrays normalize null without deriving grades from scores',()=>{
  const items=normalizeMediaItems<any>([{path:'/root/BDMV/STREAM/00001.m2ts',clip_paths:null,playlist_candidates:null}]);
  assert.deepEqual(items[0].clip_paths,[]);assert.deepEqual(items[0].playlist_candidates,[]);
  const tasks=normalizeTaskRecords<any>([{score:99,match_grade_reasons:null}]);
  assert.equal(tasks[0].match_grade,undefined);assert.deepEqual(tasks[0].match_grade_reasons,[]);
});
test('evidence uses strong red conflicts, amber release differences and neutral diagnostics',()=>{
  const chips=matchEvidenceChips({identity_fit:{imdb:'exact',year:'conflict',strong_conflict:false},release_fit:{resolution:'conflict',release_group:'different',source:'conflict',edition:'conflict'}});
  assert.equal(chips.find(c=>c.label==='年份元数据不同')?.tone,'neutral');
  assert.equal(chips.find(c=>c.label==='分辨率不同')?.tone,'warning');
  assert.equal(chips.find(c=>c.label==='发布组不同')?.tone,'warning');
  assert.equal(chips.find(c=>c.label==='片源不同')?.tone,'negative');
  assert.equal(chips.find(c=>c.label==='剪辑版本不同')?.tone,'negative');
  for(const key of ['imdb','tmdb','season','episode']) assert.equal(matchEvidenceChips({identity_fit:{[key]:'conflict',strong_conflict:true}})[0].tone,'negative');
  assert.equal(matchEvidenceChips({identity_fit:{year:'conflict',strong_conflict:false}})[0].tone,'neutral');
});
test('identity-qualified A with release conflict is not described as auto eligible',()=>{
  const groups=groupSearchResults([{match_grade:'a',release_fit_level:'conflict'},{match_grade:'a',release_fit_level:'good'},{match_grade:'reject'}] as const,'a');
  assert.equal(groups.qualified.length,2);assert.equal(groups.autoEligibleCount,1);assert.equal(groups.releaseConflictCount,1);
});
test('responsive playlist controls are wrapping cards and failed task evidence is rendered',()=>{
  const app=readFileSync(new URL('../src/App.svelte',import.meta.url),'utf8');
  const tasks=readFileSync(new URL('../src/pages/TasksPage.svelte',import.meta.url),'utf8');
  const css=readFileSync(new URL('../src/app.css',import.meta.url),'utf8');
  assert.match(app,/media_id:item.media_id,playlist_id:playlistID/);
  assert.match(app,/disabled=\{mediaBusy\[unit.item.path\] \|\| discActionsBlocked\(unit.item\)\}/);
  assert.match(tasks,/matchEvidenceChips\(task\)/);
  assert.match(css,/\.bluray-playlist-options\s*\{[^}]*minmax\(min\(100%,180px\),1fr\)/);
});
