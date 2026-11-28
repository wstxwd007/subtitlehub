import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import {
  confirmManualSave, groupSearchResults, lowConfidenceConflictSummary, manualSaveWarning,
  releaseFitStatusLabel, searchResultStatusLabel, type CandidateGrade
} from '../src/search-results.ts';

test('groups by grade with Reject always folded and preserves backend ranks', () => {
  const results: Array<{match_grade: CandidateGrade; score: number}> = [
    {match_grade:'s',score:62},{match_grade:'a',score:95},{match_grade:'b',score:99},{match_grade:'c',score:100},{match_grade:'reject',score:100}
  ];
  const grouped=groupSearchResults(results,'a');
  assert.deepEqual(grouped.qualified.map(x=>[x.result.match_grade,x.rank]),[['s',1],['a',2]]);
  assert.deepEqual(grouped.lowConfidence.map(x=>x.rank),[3,4,5]);
  assert.deepEqual(groupSearchResults(results,'b').qualified.map(x=>x.rank),[1,2,3]);
  assert.deepEqual(groupSearchResults(results,'c').lowConfidence.map(x=>x.result.match_grade),['reject']);
});
test('legacy score-only responses retain safe historical fallback, never a fabricated grade',()=>{
  const results=[{score:83},{score:55}];
  assert.equal(groupSearchResults(results,'a',70).qualified.length,1);
  assert.equal(searchResultStatusLabel(results[0]),'历史评分 83');
  assert.equal(searchResultStatusLabel({}),'证据不足');
});
test('semantic labels cover every grade without displaying numeric confidence',()=>{
  for(const [grade,label] of [['s','高置信匹配'],['a','可靠匹配'],['b','建议人工确认'],['c','弱候选'],['reject','身份冲突']]) {
    assert.equal(searchResultStatusLabel({match_grade:grade as CandidateGrade,score:95}),label);
  }
  assert.equal(searchResultStatusLabel({score:95,identity_fit:{strong_conflict:true}}),'身份冲突');
});
test('release compatibility labels keep unknown neutral and mixed distinct from conflict',()=>{
  const labels={exact:'高度适配',good:'适配良好',compatible:'基本兼容',unknown:'片源信息不足',mixed:'存在片源差异',conflict:'明确版本冲突'};
  for(const [level,label] of Object.entries(labels)) assert.equal(releaseFitStatusLabel(level),label);
  assert.equal(releaseFitStatusLabel(),labels.unknown);
});
test('summarizes all, partial and zero identity conflicts',()=>{
  assert.equal(lowConfidenceConflictSummary(25,25),'全部身份冲突');
  assert.equal(lowConfidenceConflictSummary(25,8),'其中 8 个身份冲突');
  assert.equal(lowConfidenceConflictSummary(25,0),'');
});
test('manual save warns by grade or explicit conflict and can cancel the operation',()=>{
  let count=0; const confirm=()=>{count++;return true;};
  assert.equal(confirmManualSave({match_grade:'a'},'a',confirm),true);
  assert.equal(count,0);
  assert.equal(confirmManualSave({match_grade:'b'},'a',confirm),true);
  assert.equal(count,1);
  assert.match(manualSaveWarning({match_grade:'b'},'a'),/等级为 B.*等级 A/s);
  assert.match(manualSaveWarning({match_grade:'reject'},'a'),/明确身份冲突/);
  assert.match(manualSaveWarning({match_grade:'s',release_fit_level:'conflict'},'a'),/明确版本差异/);
  assert.equal(manualSaveWarning({match_grade:'a',release_fit_level:'mixed'},'a'),'');
  assert.equal(confirmManualSave({match_grade:'reject'},'c',()=>false),false);
  assert.match(manualSaveWarning({score:55},'a',70),/历史评分 55.*70/s);
});
test('search cards replace large legacy score with grade and structured grouped evidence',()=>{
  const app=readFileSync(new URL('../src/App.svelte',import.meta.url),'utf8');
  const card=app.slice(app.indexOf('{#snippet searchResultCard'),app.indexOf('{/snippet}',app.indexOf('{#snippet searchResultCard')));
  assert.doesNotMatch(card,/<strong>\{result\.score\}<\/strong>/);
  assert.match(card,/result\.match_grade\.toUpperCase/);
  assert.match(card,/匹配依据/); assert.match(card,/字幕偏好/);
  assert.match(card,/class:mixed=/); assert.match(card,/class:conflict=/);
});
