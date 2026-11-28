package app

import (
	"fmt"
	"github.com/wstxwd007/subtitlehub/internal/matcher"
	"github.com/wstxwd007/subtitlehub/internal/model"
	"strings"
)

func automaticCandidateFailure(results []model.SearchResult, minimum model.MatchGrade) (message, category, provider string) {
	best := model.MatchGradeReject
	hasGradeMatch := false
	for _, r := range results {
		if matcher.GradeRank(r.MatchGrade) > matcher.GradeRank(best) {
			best = r.MatchGrade
			provider = r.Provider
		}
		if matcher.MeetsMinimumGrade(r, minimum) {
			hasGradeMatch = true
		}
	}
	if hasGradeMatch {
		return "候选身份匹配，但均存在明确片源版本冲突；请手动确认", "release-conflict", provider
	}
	if best == model.MatchGradeReject {
		return "候选均存在明确身份冲突；请手动确认", "identity-conflict", provider
	}
	return fmt.Sprintf("最高候选等级 %s，低于自动下载等级 %s", strings.ToUpper(string(best)), strings.ToUpper(string(minimum))), "low-grade", provider
}
