package main

import (
	"encoding/json"
	"go-stock/backend/data"
	"go-stock/backend/models"
	"strings"
)

func judgmentViewRefs(raw string) []string {
	refs := []string{}
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &refs)
	}
	return refs
}

// FreezeJudgmentCard 用户点击「确认冻结」：候选卡进冻结账本。
func (a *App) FreezeJudgmentCard(candidateID string) (*models.JudgmentRecord, error) {
	rec, err := data.FreezeJudgment(candidateID, "")
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// DiscardJudgmentCard 用户点击「丢弃」：候选卡作废，不进账本。
func (a *App) DiscardJudgmentCard(candidateID string) error {
	return data.DiscardJudgment(candidateID)
}

// UpdateJudgmentCard 用户冻结前微调候选卡：只有候选状态可改，改完仍是候选。
func (a *App) UpdateJudgmentCard(edit data.JudgmentEdit) (*data.JudgmentCandidateView, error) {
	view, err := data.UpdateJudgmentCandidate(edit.CandidateID, data.JudgmentProposal{
		Target: edit.Target, TargetName: edit.TargetName,
		Thesis: edit.Thesis, Invalidation: edit.Invalidation,
		PropositionKind: edit.PropositionKind, Proposition: edit.Proposition,
		Threshold: edit.Threshold, P: edit.P, EvidenceRefs: edit.EvidenceRefs,
	})
	if err != nil {
		return nil, err
	}
	return &view, nil
}

// ListJudgmentCards 列候选卡（按会话或状态）。
func (a *App) ListJudgmentCards(sessionID, status string) ([]data.JudgmentCandidateView, error) {
	rows, err := data.ListJudgmentCandidates(sessionID, status, 100)
	if err != nil {
		return nil, err
	}
	out := make([]data.JudgmentCandidateView, 0, len(rows))
	for _, r := range rows {
		out = append(out, data.JudgmentCandidateView{
			CandidateID: r.CandidateID, SessionID: r.SessionID,
			Target: r.Target, TargetName: r.TargetName,
			Thesis: r.Thesis, Invalidation: r.Invalidation,
			PropositionKind: r.PropositionKind, Proposition: r.Proposition, Threshold: r.Threshold,
			P: r.P, AsOf: r.AsOf, SettleDate: r.SettleDate,
			EvidenceRefs: judgmentViewRefs(r.EvidenceRefs),
			Status:       r.Status, FrozenRecordID: r.FrozenRecordID,
		})
	}
	return out, nil
}

// GetJudgmentReview 复盘面板读入口：先结算该日冻结卡，再返回对照包。
func (a *App) GetJudgmentReview(date string) (*data.JudgmentReviewView, error) {
	view, err := data.JudgmentReview(strings.TrimSpace(date))
	if err != nil {
		return nil, err
	}
	return &view, nil
}
