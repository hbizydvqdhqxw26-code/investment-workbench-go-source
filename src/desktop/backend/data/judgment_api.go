package data

// 判断卡与次日对账（R-WB-205 / R-WB-206 / R-WB-269 / R-WB-284，
// WB-STAGE4-JUDGMENT-CARD-SETTLE-20261111-01）。
//
// 边界（与设计基准一致）：
//   - AI 产出的卡片先落候选表（candidate），用户显式确认才冻结进账本；普通问答不强制写卡。
//   - 冻结记录只追加：数据库触发器拒绝 UPDATE/DELETE，更正以 supersedes_id 追加新版本。
//   - 结算是程序按固定题面读取真实行情/池子数据算出的客观结果，模型不能改分；
//     pending/unresolvable 单独记账，不塞进命中率。
//   - 结算只读到期日及之前的行情：题面 evaluator 按 settle_date 截断数据，T+2 的未来行不参与。

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"go-stock/backend/db"
	"go-stock/backend/models"

	"gorm.io/gorm"
)

// 固定题面枚举（程序可结算）。新增一种题面必须同时补 evaluator 与用例，不在别处另写同义判断。
const (
	// JudgmentKindStockClosePctGt 下一交易日个股收盘涨跌幅 > threshold（百分数）。
	JudgmentKindStockClosePctGt = "stock_close_change_pct_gt"
	// JudgmentKindStockClosePctLt 下一交易日个股收盘涨跌幅 < threshold（百分数）。
	JudgmentKindStockClosePctLt = "stock_close_change_pct_lt"
	// JudgmentKindStockClosePriceGe 下一交易日个股收盘价 >= threshold（元，关键价位守住）。
	JudgmentKindStockClosePriceGe = "stock_close_price_ge"
	// JudgmentKindStockClosePriceLe 下一交易日个股收盘价 <= threshold（元，关键价位跌破）。
	JudgmentKindStockClosePriceLe = "stock_close_price_le"
	// JudgmentKindSectorLimitUpGe 下一交易日板块涨停家数 >= threshold（家）。
	// target 写板块名（按涨停池的行业字段）；target=market 表示全市场涨停家数。
	JudgmentKindSectorLimitUpGe = "sector_limit_up_count_ge"
)

// 候选与结算状态。
const (
	JudgmentCandidateStatus = "candidate"
	JudgmentFrozenStatus    = "frozen"
	JudgmentDiscardedStatus = "discarded"

	JudgmentOutcomeHit          = "hit"
	JudgmentOutcomeMiss         = "miss"
	JudgmentOutcomePending      = "pending"
	JudgmentOutcomeUnresolvable = "unresolvable"
)

// JudgmentPropositionKinds 固定题面清单：工具描述与校验共用这一份。
func JudgmentPropositionKinds() []string {
	return []string{
		JudgmentKindStockClosePctGt,
		JudgmentKindStockClosePctLt,
		JudgmentKindStockClosePriceGe,
		JudgmentKindStockClosePriceLe,
		JudgmentKindSectorLimitUpGe,
	}
}

// judgmentNow 测试替换时间用；生产取本机时钟。
var judgmentNow = time.Now

// judgmentCST A 股时区：as_of 与结算日的「今天」都按它判。
var judgmentCST = time.FixedZone("CST", 8*3600)

// JudgmentStockClose 一次个股收盘查询的结果。
type JudgmentStockClose struct {
	Close     float64 `json:"close"`
	PrevClose float64 `json:"prev_close"`
	Source    string  `json:"source"`
	Adjust    string  `json:"adjust"`
}

// JudgmentMarket 结算所需的客观行情源。测试注入固定夹具，生产走现役取数链。
type JudgmentMarket interface {
	// StockClose 取 date 当日收盘与前一交易日收盘；ok=false 时 reason 说明原因。
	StockClose(code, date string) (JudgmentStockClose, bool, string)
	// SectorLimitUpCount 取 date 当日板块涨停家数；target=market 表示全市场。
	SectorLimitUpCount(target, date string) (count int, source string, ok bool, reason string)
}

var judgmentMarketSource JudgmentMarket = defaultJudgmentMarket{}

// defaultJudgmentMarket 生产行情源：个股走现役日K降级链（不复权优先），板块走涨停池快照。
type defaultJudgmentMarket struct{}

// judgmentKLine 日K取数；测试替换成本地夹具，生产就是现役降级链。
var judgmentKLine = FetchKLineWithFallback

// judgmentPool 涨停池快照；同上，测试不需要联网。
var judgmentPool = GetPoolSnapshot

func (defaultJudgmentMarket) StockClose(code, date string) (JudgmentStockClose, bool, string) {
	res := judgmentKLine(code, "", "101", 15, "", "none")
	if res == nil || res.Data == nil || len(*res.Data) == 0 {
		return JudgmentStockClose{}, false, "没有取到日K"
	}
	rows := *res.Data
	type dayClose struct {
		day   string
		close float64
	}
	series := make([]dayClose, 0, len(rows))
	for _, r := range rows {
		d := judgmentNormalizeDay(r.Day)
		if d == "" || d > date {
			continue // 只用结算日及之前的行：T+2 的未来数据不参与
		}
		c, err := strconv.ParseFloat(strings.TrimSpace(r.Close), 64)
		if err != nil || c <= 0 {
			continue
		}
		series = append(series, dayClose{day: d, close: c})
	}
	sort.Slice(series, func(i, j int) bool { return series[i].day < series[j].day })
	for i := len(series) - 1; i >= 0; i-- {
		if series[i].day != date {
			continue
		}
		if i == 0 {
			return JudgmentStockClose{}, false, "结算日之前没有可比收盘价"
		}
		return JudgmentStockClose{
			Close: series[i].close, PrevClose: series[i-1].close,
			Source: "日K·" + res.Source, Adjust: "none",
		}, true, ""
	}
	return JudgmentStockClose{}, false, fmt.Sprintf("日K里没有 %s 的收盘（可能停牌或数据未就绪）", date)
}

func (defaultJudgmentMarket) SectorLimitUpCount(target, date string) (int, string, bool, string) {
	ymd := strings.ReplaceAll(date, "-", "")
	snap := judgmentPool(ymd)
	if msg := strings.TrimSpace(snap.Errors["ZT"]); msg != "" {
		return 0, "", false, "涨停池取数失败：" + msg
	}
	if got := judgmentNormalizeDay(snap.Date); got != "" && got != date {
		return 0, "", false, fmt.Sprintf("涨停池日期 %s 与结算日 %s 不一致", got, date)
	}
	if len(snap.ZT) == 0 {
		return 0, "", false, "涨停池为空，无法结算"
	}
	src := "涨停池"
	if strings.EqualFold(strings.TrimSpace(target), "market") {
		return len(snap.ZT), src, true, ""
	}
	n := 0
	for _, s := range snap.ZT {
		if strings.TrimSpace(s.Industry) == strings.TrimSpace(target) {
			n++
		}
	}
	return n, src, true, ""
}

// JudgmentProposal 模型通过 wb_propose_judgment 提交的一张候选卡。
type JudgmentProposal struct {
	SessionID string
	RequestID string

	Target          string
	TargetName      string
	Thesis          string
	Invalidation    string
	PropositionKind string
	Proposition     string
	Threshold       float64
	P               float64
	EvidenceRefs    []string
}

// JudgmentEdit 用户对候选卡的微调（Wails 绑定参数）：只带可改字段，会话/时点/结算日沿用原卡。
type JudgmentEdit struct {
	CandidateID     string   `json:"candidateId"`
	Target          string   `json:"target"`
	TargetName      string   `json:"targetName"`
	Thesis          string   `json:"thesis"`
	Invalidation    string   `json:"invalidation"`
	PropositionKind string   `json:"propositionKind"`
	Proposition     string   `json:"proposition"`
	Threshold       float64  `json:"threshold"`
	P               float64  `json:"p"`
	EvidenceRefs    []string `json:"evidenceRefs"`
}

// JudgmentCandidateView 给前端与工具的候选卡视图（含推导出的结算日）。
type JudgmentCandidateView struct {
	CandidateID     string   `json:"candidateId"`
	SessionID       string   `json:"sessionId,omitempty"`
	Target          string   `json:"target"`
	TargetName      string   `json:"targetName,omitempty"`
	Thesis          string   `json:"thesis"`
	Invalidation    string   `json:"invalidation"`
	PropositionKind string   `json:"propositionKind"`
	Proposition     string   `json:"proposition"`
	Threshold       float64  `json:"threshold"`
	P               float64  `json:"p"`
	AsOf            string   `json:"asOf"`
	SettleDate      string   `json:"settleDate"`
	EvidenceRefs    []string `json:"evidenceRefs,omitempty"`
	Status          string   `json:"status"`
	FrozenRecordID  string   `json:"frozenRecordId,omitempty"`
}

// candidateView 把库里的候选转成视图；EvidenceRefs 解不出时给空数组，不静默丢字段。
func candidateView(c models.JudgmentCandidate) JudgmentCandidateView {
	refs := []string{}
	if strings.TrimSpace(c.EvidenceRefs) != "" {
		_ = json.Unmarshal([]byte(c.EvidenceRefs), &refs)
	}
	return JudgmentCandidateView{
		CandidateID: c.CandidateID, SessionID: c.SessionID,
		Target: c.Target, TargetName: c.TargetName,
		Thesis: c.Thesis, Invalidation: c.Invalidation,
		PropositionKind: c.PropositionKind, Proposition: c.Proposition, Threshold: c.Threshold,
		P: c.P, AsOf: c.AsOf, SettleDate: c.SettleDate, EvidenceRefs: refs,
		Status: c.Status, FrozenRecordID: c.FrozenRecordID,
	}
}

// ValidateJudgmentProposal 校验候选卡字段；错误信息可直接回给模型。
func ValidateJudgmentProposal(in JudgmentProposal) (JudgmentProposal, error) {
	in.Target = strings.TrimSpace(in.Target)
	in.TargetName = strings.TrimSpace(in.TargetName)
	in.Thesis = strings.TrimSpace(in.Thesis)
	in.Invalidation = strings.TrimSpace(in.Invalidation)
	in.PropositionKind = strings.TrimSpace(in.PropositionKind)
	in.Proposition = strings.TrimSpace(in.Proposition)

	if in.Thesis == "" {
		return in, errors.New("缺 thesis（核心驱动假设）：一句话写清为什么这么判断")
	}
	if len([]rune(in.Thesis)) > 500 {
		return in, errors.New("thesis 最多 500 字")
	}
	if in.Invalidation == "" {
		return in, errors.New("缺 invalidation（什么情况算错）：没有证伪条件的判断不能入账")
	}
	if len([]rune(in.Invalidation)) > 500 {
		return in, errors.New("invalidation 最多 500 字")
	}
	if in.Proposition == "" {
		return in, errors.New("缺 proposition（客观可结算题面），如「下一交易日 600519 收盘涨跌幅 > 2%」")
	}
	if len([]rune(in.Proposition)) > 300 {
		return in, errors.New("proposition 最多 300 字")
	}
	kindOK := false
	for _, k := range JudgmentPropositionKinds() {
		if in.PropositionKind == k {
			kindOK = true
			break
		}
	}
	if !kindOK {
		return in, fmt.Errorf("proposition_kind 必须是固定题面之一：%s", strings.Join(JudgmentPropositionKinds(), " / "))
	}
	if math.IsNaN(in.P) || math.IsInf(in.P, 0) || in.P < 0 || in.P > 1 {
		return in, fmt.Errorf("p（主观概率）必须在 0.00–1.00 之间，收到 %v", in.P)
	}
	if math.IsNaN(in.Threshold) || math.IsInf(in.Threshold, 0) {
		return in, errors.New("threshold 必须是有限数")
	}
	switch in.PropositionKind {
	case JudgmentKindStockClosePctGt, JudgmentKindStockClosePctLt:
		code, ok := contract.NormalizeCode(in.Target)
		if !ok {
			return in, fmt.Errorf("target 认不出（按 C02 写 sh|sz|bj 加 6 位或 6 位裸码）：%q", in.Target)
		}
		in.Target = code
		if in.Threshold < -100 || in.Threshold > 100 {
			return in, errors.New("涨跌幅题面的 threshold 是百分数（如 2 表示 2%），应在 -100~100 之间")
		}
	case JudgmentKindStockClosePriceGe, JudgmentKindStockClosePriceLe:
		code, ok := contract.NormalizeCode(in.Target)
		if !ok {
			return in, fmt.Errorf("target 认不出（按 C02 写 sh|sz|bj 加 6 位或 6 位裸码）：%q", in.Target)
		}
		in.Target = code
		if in.Threshold <= 0 {
			return in, errors.New("价位题面的 threshold 是价格（元），必须大于 0")
		}
	case JudgmentKindSectorLimitUpGe:
		if in.Target == "" {
			return in, errors.New("板块题面缺 target（板块名；全市场写 market）")
		}
		if len([]rune(in.Target)) > 40 {
			return in, errors.New("板块名最多 40 字")
		}
		if in.Threshold < 0 || in.Threshold != math.Trunc(in.Threshold) {
			return in, errors.New("涨停家数题面的 threshold 必须是非负整数")
		}
	}
	if len(in.EvidenceRefs) > 10 {
		in.EvidenceRefs = in.EvidenceRefs[:10]
	}
	for i := range in.EvidenceRefs {
		in.EvidenceRefs[i] = strings.TrimSpace(in.EvidenceRefs[i])
	}
	return in, nil
}

// judgmentNextTradingDay 交易日历查询；测试替换成固定日历，离线也能算结算日。
var judgmentNextTradingDay = NextTradingDayAfter

// nextJudgmentSettleDate 按交易日历求下一交易日；日历不可用时返回错误，不猜日期。
func nextJudgmentSettleDate(now time.Time) (string, error) {
	next, err := judgmentNextTradingDay(now.In(judgmentCST), 15)
	if err != nil {
		return "", fmt.Errorf("交易日历不可用，算不出结算日：%w", err)
	}
	return next.Format("2006-01-02"), nil
}

// judgmentID 生成稳定 id：时间戳 + 进程内序号（同一秒内也不撞）。
func judgmentID(prefix string) string {
	ts := judgmentNow().In(judgmentCST).Format("20060102-150405")
	return fmt.Sprintf("%s-%s-%03d", prefix, ts, judgmentIDSeqNext())
}

var (
	judgmentIDSeqMu sync.Mutex
	judgmentIDSeq   int
)

func judgmentIDSeqNext() int {
	judgmentIDSeqMu.Lock()
	defer judgmentIDSeqMu.Unlock()
	judgmentIDSeq++
	return judgmentIDSeq % 1000
}

// EnsureJudgmentGuards 建冻结账本的防改写触发器（幂等）。
// 触发器在库层拒绝 UPDATE/DELETE：任何后续代码路径想改原判断都会失败。
func EnsureJudgmentGuards() error {
	if db.Dao == nil {
		return errors.New("数据库未初始化")
	}
	stmts := []string{
		`CREATE TRIGGER IF NOT EXISTS judgment_records_no_update
BEFORE UPDATE ON judgment_records
BEGIN
  SELECT RAISE(ABORT, '冻结判断不可更新；更正请以 supersedes_id 追加新记录');
END`,
		`CREATE TRIGGER IF NOT EXISTS judgment_records_no_delete
BEFORE DELETE ON judgment_records
BEGIN
  SELECT RAISE(ABORT, '冻结判断不可删除');
END`,
	}
	for _, s := range stmts {
		if err := db.Dao.Exec(s).Error; err != nil {
			return fmt.Errorf("建冻结守卫失败：%w", err)
		}
	}
	return nil
}

// ProposeJudgment 落一张候选卡：只写候选表，不进正式账本。
func ProposeJudgment(in JudgmentProposal) (models.JudgmentCandidate, error) {
	in, err := ValidateJudgmentProposal(in)
	if err != nil {
		return models.JudgmentCandidate{}, err
	}
	if db.Dao == nil {
		return models.JudgmentCandidate{}, errors.New("数据库未初始化")
	}
	if err := EnsureJudgmentGuards(); err != nil {
		return models.JudgmentCandidate{}, err
	}
	now := judgmentNow().In(judgmentCST)
	settleDate, err := nextJudgmentSettleDate(now)
	if err != nil {
		return models.JudgmentCandidate{}, err
	}
	refs, _ := json.Marshal(in.EvidenceRefs)
	cand := models.JudgmentCandidate{
		CandidateID: judgmentID("C"), SessionID: in.SessionID, RequestID: in.RequestID,
		Target: in.Target, TargetName: in.TargetName,
		Thesis: in.Thesis, Invalidation: in.Invalidation,
		PropositionKind: in.PropositionKind, Proposition: in.Proposition, Threshold: in.Threshold,
		P: in.P, AsOf: now.Format("2006-01-02 15:04:05"), SettleDate: settleDate,
		EvidenceRefs: string(refs), Status: JudgmentCandidateStatus,
	}
	if err := db.Dao.Create(&cand).Error; err != nil {
		return models.JudgmentCandidate{}, fmt.Errorf("候选卡保存失败：%w", err)
	}
	return cand, nil
}

// UpdateJudgmentCandidate 用户在冻结前微调候选卡（题面、阈值、p、假设、证伪、证据）。
// 只有 candidate 状态可改；改完仍是候选，冻结时按改后的字段计算 content_sha256。
// 校验与生成同一套；会话、生成时点与结算日沿用原卡，不随微调改变。
func UpdateJudgmentCandidate(candidateID string, edit JudgmentProposal) (JudgmentCandidateView, error) {
	candidateID = strings.TrimSpace(candidateID)
	if candidateID == "" {
		return JudgmentCandidateView{}, errors.New("candidate_id 不能为空")
	}
	if db.Dao == nil {
		return JudgmentCandidateView{}, errors.New("数据库未初始化")
	}
	var cand models.JudgmentCandidate
	if err := db.Dao.Where("candidate_id = ?", candidateID).First(&cand).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return JudgmentCandidateView{}, fmt.Errorf("候选卡 %s 不存在", candidateID)
		}
		return JudgmentCandidateView{}, err
	}
	if cand.Status != JudgmentCandidateStatus {
		return JudgmentCandidateView{}, fmt.Errorf("候选卡 %s 当前状态是 %s，不能修改", candidateID, cand.Status)
	}
	edit.SessionID = cand.SessionID
	edit.RequestID = cand.RequestID
	in, err := ValidateJudgmentProposal(edit)
	if err != nil {
		return JudgmentCandidateView{}, err
	}
	refs, _ := json.Marshal(in.EvidenceRefs)
	updates := map[string]any{
		"target": in.Target, "target_name": in.TargetName,
		"thesis": in.Thesis, "invalidation": in.Invalidation,
		"proposition_kind": in.PropositionKind, "proposition": in.Proposition, "threshold": in.Threshold,
		"p": in.P, "evidence_refs": string(refs),
	}
	if err := db.Dao.Model(&models.JudgmentCandidate{}).Where("candidate_id = ?", candidateID).Updates(updates).Error; err != nil {
		return JudgmentCandidateView{}, fmt.Errorf("候选卡修改保存失败：%w", err)
	}
	if err := db.Dao.Where("candidate_id = ?", candidateID).First(&cand).Error; err != nil {
		return JudgmentCandidateView{}, err
	}
	return candidateView(cand), nil
}

// judgmentContentSHA 冻结字段的规范化摘要（不含 id/时间戳/内容哈希本身）。
func judgmentContentSHA(rec models.JudgmentRecord) string {
	payload := map[string]any{
		"record_id":        rec.RecordID,
		"supersedes_id":    rec.SupersedesID,
		"version":          rec.Version,
		"candidate_id":     rec.CandidateID,
		"session_id":       rec.SessionID,
		"request_id":       rec.RequestID,
		"target":           rec.Target,
		"target_name":      rec.TargetName,
		"thesis":           rec.Thesis,
		"invalidation":     rec.Invalidation,
		"proposition_kind": rec.PropositionKind,
		"proposition":      rec.Proposition,
		"threshold":        rec.Threshold,
		"p":                rec.P,
		"as_of":            rec.AsOf,
		"settle_date":      rec.SettleDate,
		"evidence_refs":    rec.EvidenceRefs,
	}
	raw, _ := json.Marshal(payload)
	sum := sha256.Sum256(raw)
	return fmt.Sprintf("%x", sum)
}

// FreezeJudgment 用户确认后把候选卡冻结入账；supersedesID 非空表示这次是对原记录的更正。
func FreezeJudgment(candidateID, supersedesID string) (models.JudgmentRecord, error) {
	candidateID = strings.TrimSpace(candidateID)
	supersedesID = strings.TrimSpace(supersedesID)
	if candidateID == "" {
		return models.JudgmentRecord{}, errors.New("candidate_id 不能为空")
	}
	if db.Dao == nil {
		return models.JudgmentRecord{}, errors.New("数据库未初始化")
	}
	if err := EnsureJudgmentGuards(); err != nil {
		return models.JudgmentRecord{}, err
	}
	var cand models.JudgmentCandidate
	if err := db.Dao.Where("candidate_id = ?", candidateID).First(&cand).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return models.JudgmentRecord{}, fmt.Errorf("候选卡 %s 不存在", candidateID)
		}
		return models.JudgmentRecord{}, err
	}
	if cand.Status != JudgmentCandidateStatus {
		return models.JudgmentRecord{}, fmt.Errorf("候选卡 %s 当前状态是 %s，不能再次冻结", candidateID, cand.Status)
	}
	version := 1
	if supersedesID != "" {
		var parent models.JudgmentRecord
		if err := db.Dao.Where("record_id = ?", supersedesID).First(&parent).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return models.JudgmentRecord{}, fmt.Errorf("被更正的记录 %s 不存在", supersedesID)
			}
			return models.JudgmentRecord{}, err
		}
		version = parent.Version + 1
	}
	now := judgmentNow().In(judgmentCST)
	var daySeq int64
	db.Dao.Model(&models.JudgmentRecord{}).Where("record_id LIKE ?", "J-"+now.Format("20060102")+"-%").Count(&daySeq)
	rec := models.JudgmentRecord{
		RecordID:     fmt.Sprintf("J-%s-%s-%02d", now.Format("20060102"), now.Format("150405"), daySeq+1),
		SupersedesID: supersedesID, Version: version,
		CandidateID: cand.CandidateID, SessionID: cand.SessionID, RequestID: cand.RequestID,
		Target: cand.Target, TargetName: cand.TargetName,
		Thesis: cand.Thesis, Invalidation: cand.Invalidation,
		PropositionKind: cand.PropositionKind, Proposition: cand.Proposition, Threshold: cand.Threshold,
		P: cand.P, AsOf: cand.AsOf, SettleDate: cand.SettleDate, EvidenceRefs: cand.EvidenceRefs,
	}
	rec.ContentSHA256 = judgmentContentSHA(rec)
	err := db.Dao.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&rec).Error; err != nil {
			return err
		}
		return tx.Model(&models.JudgmentCandidate{}).
			Where("candidate_id = ? AND status = ?", candidateID, JudgmentCandidateStatus).
			Updates(map[string]any{"status": JudgmentFrozenStatus, "frozen_record_id": rec.RecordID}).Error
	})
	if err != nil {
		return models.JudgmentRecord{}, fmt.Errorf("冻结失败：%w", err)
	}
	return rec, nil
}

// DiscardJudgment 丢弃候选卡：不进账本、不参与统计。
func DiscardJudgment(candidateID string) error {
	candidateID = strings.TrimSpace(candidateID)
	if candidateID == "" {
		return errors.New("candidate_id 不能为空")
	}
	res := db.Dao.Model(&models.JudgmentCandidate{}).
		Where("candidate_id = ? AND status = ?", candidateID, JudgmentCandidateStatus).
		Update("status", JudgmentDiscardedStatus)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return fmt.Errorf("候选卡 %s 不存在或已冻结/丢弃", candidateID)
	}
	return nil
}

// ListJudgmentCandidates 按会话或状态列候选卡（新的在前）。
func ListJudgmentCandidates(sessionID, status string, limit int) ([]models.JudgmentCandidate, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q := db.Dao.Model(&models.JudgmentCandidate{})
	if s := strings.TrimSpace(sessionID); s != "" {
		q = q.Where("session_id = ?", s)
	}
	if s := strings.TrimSpace(status); s != "" {
		q = q.Where("status = ?", s)
	}
	var out []models.JudgmentCandidate
	err := q.Order("id DESC").Limit(limit).Find(&out).Error
	return out, err
}

// ListFrozenJudgments 列某结算日（或全部）的冻结记录。
func ListFrozenJudgments(settleDate string) ([]models.JudgmentRecord, error) {
	q := db.Dao.Model(&models.JudgmentRecord{})
	if d := strings.TrimSpace(settleDate); d != "" {
		q = q.Where("settle_date = ?", d)
	}
	var out []models.JudgmentRecord
	err := q.Order("id ASC").Find(&out).Error
	return out, err
}

// JudgmentResult 一张卡在到期日的结算视图。
type JudgmentResult struct {
	Record     models.JudgmentRecord     `json:"record"`
	Settlement models.JudgmentSettlement `json:"settlement"`
}

// JudgmentSettlementReport 一次结算/对照的汇总。
type JudgmentSettlementReport struct {
	Date         string           `json:"date"`
	Results      []JudgmentResult `json:"results"`
	Total        int              `json:"total"`
	Hit          int              `json:"hit"`
	Miss         int              `json:"miss"`
	Pending      int              `json:"pending"`
	Unresolvable int              `json:"unresolvable"`
	MeanBrier    *float64         `json:"meanBrier"`
}

// judgmentEval 单卡结算的中间结果。
type judgmentEval struct {
	outcome  string
	observed map[string]any
	reason   string
	brier    *float64
	dataAsOf string
	provider string
}

// evaluateJudgment 固定题面的客观判定；只读 settle_date 及之前的数据。
func evaluateJudgment(rec models.JudgmentRecord, source JudgmentMarket, now time.Time) judgmentEval {
	today := now.In(judgmentCST).Format("2006-01-02")
	if rec.SettleDate == "" {
		return judgmentEval{outcome: JudgmentOutcomeUnresolvable, reason: "没有结算日"}
	}
	if rec.SettleDate > today {
		return judgmentEval{outcome: JudgmentOutcomePending, reason: "未到结算日 " + rec.SettleDate}
	}
	base := func(observed map[string]any) map[string]any {
		observed["kind"] = rec.PropositionKind
		observed["threshold"] = rec.Threshold
		observed["p"] = rec.P
		observed["settle_date"] = rec.SettleDate
		return observed
	}
	switch rec.PropositionKind {
	case JudgmentKindStockClosePctGt, JudgmentKindStockClosePctLt,
		JudgmentKindStockClosePriceGe, JudgmentKindStockClosePriceLe:
		info, ok, reason := source.StockClose(rec.Target, rec.SettleDate)
		if !ok {
			// 结算日就是今天且行情未就绪：保持 pending；过去的日子还缺数据才判 unresolvable。
			if rec.SettleDate == today {
				return judgmentEval{outcome: JudgmentOutcomePending, reason: "行情未就绪：" + reason, dataAsOf: rec.SettleDate}
			}
			return judgmentEval{outcome: JudgmentOutcomeUnresolvable, reason: reason, dataAsOf: rec.SettleDate}
		}
		observed := base(map[string]any{
			"close": info.Close, "prev_close": info.PrevClose, "target": rec.Target,
			"source": info.Source, "adjust": info.Adjust,
		})
		pct := (info.Close/info.PrevClose - 1) * 100
		observed["change_pct"] = pct
		var hit bool
		switch rec.PropositionKind {
		case JudgmentKindStockClosePctGt:
			hit = pct > rec.Threshold
		case JudgmentKindStockClosePctLt:
			hit = pct < rec.Threshold
		case JudgmentKindStockClosePriceGe:
			hit = info.Close >= rec.Threshold
		case JudgmentKindStockClosePriceLe:
			hit = info.Close <= rec.Threshold
		}
		out := JudgmentOutcomeMiss
		if hit {
			out = JudgmentOutcomeHit
		}
		return judgmentEval{outcome: out, observed: observed, dataAsOf: rec.SettleDate, provider: info.Source}
	case JudgmentKindSectorLimitUpGe:
		count, sourceName, ok, reason := source.SectorLimitUpCount(rec.Target, rec.SettleDate)
		if !ok {
			if rec.SettleDate == today {
				return judgmentEval{outcome: JudgmentOutcomePending, reason: "行情未就绪：" + reason, dataAsOf: rec.SettleDate}
			}
			return judgmentEval{outcome: JudgmentOutcomeUnresolvable, reason: reason, dataAsOf: rec.SettleDate}
		}
		observed := base(map[string]any{"count": count, "target": rec.Target, "source": sourceName})
		out := JudgmentOutcomeMiss
		if float64(count) >= rec.Threshold {
			out = JudgmentOutcomeHit
		}
		return judgmentEval{outcome: out, observed: observed, dataAsOf: rec.SettleDate, provider: sourceName}
	default:
		return judgmentEval{outcome: JudgmentOutcomeUnresolvable, reason: "未知题面：" + rec.PropositionKind}
	}
}

// judgmentBrier (p - y)^2；只有 hit/miss 有值。
func judgmentBrier(outcome string, p float64) *float64 {
	var y float64
	switch outcome {
	case JudgmentOutcomeHit:
		y = 1
	case JudgmentOutcomeMiss:
		y = 0
	default:
		return nil
	}
	v := (p - y) * (p - y)
	return &v
}

// SettleJudgments 结算指定日期（settle_date == date）的冻结记录并落结算表。
// 重算是幂等更新：只更新结算表，不改冻结记录。
func SettleJudgments(date string) (JudgmentSettlementReport, error) {
	date = strings.TrimSpace(date)
	if date == "" {
		return JudgmentSettlementReport{}, errors.New("结算日期不能为空（YYYY-MM-DD）")
	}
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return JudgmentSettlementReport{}, fmt.Errorf("结算日期格式应为 YYYY-MM-DD：%q", date)
	}
	records, err := ListFrozenJudgments(date)
	if err != nil {
		return JudgmentSettlementReport{}, err
	}
	now := judgmentNow().In(judgmentCST)
	report := JudgmentSettlementReport{Date: date, Results: make([]JudgmentResult, 0, len(records))}
	var brierSum float64
	var brierN int
	for _, rec := range records {
		ev := evaluateJudgment(rec, judgmentMarketSource, now)
		observed, _ := json.Marshal(ev.observed)
		var row models.JudgmentSettlement
		err := db.Dao.Where("record_id = ?", rec.RecordID).First(&row).Error
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			row = models.JudgmentSettlement{RecordID: rec.RecordID, SettleDate: date}
			row.Outcome = ev.outcome
			row.Observed = string(observed)
			row.Reason = ev.reason
			row.Brier = judgmentBrier(ev.outcome, rec.P)
			row.DataAsOf = ev.dataAsOf
			row.DataProvider = ev.provider
			row.EvaluatedAt = &now
			if err := db.Dao.Create(&row).Error; err != nil {
				return JudgmentSettlementReport{}, fmt.Errorf("结算保存失败：%w", err)
			}
		case err != nil:
			return JudgmentSettlementReport{}, err
		default:
			updates := map[string]any{
				"settle_date": date, "outcome": ev.outcome, "observed": string(observed), "reason": ev.reason,
				"brier": judgmentBrier(ev.outcome, rec.P), "data_as_of": ev.dataAsOf,
				"data_provider": ev.provider, "evaluated_at": &now,
			}
			if err := db.Dao.Model(&models.JudgmentSettlement{}).Where("record_id = ?", rec.RecordID).Updates(updates).Error; err != nil {
				return JudgmentSettlementReport{}, fmt.Errorf("结算更新失败：%w", err)
			}
			row.SettleDate, row.Outcome, row.Observed, row.Reason = date, ev.outcome, string(observed), ev.reason
			row.Brier, row.DataAsOf, row.DataProvider, row.EvaluatedAt = judgmentBrier(ev.outcome, rec.P), ev.dataAsOf, ev.provider, &now
		}
		report.Total++
		switch ev.outcome {
		case JudgmentOutcomeHit:
			report.Hit++
		case JudgmentOutcomeMiss:
			report.Miss++
		case JudgmentOutcomePending:
			report.Pending++
		default:
			report.Unresolvable++
		}
		if row.Brier != nil {
			brierSum += *row.Brier
			brierN++
		}
		report.Results = append(report.Results, JudgmentResult{Record: rec, Settlement: row})
	}
	if brierN > 0 {
		mean := brierSum / float64(brierN)
		report.MeanBrier = &mean
	}
	return report, nil
}

// JudgmentReviewView 次日复盘读的对照包（冻结卡 + 程序结算）。
type JudgmentReviewView struct {
	Date         string           `json:"date"`
	Results      []JudgmentResult `json:"results"`
	Total        int              `json:"total"`
	Hit          int              `json:"hit"`
	Miss         int              `json:"miss"`
	Pending      int              `json:"pending"`
	Unresolvable int              `json:"unresolvable"`
	MeanBrier    *float64         `json:"meanBrier"`
}

// JudgmentReview 次日复盘读取入口：先结算该日冻结卡，再返回对照数据。
func JudgmentReview(date string) (JudgmentReviewView, error) {
	report, err := SettleJudgments(date)
	if err != nil {
		return JudgmentReviewView{}, err
	}
	return JudgmentReviewView{
		Date: report.Date, Results: report.Results, Total: report.Total,
		Hit: report.Hit, Miss: report.Miss, Pending: report.Pending,
		Unresolvable: report.Unresolvable, MeanBrier: report.MeanBrier,
	}, nil
}

// judgmentNormalizeDay 把 "2026-11-05"、"20261105"、"2026-11-05 00:00:00" 统一成 YYYY-MM-DD；
// 认不出返回空串。
func judgmentNormalizeDay(v string) string {
	s := strings.TrimSpace(v)
	if len(s) >= 10 {
		s = s[:10]
	}
	switch {
	case len(s) == 10 && s[4] == '-' && s[7] == '-':
		return s
	case len(s) == 8:
		if _, err := strconv.Atoi(s); err == nil {
			return s[:4] + "-" + s[4:6] + "-" + s[6:]
		}
	}
	return ""
}
