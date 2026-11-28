package app

import (
	"github.com/wstxwd007/subtitlehub/internal/matcher"
	"github.com/wstxwd007/subtitlehub/internal/model"
)

func applyTaskEvidence(task *model.Task, candidate model.SearchResult) {
	if candidate.MatchGrade == "" {
		return
	}
	task.MatchGrade = candidate.MatchGrade
	task.ReleaseFitLevel = candidate.ReleaseFitLevel
	task.IdentityFit = candidate.IdentityFit
	task.ReleaseFit = candidate.ReleaseFit
	task.MatchGradeReasons = append([]string{}, candidate.MatchGradeReasons...)
	task.Score = candidate.Score
}

func relevantCandidate(results []model.SearchResult, attempts []candidateAttempt) model.SearchResult {
	if len(attempts) > 0 && attempts[0].Candidate.MatchGrade != "" {
		return attempts[0].Candidate
	}
	var best model.SearchResult
	for _, r := range results {
		if best.MatchGrade == "" || matcher.GradeRank(r.MatchGrade) > matcher.GradeRank(best.MatchGrade) {
			best = r
		}
	}
	return best
}

func fileRefEvidence(ref model.FileRef) model.SearchResult {
	return model.SearchResult{FileID: ref.ID, Provider: ref.Provider, Score: ref.Score, MatchGrade: ref.MatchGrade, ReleaseFitLevel: ref.ReleaseFitLevel, IdentityFit: ref.IdentityFit, ReleaseFit: ref.ReleaseFit, MatchGradeReasons: append([]string{}, ref.MatchGradeReasons...)}
}
