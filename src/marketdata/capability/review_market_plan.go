package capability

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

type ReviewMember struct {
	Cohort string   `json:"cohort,omitempty"`
	Code   string   `json:"code"`
	Level  *float64 `json:"level"`
}
type ReviewPlan struct {
	Version   int            `json:"version"`
	Issued    string         `json:"issued"`
	Start     string         `json:"start"`
	Anchor    string         `json:"anchor"`
	Selection string         `json:"selection"`
	Pick      string         `json:"pick,omitempty"`
	Level     string         `json:"level"`
	Members   []ReviewMember `json:"members"`
	Thesis    string         `json:"thesis,omitempty"`
	Reference string         `json:"reference,omitempty"`
	Stance    string         `json:"stance,omitempty"`
	Due       string         `json:"due,omitempty"`
	Expect    string         `json:"expect,omitempty"`
	// Scope 为 market 时是纯市场层面的原判，不冻结成员，到期在全市场日线上结算；空值等同 members（兼容旧记录）。
	Scope string `json:"scope,omitempty"`
	// Layer 区分市场、方向、交易三层判断；ParentDigest/Revision 记录本条对上一条原判的继承、修正或推翻。
	Layer        string              `json:"layer,omitempty"`
	ParentDigest string              `json:"parent_digest,omitempty"`
	Revision     string              `json:"revision,omitempty"`
	EvidenceMeta *ReviewEvidenceMeta `json:"evidence_meta,omitempty"`
	SavedAt      string              `json:"saved_at"`
	Digest       string              `json:"digest"`
}

// ReviewEvidenceMeta 记录签发时所用归档的范围与固定日摘要；重放时比对，不一致即说明归档已修订。
type ReviewEvidenceMeta struct {
	WindowStart    string            `json:"window_start"`
	WindowEnd      string            `json:"window_end"`
	AnchorRows     int               `json:"anchor_rows"`
	AnchorDigest   string            `json:"anchor_digest"`
	PoolsFetchedAt map[string]string `json:"pools_fetched_at,omitempty"`
}

var hexDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (p ReviewPlan) fingerprint() string {
	p.Digest = ""
	raw, _ := json.Marshal(p)
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}
func (p ReviewPlan) Validate() error {
	if p.Version != 1 || p.Digest != p.fingerprint() {
		return fmt.Errorf("记录版本或校验值无效")
	}
	switch p.Scope {
	case "", "members":
		if len(p.Members) == 0 {
			return fmt.Errorf("记录名单为空")
		}
	case "market":
		if len(p.Members) != 0 {
			return fmt.Errorf("市场层记录不应冻结成员")
		}
	default:
		return fmt.Errorf("scope 须为 members 或 market")
	}
	if err := validateLineage(p.Layer, p.ParentDigest, p.Revision); err != nil {
		return err
	}
	if p.Start > p.Anchor || p.Anchor > p.Issued {
		return fmt.Errorf("记录日期次序错误")
	}
	for _, d := range []string{p.Start, p.Anchor, p.Issued} {
		if _, err := time.Parse(time.DateOnly, d); err != nil {
			return err
		}
	}
	return nil
}

func normalizeReviewCodes(codes []string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, s := range codes {
		code, kind, ok := contract.ClassifyCode(strings.TrimSpace(s))
		if !ok || kind != contract.KindStock {
			return nil, fmt.Errorf("无效 A 股代码 %q，请带市场前缀", s)
		}
		if !seen[code] {
			out = append(out, code)
			seen[code] = true
		}
	}
	return out, nil
}

func (s AnomalySource) reviewCodes(ctx context.Context, in MarketReviewInput, day string) ([]string, error) {
	codes := in.Codes
	if in.Group != "" {
		list, err := s.reviewSelection(ctx, ReviewInput{Group: in.Group})
		if err != nil {
			return nil, err
		}
		for _, item := range list {
			codes = append(codes, item.code)
		}
	}
	if in.Pool != "" {
		snap := poolSnapshotFn(ctx, day)
		if normalized := normalizedTime(snap.Date, ""); normalized == nil || *normalized != day || snap.Layer != resolve.LayerFrozen || snap.Status == contract.StatusUnavailable {
			return nil, fmt.Errorf("%s 无可用的当日冻结四池", day)
		}
		rows := snap.ZT
		switch in.Pool {
		case "zt":
		case "zb":
			rows = snap.ZB
		case "dt":
			rows = snap.DT
		case "yzt":
			rows = snap.YZT
		default:
			return nil, fmt.Errorf("pool: zt,zb,dt,yzt")
		}
		if rows == nil || snap.Errors[in.Pool] != "" {
			return nil, fmt.Errorf("%s %s 池缺失 %s", day, in.Pool, snap.Errors[in.Pool])
		}
		for _, item := range rows {
			code, ok := contract.NormalizeCode(item.Code)
			if !ok {
				return nil, fmt.Errorf("无法识别池成员 %s", item.Code)
			}
			codes = append(codes, code)
		}
	}
	return normalizeReviewCodes(codes)
}

func validateLineage(layer, parent, revision string) error {
	if !slices.Contains([]string{"", "market", "group", "trade"}, layer) {
		return fmt.Errorf("layer 须为 market、group 或 trade")
	}
	if !slices.Contains([]string{"", "keep", "revise", "overturn"}, revision) {
		return fmt.Errorf("revision 须为 keep、revise 或 overturn")
	}
	if parent != "" && !hexDigest.MatchString(parent) {
		return fmt.Errorf("parent 须为上一条记录的 64 位小写十六进制 digest")
	}
	if revision != "" && parent == "" {
		return fmt.Errorf("revision 需要同时给出 parent")
	}
	return nil
}

// reviewPick 在固定日截面执行选人查询。允许同一代码出现在不同 cohort，(code,cohort) 须唯一。
func reviewPick(ctx context.Context, db *sql.Conn, query string) ([]ReviewMember, error) {
	rows, _, err := reviewRead(ctx, db, query, 0)
	if err != nil {
		return nil, err
	}
	out := []ReviewMember{}
	seen := map[string]bool{}
	for _, row := range rows {
		code, ok := row["code"].(string)
		if !ok {
			return nil, fmt.Errorf("pick 必须返回 code，可附加正数 level")
		}
		clean, err := normalizeReviewCodes([]string{code})
		if err != nil || len(clean) != 1 || clean[0] != code {
			return nil, fmt.Errorf("pick 必须返回标准化的代码：%q", code)
		}
		m := ReviewMember{Code: code}
		if v, exists := row["cohort"]; exists {
			name, ok := v.(string)
			if !ok || strings.TrimSpace(name) == "" {
				return nil, fmt.Errorf("%s cohort 须为非空文字", code)
			}
			m.Cohort = name
		}
		if v, present := row["level"]; present {
			x, ok := reviewNumber(v)
			if !ok || x <= 0 {
				return nil, fmt.Errorf("%s level 必须为正数", code)
			}
			m.Level = &x
		}
		key := m.Code + "\x00" + m.Cohort
		if seen[key] {
			return nil, fmt.Errorf("pick 返回了重复的 code 与 cohort：%s %s", m.Code, m.Cohort)
		}
		seen[key] = true
		out = append(out, m)
	}
	return out, nil
}

func uniqueMemberCodes(members []ReviewMember) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, m := range members {
		if !seen[m.Code] {
			seen[m.Code] = true
			out = append(out, m.Code)
		}
	}
	return out
}
func (s AnomalySource) freezeReview(ctx context.Context, db *sql.Conn, in MarketReviewInput, start string) (ReviewPlan, error) {
	p := ReviewPlan{Version: 1, Issued: in.Date, Start: start, Anchor: in.Anchor, Level: in.Level, Pick: in.Pick, Thesis: in.Thesis, Due: in.Due, Expect: in.Expect,
		Layer: in.Layer, ParentDigest: in.Parent, Revision: in.Revision,
		SavedAt: resolve.SystemClock().ForContext(ctx).Now().UTC().Format(time.RFC3339Nano)}
	p.Reference, p.Stance = in.Reference, in.Stance
	codes, err := s.reviewCodes(ctx, in, in.Anchor)
	if err != nil {
		return p, err
	}
	var picked []ReviewMember
	switch {
	case in.Pick != "":
		p.Selection = "pick"
		if picked, err = reviewPick(ctx, db, in.Pick); err != nil {
			return p, err
		}
	case in.Pool != "":
		p.Selection = "pool:" + in.Pool
	case in.Group != "":
		p.Selection = "current_watchlist:" + in.Group
	case len(in.Codes) > 0:
		p.Selection = "codes"
	default:
		p.Selection = "all_at_anchor"
		if in.ScopeMode == scopeDailyMarket {
			// 不选人的原判是市场层判断：不冻结全市场代码，到期在全市场日线上结算。
			p.Scope = "market"
			p.Digest = p.fingerprint()
			return p, nil
		}
	}
	field, ok := map[string]string{"close": "c", "vwap": "vwap", "high": "h", "low": "l", "prev_high": "prev_high", "prev_low": "prev_low"}[in.Level]
	if !ok {
		return p, fmt.Errorf("level: close,vwap,high,low,prev_high,prev_low")
	}
	rows, _, err := reviewRead(ctx, db, "select code,"+field+" as level from latest order by code", 0)
	if err != nil {
		return p, err
	}
	levels := map[string]*float64{}
	for _, r := range rows {
		code := r["code"].(string)
		if p.Selection == "all_at_anchor" {
			codes = append(codes, code)
		}
		if x, ok := reviewNumber(r["level"]); ok {
			levels[code] = &x
		}
	}
	if picked == nil {
		slices.Sort(codes)
		for _, code := range codes {
			picked = append(picked, ReviewMember{Code: code})
		}
	}
	custom := false
	for i := range picked {
		if picked[i].Level != nil {
			custom = true
			continue
		}
		picked[i].Level = levels[picked[i].Code]
	}
	if custom {
		p.Level = "pick.level"
	}
	slices.SortFunc(picked, func(a, b ReviewMember) int {
		if c := strings.Compare(a.Code, b.Code); c != 0 {
			return c
		}
		return strings.Compare(a.Cohort, b.Cohort)
	})
	p.Members = picked
	p.Digest = p.fingerprint()
	return p, nil
}
func installReviewMembers(ctx context.Context, db *sql.Conn, p ReviewPlan) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, "insert into members(code,anchor,level,cohort) values(?,?,?,?)")
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, m := range p.Members {
		if _, err = stmt.ExecContext(ctx, m.Code, p.Anchor, m.Level, m.Cohort); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func evaluateReview(ctx context.Context, db *sql.Conn, query string) (string, map[string]any, error) {
	rows, more, err := reviewRead(ctx, db, query, 1)
	if err != nil {
		return "", nil, err
	}
	if more || len(rows) != 1 {
		return "", nil, fmt.Errorf("expect 须返回一行，第一列请命名为 result")
	}
	v, ok := rows[0]["result"]
	if !ok && len(rows[0]) == 1 {
		for _, x := range rows[0] {
			v = x
			ok = true
		}
	}
	if ok && v == nil {
		return "unknown", rows[0], nil
	}
	n, valid := reviewNumber(v)
	if !ok || !valid || (n != 0 && n != 1) {
		return "", nil, fmt.Errorf("expect 须返回 result=1/0/NULL，可附加证据列")
	}
	if n == 1 {
		return "hit", rows[0], nil
	}
	return "miss", rows[0], nil
}
