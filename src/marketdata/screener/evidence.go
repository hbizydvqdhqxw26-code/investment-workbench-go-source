package screener

import (
	"fmt"
	"math"
	"strings"
)

// KeyBarRef 触发某条公式的关键 K 线锚点（用于点击直达图表对应日期）。
type KeyBarRef struct {
	Date  string `json:"date"`
	Label string `json:"label"`
}

// HitEvidence 单条公式规则命中时的结构化依据（哪天、哪根 K 线、哪些具体数值触发了入选）。
type HitEvidence struct {
	RuleID      string      `json:"ruleId,omitempty"`
	Expr        string      `json:"expr,omitempty"`
	Summary     string      `json:"summary"`
	SignalDate  string      `json:"signalDate,omitempty"`
	TriggerDate string      `json:"triggerDate,omitempty"`
	TriggerBar  int         `json:"triggerBar,omitempty"`
	KeyBars     []KeyBarRef `json:"keyBars,omitempty"`
	Values      []string    `json:"values,omitempty"`
}

// EvalEvidenceAtDate 按目标交易日精确求值，命中时同步返回结构化依据（触发日期、关键 K 线与具体数值）。
// 三态结果与 EvalAtDate 严格一致，未命中或数据不足时 evidence 返回 nil。
func (p *Program) EvalEvidenceAtDate(s *Series, targetDate string) (EvalOutcome, *HitEvidence) {
	if p == nil || s == nil || targetDate == "" {
		return EvalUnknown, nil
	}
	idx := -1
	for i := len(s.Dates) - 1; i >= 0; i-- {
		if s.Dates[i] == targetDate {
			idx = i
			break
		}
		if s.Dates[i] < targetDate {
			break
		}
	}
	if idx < 0 {
		return EvalUnknown, nil
	}
	sub := s.WindowEndingAt(idx, p.RequiredBars())
	return p.evalEvidenceOnWindow(sub)
}

func (p *Program) evalEvidenceOnWindow(sub *Series) (EvalOutcome, *HitEvidence) {
	if p == nil || sub == nil || sub.Len() == 0 {
		return EvalUnknown, nil
	}
	m, k := p.EvalSeries(sub)
	if len(m) == 0 {
		return EvalUnknown, nil
	}
	last := len(m) - 1
	if !k[last] {
		return EvalUnknown, nil
	}
	if !m[last] {
		return EvalMiss, nil
	}
	ev := extractEvidence(p.root, p.Source, sub, last)
	return EvalHit, ev
}

type evidenceCollector struct {
	signalDate   string
	triggerDate  string
	triggerBar   int
	hasEventBar  bool
	parts        []string
	values       []string
	keyBars      []KeyBarRef
	seenKeyBars  map[string]bool
	seenValues   map[string]bool
}

func (c *evidenceCollector) addKeyBar(date, label string) {
	if date == "" {
		return
	}
	if c.seenKeyBars[date] {
		return
	}
	c.seenKeyBars[date] = true
	c.keyBars = append(c.keyBars, KeyBarRef{Date: date, Label: label})
}

func (c *evidenceCollector) setEventTrigger(date string, barOffset int, label string) {
	if date == "" {
		return
	}
	if !c.hasEventBar {
		c.hasEventBar = true
		c.triggerDate = date
		c.triggerBar = barOffset
	}
	c.addKeyBar(date, label)
}

func (c *evidenceCollector) addValue(v string) {
	if v == "" || c.seenValues[v] {
		return
	}
	c.seenValues[v] = true
	c.values = append(c.values, v)
}

func extractEvidence(root node, src string, s *Series, last int) *HitEvidence {
	sigDate := ""
	if last >= 0 && last < len(s.Dates) {
		sigDate = s.Dates[last]
	}
	c := &evidenceCollector{
		signalDate:  sigDate,
		triggerDate: sigDate,
		seenKeyBars: map[string]bool{},
		seenValues:  map[string]bool{},
	}
	collectNodeEvidence(root, s, last, c)

	// 始终保留命中基准日作为可点击锚点（若已有前序 ref 低点日等，则标注为「确认」）
	if len(c.keyBars) == 0 && sigDate != "" {
		c.addKeyBar(sigDate, "命中日")
	} else if sigDate != "" && !c.seenKeyBars[sigDate] {
		lbl := "确认"
		if c.hasEventBar && c.triggerDate != sigDate {
			lbl = "命中日"
		}
		c.addKeyBar(sigDate, lbl)
	}

	summary := strings.Join(c.parts, " · ")
	if summary == "" {
		summary = src
	}
	return &HitEvidence{
		Expr:        src,
		Summary:     summary,
		SignalDate:  sigDate,
		TriggerDate: c.triggerDate,
		TriggerBar:  c.triggerBar,
		KeyBars:     c.keyBars,
		Values:      c.values,
	}
}

func collectNodeEvidence(n node, s *Series, last int, c *evidenceCollector) {
	switch x := n.(type) {
	case binaryNode:
		switch x.op {
		case tokAnd:
			collectNodeEvidence(x.left, s, last, c)
			collectNodeEvidence(x.right, s, last, c)
			return
		case tokOr:
			lv := evalNode(x.left, s)
			if len(lv) > last && !math.IsNaN(lv[last]) && lv[last] != 0 {
				collectNodeEvidence(x.left, s, last, c)
				return
			}
			collectNodeEvidence(x.right, s, last, c)
			return
		case tokGT, tokGE, tokLT, tokLE, tokEQ, tokNE:
			collectCmpEvidence(x, s, last, c)
			return
		}
	case callNode:
		if collectCallEvidence(x, s, last, c) {
			return
		}
	case identNode:
		if x.name == "in_zt" || x.name == "is_zt" {
			d := dateAt(s, last)
			c.setEventTrigger(d, 0, "涨停")
			c.parts = append(c.parts, fmt.Sprintf("%s 涨停(%s)", shortDate(d), formatBarClosePct(s, last)))
			c.addValue(fmt.Sprintf("close=%.2f", valAt(s.Close, last)))
			return
		}
		if x.name == "in_dt" || x.name == "is_dt" {
			d := dateAt(s, last)
			c.setEventTrigger(d, 0, "跌停")
			c.parts = append(c.parts, fmt.Sprintf("%s 跌停(%s)", shortDate(d), formatBarClosePct(s, last)))
			return
		}
	}
	// 兜底：输出当前节点在基准日的具体值
	vals := evalNode(n, s)
	if len(vals) > last && !math.IsNaN(vals[last]) {
		lbl := formatExprLabel(n, s, last)
		c.parts = append(c.parts, fmt.Sprintf("%s=%s", lbl, fmtEvidenceNum(vals[last])))
		c.addValue(fmt.Sprintf("%s=%s", lbl, fmtEvidenceNum(vals[last])))
	}
}

func collectCallEvidence(x callNode, s *Series, last int, c *evidenceCollector) bool {
	switch x.name {
	case "exist", "count":
		if len(x.args) != 2 {
			return false
		}
		kNum, ok := x.args[1].(numNode)
		if !ok {
			return false
		}
		win := int(math.Round(kNum.val))
		cond := evalNode(x.args[0], s)
		start := last - win + 1
		if start < 0 {
			start = 0
		}
		hitCount := 0
		latestHit := -1
		for i := start; i <= last && i < len(cond); i++ {
			if !math.IsNaN(cond[i]) && cond[i] != 0 {
				hitCount++
				latestHit = i
			}
		}
		if latestHit < 0 {
			return false
		}
		d := dateAt(s, latestHit)
		offset := last - latestHit
		label := eventNameOf(x.args[0])
		c.setEventTrigger(d, offset, label)
		whenText := "当日"
		if offset > 0 {
			whenText = fmt.Sprintf("距今%d日", offset)
		}
		barBrief := formatBarClosePct(s, latestHit)
		if barBrief != "" {
			c.parts = append(c.parts, fmt.Sprintf("%s %s(近%d日%d次,%s,%s)", d, label, win, hitCount, whenText, barBrief))
		} else {
			c.parts = append(c.parts, fmt.Sprintf("%s %s(近%d日%d次,%s)", d, label, win, hitCount, whenText))
		}
		c.addValue(fmt.Sprintf("trigger=%s", d))
		if !math.IsNaN(valAt(s.Close, latestHit)) {
			c.addValue(fmt.Sprintf("trigger_close=%.2f", valAt(s.Close, latestHit)))
		}
		return true

	case "cross", "cross_up", "cross_down":
		if len(x.args) != 2 {
			return false
		}
		a := evalNode(x.args[0], s)
		b := evalNode(x.args[1], s)
		if len(a) <= last || len(b) <= last {
			return false
		}
		d := dateAt(s, last)
		dir := "上穿"
		badge := "金叉"
		if x.name == "cross_down" {
			dir = "下穿"
			badge = "死叉"
		}
		la := formatExprLabel(x.args[0], s, last)
		lb := formatExprLabel(x.args[1], s, last)
		c.setEventTrigger(d, 0, badge)
		c.parts = append(c.parts, fmt.Sprintf("%s %s(%s)%s%s(%s)", shortDate(d), la, fmtEvidenceNum(a[last]), dir, lb, fmtEvidenceNum(b[last])))
		c.addValue(fmt.Sprintf("%s=%s", la, fmtEvidenceNum(a[last])))
		c.addValue(fmt.Sprintf("%s=%s", lb, fmtEvidenceNum(b[last])))
		return true

	case "every":
		if len(x.args) != 2 {
			return false
		}
		kNum, ok := x.args[1].(numNode)
		if !ok {
			return false
		}
		win := int(math.Round(kNum.val))
		start := last - win + 1
		if start < 0 {
			start = 0
		}
		dStart := dateAt(s, start)
		dEnd := dateAt(s, last)
		c.setEventTrigger(dEnd, 0, fmt.Sprintf("连%d日", win))
		c.parts = append(c.parts, fmt.Sprintf("%s~%s 连续%d日满足 %s", shortDate(dStart), shortDate(dEnd), win, formatExprLabel(x.args[0], s, last)))
		return true
	}
	return false
}

func collectCmpEvidence(x binaryNode, s *Series, last int, c *evidenceCollector) {
	// 特殊识别 barslast(cond) <= k / < k / == k
	if call, ok := x.left.(callNode); ok && call.name == "barslast" && len(call.args) == 1 {
		vals := evalNode(x.left, s)
		if len(vals) > last && !math.IsNaN(vals[last]) {
			off := int(math.Round(vals[last]))
			hitIdx := last - off
			if hitIdx >= 0 && hitIdx < len(s.Dates) {
				d := s.Dates[hitIdx]
				lbl := eventNameOf(call.args[0])
				c.setEventTrigger(d, off, lbl)
				c.parts = append(c.parts, fmt.Sprintf("%s %s(距今%d日)", d, lbl, off))
				c.addValue(fmt.Sprintf("barslast=%d", off))
				return
			}
		}
	}

	// 特殊识别放量倍数：volume >= ma(volume, N) * mult
	if isVolumeIdent(x.left) {
		if mult, baseNode, ok := unwrapMulConst(x.right); ok {
			lv := evalNode(x.left, s)
			bv := evalNode(baseNode, s)
			if len(lv) > last && len(bv) > last && !math.IsNaN(lv[last]) && !math.IsNaN(bv[last]) && bv[last] > 0 {
				ratio := lv[last] / bv[last]
				baseLbl := formatExprLabel(baseNode, s, last)
				c.parts = append(c.parts, fmt.Sprintf("量%s手(%s的%.2f倍,阈值%.2f倍)", fmtVolHands(lv[last]), baseLbl, ratio, mult))
				c.addValue(fmt.Sprintf("vol=%s手", fmtVolHands(lv[last])))
				c.addValue(fmt.Sprintf("vol_ratio=%.2fx", ratio))
				return
			}
		}
	}

	lv := evalNode(x.left, s)
	rv := evalNode(x.right, s)
	if len(lv) <= last || len(rv) <= last || math.IsNaN(lv[last]) || math.IsNaN(rv[last]) {
		return
	}

	// 采集 ref(..., k) 涉及的关键历史 K 线日期（例如自定义底分型的低点日）
	recordRefKeyBar(x.left, s, last, c)
	recordRefKeyBar(x.right, s, last, c)

	opStr := cmpOpText(x.op)
	la := formatExprLabel(x.left, s, last)
	lb := formatExprLabel(x.right, s, last)
	if _, isNum := x.right.(numNode); isNum {
		c.parts = append(c.parts, fmt.Sprintf("%s=%s%s%s", la, fmtEvidenceNum(lv[last]), opStr, fmtEvidenceNum(rv[last])))
	} else {
		c.parts = append(c.parts, fmt.Sprintf("%s(%s)%s%s(%s)", la, fmtEvidenceNum(lv[last]), opStr, lb, fmtEvidenceNum(rv[last])))
	}
	c.addValue(fmt.Sprintf("%s=%s", la, fmtEvidenceNum(lv[last])))
	if _, isNum := x.right.(numNode); !isNum {
		c.addValue(fmt.Sprintf("%s=%s", lb, fmtEvidenceNum(rv[last])))
	}
}

func recordRefKeyBar(n node, s *Series, last int, c *evidenceCollector) {
	call, ok := n.(callNode)
	if !ok || (call.name != "ref" && call.name != "lag") || len(call.args) != 2 {
		return
	}
	kNum, ok := call.args[1].(numNode)
	if !ok {
		return
	}
	k := int(math.Round(kNum.val))
	if k <= 0 || last-k < 0 || last-k >= len(s.Dates) {
		return
	}
	d := s.Dates[last-k]
	lbl := fmt.Sprintf("前%d日", k)
	if id, ok := call.args[0].(identNode); ok {
		switch id.name {
		case "low", "l":
			lbl = "低点"
		case "high", "h":
			lbl = "前高"
		case "close", "c":
			lbl = "前收"
		}
	}
	c.addKeyBar(d, lbl)
}

func isVolumeIdent(n node) bool {
	id, ok := n.(identNode)
	return ok && (id.name == "volume" || id.name == "v")
}

func unwrapMulConst(n node) (float64, node, bool) {
	b, ok := n.(binaryNode)
	if !ok || b.op != tokStar {
		return 0, nil, false
	}
	if num, ok := b.right.(numNode); ok {
		return num.val, b.left, true
	}
	if num, ok := b.left.(numNode); ok {
		return num.val, b.right, true
	}
	return 0, nil, false
}

func eventNameOf(n node) string {
	switch x := n.(type) {
	case identNode:
		switch x.name {
		case "in_zt", "is_zt":
			return "涨停"
		case "in_dt", "is_dt":
			return "跌停"
		case "in_zb":
			return "炸板"
		}
		return x.name
	case callNode:
		if x.name == "cross" || x.name == "cross_up" {
			return "金叉"
		}
		if x.name == "cross_down" {
			return "死叉"
		}
		return x.name
	default:
		return "信号"
	}
}

func formatExprLabel(n node, s *Series, last int) string {
	switch x := n.(type) {
	case numNode:
		return fmtEvidenceNum(x.val)
	case identNode:
		switch x.name {
		case "close", "c":
			return "收"
		case "open", "o":
			return "开"
		case "high", "h":
			return "高"
		case "low", "l":
			return "低"
		case "volume", "v":
			return "量"
		case "pct":
			return "涨幅"
		case "in_zt", "is_zt":
			return "涨停"
		case "in_dt", "is_dt":
			return "跌停"
		default:
			return x.name
		}
	case unaryNode:
		return "-" + formatExprLabel(x.expr, s, last)
	case binaryNode:
		return formatExprLabel(x.left, s, last) + cmpOpText(x.op) + formatExprLabel(x.right, s, last)
	case callNode:
		switch x.name {
		case "ref", "lag":
			if len(x.args) == 2 {
				if kNum, ok := x.args[1].(numNode); ok {
					k := int(math.Round(kNum.val))
					if k > 0 && last-k >= 0 && last-k < len(s.Dates) {
						return shortDate(s.Dates[last-k]) + formatExprLabel(x.args[0], s, last-k)
					}
				}
			}
		case "ma", "sma", "ema":
			if len(x.args) == 2 {
				if kNum, ok := x.args[1].(numNode); ok {
					k := int(math.Round(kNum.val))
					if id, ok := x.args[0].(identNode); ok {
						switch id.name {
						case "close", "c":
							return fmt.Sprintf("%s%d", strings.ToUpper(x.name), k)
						case "volume", "v":
							return fmt.Sprintf("%d日均量", k)
						}
					}
					return fmt.Sprintf("%s(%s,%d)", strings.ToUpper(x.name), formatExprLabel(x.args[0], s, last), k)
				}
			}
		case "macd_dif":
			return "DIF"
		case "macd_dea":
			return "DEA"
		case "macd_hist":
			return "MACD柱"
		case "kdj_k":
			return "K"
		case "kdj_d":
			return "D"
		case "kdj_j":
			return "J"
		case "boll_upper":
			return "BOLL上轨"
		case "boll_mid":
			return "BOLL中轨"
		case "boll_lower":
			return "BOLL下轨"
		}
		args := make([]string, len(x.args))
		for i, a := range x.args {
			args[i] = formatExprLabel(a, s, last)
		}
		return fmt.Sprintf("%s(%s)", x.name, strings.Join(args, ","))
	}
	return "expr"
}

func cmpOpText(op tokKind) string {
	switch op {
	case tokGT:
		return ">"
	case tokGE:
		return ">="
	case tokLT:
		return "<"
	case tokLE:
		return "<="
	case tokEQ:
		return "="
	case tokNE:
		return "!="
	case tokPlus:
		return "+"
	case tokMinus:
		return "-"
	case tokStar:
		return "*"
	case tokSlash:
		return "/"
	default:
		return ""
	}
}

func dateAt(s *Series, idx int) string {
	if s == nil || idx < 0 || idx >= len(s.Dates) {
		return ""
	}
	return s.Dates[idx]
}

func shortDate(d string) string {
	if len(d) == 10 && d[4] == '-' {
		return d[5:]
	}
	return d
}

func valAt(arr []float64, idx int) float64 {
	if idx < 0 || idx >= len(arr) {
		return math.NaN()
	}
	return arr[idx]
}

func formatBarClosePct(s *Series, idx int) string {
	c := valAt(s.Close, idx)
	pc := valAt(s.PrevClose, idx)
	if math.IsNaN(c) {
		return ""
	}
	if !math.IsNaN(pc) && pc > 0 {
		pct := (c - pc) / pc * 100
		return fmt.Sprintf("收%.2f %+.2f%%", c, pct)
	}
	return fmt.Sprintf("收%.2f", c)
}

func fmtEvidenceNum(v float64) string {
	av := math.Abs(v)
	if av >= 1e8 {
		return fmt.Sprintf("%.2f亿", v/1e8)
	}
	if av >= 1e4 {
		return fmt.Sprintf("%.2f万", v/1e4)
	}
	return fmt.Sprintf("%.2f", v)
}

func fmtVolHands(v float64) string {
	if v >= 1e4 {
		return fmt.Sprintf("%.2f万", v/1e4)
	}
	return fmt.Sprintf("%.0f", v)
}
