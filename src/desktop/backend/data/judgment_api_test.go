package data

// 判断卡与次日对账（STAGE4）的离线用例：候选校验、冻结不可改写、跨日结算、
// 停牌/缺数据、Brier、T+2 未来行不参与。行情与交易日历全部注入，不联网。

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go-stock/backend/db"
	"go-stock/backend/models"
)

func judgmentTestDB(t *testing.T) {
	t.Helper()
	// 每个用例一个临时库文件：触发器会拒绝 DELETE 清表，所以不复用同一个库。
	// 文件名带进程号：两个 go test 进程并行跑同一包时不会共用一份库文件。
	// 上一次运行留下的同名文件先删掉（本进程还没打开它），库连接在进程内不关。
	name := strings.NewReplacer("/", "_", "\\", "_", " ", "_").Replace(t.Name())
	path := filepath.Join(os.TempDir(), fmt.Sprintf("judgment_stage4_%d_%s.db", os.Getpid(), name))
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		_ = os.Remove(p)
	}
	db.Init(path)
	if db.Dao == nil {
		t.Fatal("临时库初始化失败")
	}
	if err := db.Dao.AutoMigrate(&models.JudgmentCandidate{}, &models.JudgmentRecord{}, &models.JudgmentSettlement{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}
	if err := EnsureJudgmentGuards(); err != nil {
		t.Fatalf("建冻结守卫失败: %v", err)
	}
	prevNow := judgmentNow
	prevMarket := judgmentMarketSource
	prevKLine := judgmentKLine
	prevPool := judgmentPool
	prevCalendar := judgmentNextTradingDay
	t.Cleanup(func() {
		judgmentNow = prevNow
		judgmentMarketSource = prevMarket
		judgmentKLine = prevKLine
		judgmentPool = prevPool
		judgmentNextTradingDay = prevCalendar
	})
}

// judgmentAt 固定「现在」，并给出一条固定日历：下一交易日 = 次日。
func judgmentAt(t *testing.T, s string) time.Time {
	t.Helper()
	ts, err := time.ParseInLocation("2006-01-02 15:04:05", s, judgmentCST)
	if err != nil {
		t.Fatalf("时间解析失败：%v", err)
	}
	judgmentNow = func() time.Time { return ts }
	judgmentNextTradingDay = func(start time.Time, maxDays int) (time.Time, error) {
		return start.AddDate(0, 0, 1), nil
	}
	return ts
}

// judgmentPropose 走正常校验落一张候选卡。
func judgmentPropose(t *testing.T, kind, target string, threshold, p float64) models.JudgmentCandidate {
	t.Helper()
	c, err := ProposeJudgment(JudgmentProposal{
		SessionID: "sess-judgment", Target: target, Thesis: "驱动假设", Invalidation: "跌破即错",
		PropositionKind: kind, Proposition: "题面", Threshold: threshold, P: p,
	})
	if err != nil {
		t.Fatalf("候选卡保存失败：%v", err)
	}
	return c
}

func judgmentFreeze(t *testing.T, candidateID, supersedes string) models.JudgmentRecord {
	t.Helper()
	rec, err := FreezeJudgment(candidateID, supersedes)
	if err != nil {
		t.Fatalf("冻结失败：%v", err)
	}
	return rec
}

// ---------------------------------------------------------------- 校验

func TestValidateJudgmentProposal(t *testing.T) {
	base := JudgmentProposal{Target: "600519", Thesis: "主线延续", Invalidation: "缩量断板",
		PropositionKind: JudgmentKindStockClosePctGt, Proposition: "下一交易日 600519 收盘涨跌幅 > 2%",
		Threshold: 2, P: 0.6}
	cases := []struct {
		name   string
		mutate func(*JudgmentProposal)
		want   string
	}{
		{"缺 thesis", func(p *JudgmentProposal) { p.Thesis = "  " }, "thesis"},
		{"缺 invalidation", func(p *JudgmentProposal) { p.Invalidation = "" }, "invalidation"},
		{"缺 proposition", func(p *JudgmentProposal) { p.Proposition = "" }, "proposition"},
		{"未知题面", func(p *JudgmentProposal) { p.PropositionKind = "some_kind" }, "proposition_kind"},
		{"概率越界上", func(p *JudgmentProposal) { p.P = 1.5 }, "0.00–1.00"},
		{"概率越界下", func(p *JudgmentProposal) { p.P = -0.1 }, "0.00–1.00"},
		{"个股代码认不出", func(p *JudgmentProposal) { p.Target = "茅台" }, "target 认不出"},
		{"涨跌幅越界", func(p *JudgmentProposal) { p.Threshold = 300 }, "百分数"},
		{"价位阈值非正", func(p *JudgmentProposal) {
			p.PropositionKind = JudgmentKindStockClosePriceGe
			p.Threshold = 0
		}, "大于 0"},
		{"板块缺 target", func(p *JudgmentProposal) {
			p.PropositionKind = JudgmentKindSectorLimitUpGe
			p.Target = " "
		}, "板块题面缺 target"},
		{"涨停家数非整数", func(p *JudgmentProposal) {
			p.PropositionKind = JudgmentKindSectorLimitUpGe
			p.Target = "半导体"
			p.Threshold = 2.5
		}, "非负整数"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := base
			c.mutate(&in)
			if _, err := ValidateJudgmentProposal(in); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("期望错误包含 %q，得到 %v", c.want, err)
			}
		})
	}

	in := base
	in.Target = " 600519 "
	in.EvidenceRefs = []string{" a1 ", "a2", "a3", "a4", "a5", "a6", "a7", "a8", "a9", "a10", "a11"}
	got, err := ValidateJudgmentProposal(in)
	if err != nil {
		t.Fatalf("合法输入被拒：%v", err)
	}
	if got.Target != "sh600519" {
		t.Fatalf("target 未按 C02 归一：%q", got.Target)
	}
	if len(got.EvidenceRefs) != 10 || got.EvidenceRefs[0] != "a1" {
		t.Fatalf("证据引用应截到 10 条并去空白：%#v", got.EvidenceRefs)
	}
}

// ---------------------------------------------------------------- 冻结不可改写

func TestFreezeImmutableLedger(t *testing.T) {
	judgmentTestDB(t)
	judgmentAt(t, "2026-11-11 20:00:00")

	cand := judgmentPropose(t, JudgmentKindStockClosePctGt, "600519", 2, 0.7)
	rec := judgmentFreeze(t, cand.CandidateID, "")

	if rec.Version != 1 || rec.SupersedesID != "" {
		t.Fatalf("首版应 version=1 且无 supersedes：%+v", rec)
	}
	if len(rec.ContentSHA256) != 64 {
		t.Fatalf("内容哈希缺失：%q", rec.ContentSHA256)
	}
	if rec.ContentSHA256 != judgmentContentSHA(rec) {
		t.Fatalf("冻结内容哈希与字段不一致")
	}
	var after models.JudgmentCandidate
	if err := db.Dao.Where("candidate_id = ?", cand.CandidateID).First(&after).Error; err != nil {
		t.Fatalf("读候选失败：%v", err)
	}
	if after.Status != JudgmentFrozenStatus || after.FrozenRecordID != rec.RecordID {
		t.Fatalf("候选状态未随冻结更新：%+v", after)
	}

	// 库层触发器：直接改/删都要失败。
	err := db.Dao.Model(&models.JudgmentRecord{}).Where("record_id = ?", rec.RecordID).Update("p", 0.01).Error
	if err == nil || !strings.Contains(err.Error(), "冻结判断不可更新") {
		t.Fatalf("冻结记录被直接更新了：err=%v", err)
	}
	err = db.Dao.Where("record_id = ?", rec.RecordID).Delete(&models.JudgmentRecord{}).Error
	if err == nil || !strings.Contains(err.Error(), "冻结判断不可删除") {
		t.Fatalf("冻结记录被删掉了：err=%v", err)
	}
	var stored models.JudgmentRecord
	if err := db.Dao.Where("record_id = ?", rec.RecordID).First(&stored).Error; err != nil {
		t.Fatalf("读冻结记录失败：%v", err)
	}
	if stored.P != rec.P || stored.ContentSHA256 != rec.ContentSHA256 {
		t.Fatalf("原记录被改动：%+v", stored)
	}

	// 更正：追加新版本，原记录字节不变。
	correction := judgmentPropose(t, JudgmentKindStockClosePctGt, "600519", 1, 0.55)
	v2 := judgmentFreeze(t, correction.CandidateID, rec.RecordID)
	if v2.Version != 2 || v2.SupersedesID != rec.RecordID {
		t.Fatalf("更正版本不对：%+v", v2)
	}
	var original models.JudgmentRecord
	if err := db.Dao.Where("record_id = ?", rec.RecordID).First(&original).Error; err != nil {
		t.Fatalf("读原记录失败：%v", err)
	}
	if original.P != rec.P || original.Threshold != rec.Threshold || original.ContentSHA256 != rec.ContentSHA256 {
		t.Fatalf("追加更正后原记录变了：%+v", original)
	}
	if original.ContentSHA256 != judgmentContentSHA(original) {
		t.Fatalf("原记录内容哈希不再自洽")
	}

	// 同一候选不能冻结两次；丢弃的候选不能再冻结。
	if _, err := FreezeJudgment(cand.CandidateID, ""); err == nil || !strings.Contains(err.Error(), "不能再次冻结") {
		t.Fatalf("冻结过的候选又冻结了：%v", err)
	}
	discarded := judgmentPropose(t, JudgmentKindStockClosePriceGe, "600519", 10, 0.5)
	if err := DiscardJudgment(discarded.CandidateID); err != nil {
		t.Fatalf("丢弃失败：%v", err)
	}
	if _, err := FreezeJudgment(discarded.CandidateID, ""); err == nil || !strings.Contains(err.Error(), "discarded") {
		t.Fatalf("丢弃的候选还能冻结：%v", err)
	}
	if _, err := FreezeJudgment("C-不存在", ""); err == nil {
		t.Fatalf("不存在的候选冻结应失败")
	}
}

// ---------------------------------------------------------------- 结算

// judgmentFakeMarket 固定行情：closes 键「代码|日期」，counts 键「板块|日期」。
type judgmentFakeMarket struct {
	closes map[string]JudgmentStockClose
	counts map[string]int
	source string
	fail   string
}

// 冻结前的用户微调：改题面/阈值/p 后冻结，账本取改后的值；非法微调与冻结后的修改都被拒。
func TestUpdateCandidateBeforeFreeze(t *testing.T) {
	judgmentTestDB(t)
	judgmentAt(t, "2026-11-11 20:00:00")
	cand := judgmentPropose(t, JudgmentKindStockClosePctGt, "600519", 2, 0.7)

	edit := JudgmentProposal{
		Target: "600519", TargetName: "贵州茅台", Thesis: "改后的假设", Invalidation: "改后的证伪",
		PropositionKind: JudgmentKindStockClosePctGt, Proposition: "下一交易日 600519 收盘涨跌幅 > 3%",
		Threshold: 3, P: 0.55, EvidenceRefs: []string{"archive-1"},
	}
	view, err := UpdateJudgmentCandidate(cand.CandidateID, edit)
	if err != nil {
		t.Fatalf("微调失败：%v", err)
	}
	if view.Status != JudgmentCandidateStatus || view.P != 0.55 || view.Threshold != 3 || view.Thesis != "改后的假设" {
		t.Fatalf("微调后的视图不对：%+v", view)
	}
	if view.Target != "sh600519" || view.SettleDate != cand.SettleDate || view.AsOf != cand.AsOf {
		t.Fatalf("微调不该动规范化代码/结算日/生成时点：%+v", view)
	}

	// 非法微调（p 越界）被拒，原卡保持上面那次的结果。
	bad := edit
	bad.P = 2
	if _, err := UpdateJudgmentCandidate(cand.CandidateID, bad); err == nil {
		t.Fatal("p=2 的微调应被拒")
	}
	again, err := UpdateJudgmentCandidate(cand.CandidateID, edit)
	if err != nil {
		t.Fatalf("再次微调失败：%v", err)
	}
	if again.P != 0.55 {
		t.Fatalf("非法微调不该改到卡：p=%v", again.P)
	}

	// 冻结取改后的值，哈希按改后字段计算。
	rec := judgmentFreeze(t, cand.CandidateID, "")
	if rec.P != 0.55 || rec.Threshold != 3 || rec.Thesis != "改后的假设" || rec.TargetName != "贵州茅台" {
		t.Fatalf("冻结记录不是改后的值：%+v", rec)
	}
	if rec.ContentSHA256 == "" || rec.ContentSHA256 != judgmentContentSHA(rec) {
		t.Fatalf("冻结记录的哈希与字段不一致：%s", rec.ContentSHA256)
	}

	// 冻结后不能再微调。
	if _, err := UpdateJudgmentCandidate(cand.CandidateID, edit); err == nil {
		t.Fatal("已冻结的卡不能再微调")
	}
}

// TestStockCloseIgnoresFutureRows T+2 防护：日K里带结算日之后的行，也只能用结算日及之前。
func TestStockCloseIgnoresFutureRows(t *testing.T) {
	judgmentTestDB(t)
	settle := "2026-11-12"
	judgmentAt(t, "2026-11-11 20:00:00")
	rows := []KLineData{
		{Day: "2026-11-10", Close: "10.00"},
		{Day: settle, Close: "9.90"},
		{Day: "2026-11-13", Close: "11.00"}, // 未来行：若被采用会把 miss 判成 hit
	}
	judgmentKLine = func(stockCode, stockName, klt string, limit int, end string, adjustFlag ...string) *KLineSourceResult {
		data := rows
		return &KLineSourceResult{Data: &data, Source: "夹具"}
	}
	rec := judgmentFreeze(t, judgmentPropose(t, JudgmentKindStockClosePctGt, "600519", 2, 0.7).CandidateID, "")
	// 涨停池日期与结算日不一致时不硬算（同一批卡，同一天结算）。
	judgmentPool = func(ymd string) PoolSnapshot {
		return PoolSnapshot{Date: "2026-11-11", ZT: []PoolStock{{Code: "sh600000", Industry: "半导体"}}}
	}
	sector := judgmentFreeze(t, judgmentPropose(t, JudgmentKindSectorLimitUpGe, "半导体", 1, 0.5).CandidateID, "")

	judgmentAt(t, "2026-11-12 20:00:00")
	report, err := SettleJudgments(settle)
	if err != nil {
		t.Fatalf("结算失败：%v", err)
	}
	if report.Miss != 1 {
		t.Fatalf("应按结算日 -1%% 判不成立：%+v", report)
	}
	// 结算日当天涨停池日期还没翻到结算日：数据未就绪 → pending，不是硬算。
	if report.Pending != 1 {
		t.Fatalf("池子日期不一致应判 pending：%+v", report)
	}
	observed := report.Results[0].Settlement.Observed
	if !strings.Contains(observed, "9.9") || strings.Contains(observed, "11.00") {
		t.Fatalf("观测值串了未来行：%s", observed)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(observed), &parsed); err != nil {
		t.Fatalf("观测值不是合法 JSON：%v", err)
	}
	if parsed["close"] != 9.9 || parsed["prev_close"] != 10.0 {
		t.Fatalf("收盘/前收不对：%#v", parsed)
	}
	if rec.RecordID != report.Results[0].Record.RecordID {
		t.Fatalf("记录 id 不一致")
	}

	// 涨停池日期与结算日不一致时不硬算。
	sectorCard := false
	for _, r := range report.Results {
		if r.Record.RecordID != sector.RecordID {
			continue
		}
		sectorCard = true
		if r.Settlement.Outcome != JudgmentOutcomePending ||
			!strings.Contains(r.Settlement.Reason, "不一致") {
			t.Fatalf("池子日期不一致应 pending 并给原因：%+v", r.Settlement)
		}
	}
	if !sectorCard {
		t.Fatalf("报告里没有板块卡")
	}
}

// TestSettleDateFromCalendar 结算日由交易日历给出，不按自然日猜。
func TestSettleDateFromCalendar(t *testing.T) {
	judgmentTestDB(t)
	judgmentAt(t, "2026-11-11 20:00:00")
	judgmentNextTradingDay = func(start time.Time, maxDays int) (time.Time, error) {
		return start.AddDate(0, 0, 3), nil // 夹具：跨周末
	}
	cand := judgmentPropose(t, JudgmentKindStockClosePctGt, "600519", 2, 0.5)
	if cand.SettleDate != "2026-11-14" {
		t.Fatalf("结算日应取日历给出的 2026-11-14，实际 %s", cand.SettleDate)
	}
	judgmentNextTradingDay = func(start time.Time, maxDays int) (time.Time, error) {
		return time.Time{}, os.ErrDeadlineExceeded
	}
	if _, err := ProposeJudgment(JudgmentProposal{
		SessionID: "s", Target: "600519", Thesis: "t", Invalidation: "i",
		PropositionKind: JudgmentKindStockClosePctGt, Proposition: "p", Threshold: 2, P: 0.5,
	}); err == nil {
		t.Fatalf("日历不可用时不应生成候选卡")
	}
}

func TestJudgmentIDUnique(t *testing.T) {
	judgmentTestDB(t)
	judgmentAt(t, "2026-11-11 20:00:00")
	seen := map[string]bool{}
	for i := 0; i < 5; i++ {
		c := judgmentPropose(t, JudgmentKindStockClosePctGt, "600519", 2, 0.5)
		if seen[c.CandidateID] {
			t.Fatalf("候选 id 撞了：%s", c.CandidateID)
		}
		seen[c.CandidateID] = true
	}
	var rows []models.JudgmentCandidate
	if err := db.Dao.Find(&rows).Error; err != nil {
		t.Fatalf("读候选失败：%v", err)
	}
	if len(rows) != 5 {
		t.Fatalf("候选应 5 条，实际 %d", len(rows))
	}
}
