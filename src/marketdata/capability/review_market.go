package capability

import (
	"context"
	"database/sql"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"slices"
	"strconv"
	"strings"
	"time"
)

type MarketReviewInput struct {
	Reference, Stance                                 string
	Control, Metric                                   string
	MinCell                                           int
	Date, Anchor, Level, View, SQL, Pick, Pool, Group string
	Codes                                             []string
	Days, Limit, Neighbors                            int
	Thesis, Due, Expect                               string
	// Layer/Parent/Revision 只在 --save 时写入记录，形成跨日认识链。
	Layer, Parent, Revision string
	// ScopeMode 样本语义：daily_market / lookback_from_cutoff / fixed_forward；空值按视图取默认。
	ScopeMode string
	Plan      *ReviewPlan
	Save      bool
}

func (in *MarketReviewInput) validate() error {
	if _, err := time.Parse(time.DateOnly, in.Date); err != nil {
		return fmt.Errorf("--date YYYY-MM-DD required")
	}
	if in.Days < 1 || in.Days > 550 || in.Limit < 0 || in.Neighbors < 1 || in.Neighbors > 100 {
		return fmt.Errorf("days 1..550, limit >=0, neighbors 1..100")
	}
	selectors := 0
	for _, used := range []bool{len(in.Codes) > 0, in.Pool != "", in.Group != "", in.Pick != ""} {
		if used {
			selectors++
		}
	}
	if selectors > 1 {
		return fmt.Errorf("choose one of codes, pool, group, pick")
	}
	if in.ScopeMode != "" && !slices.Contains([]string{scopeDailyMarket, scopeLookback, scopeFixedForward}, in.ScopeMode) {
		return fmt.Errorf("scope-mode: daily_market, lookback_from_cutoff, fixed_forward")
	}
	if p := in.Plan; p != nil {
		if in.ScopeMode != "" {
			return fmt.Errorf("--load uses the saved scope")
		}
		if in.Reference != "" || in.Stance != "" {
			return fmt.Errorf("--load uses saved reference and stance")
		}
		if err := p.Validate(); err != nil {
			return err
		}
		if selectors != 0 || in.Anchor != "" || in.Level != "" || in.Expect != "" || in.Thesis != "" || in.Due != "" || in.Save {
			return fmt.Errorf("--load uses the saved selection and forecast")
		}
		if in.Date < p.Issued {
			return fmt.Errorf("cannot use a record before its issue date")
		}
		in.Anchor = p.Anchor
		in.Level = p.Level
		in.Expect = p.Expect
		in.Due = p.Due
	}
	if in.Level == "" {
		in.Level = "close"
	}
	if in.Reference != "" || in.Stance != "" {
		if !in.Save || strings.TrimSpace(in.Reference) == "" || (in.Stance != "aligned" && in.Stance != "opposed" && in.Stance != "unclear") {
			return fmt.Errorf("supply --save, --reference (specific baseline and evidence), --stance aligned|opposed|unclear")
		}
	}
	if in.Control == "" && in.Metric != "" {
		return fmt.Errorf("--metric requires --control")
	}
	if in.Metric == "" {
		in.Metric = "ret"
	}
	if in.Anchor != "" {
		if _, err := time.Parse(time.DateOnly, in.Anchor); err != nil || in.Anchor > in.Date {
			return fmt.Errorf("anchor must be a date no later than date")
		}
	}
	if in.Expect != "" || in.Due != "" {
		issued := in.Date
		if in.Plan != nil {
			issued = in.Plan.Issued
		}
		if _, err := time.Parse(time.DateOnly, in.Due); err != nil || in.Due <= issued || in.Expect == "" {
			return fmt.Errorf("forecast needs --expect and --due after issue")
		}
	}
	if in.Plan == nil && !in.Save && (in.Expect != "" || in.Thesis != "") {
		return fmt.Errorf("use --save FILE for a forecast")
	}
	if in.Layer != "" || in.Parent != "" || in.Revision != "" {
		if !in.Save {
			return fmt.Errorf("--layer, --parent and --revision require --save")
		}
		if err := validateLineage(in.Layer, in.Parent, in.Revision); err != nil {
			return err
		}
	}
	if in.SQL != "" {
		if in.View != "" {
			return fmt.Errorf("--sql replaces --view")
		}
		in.View = "sql"
	}
	if in.View == "" {
		in.View = "summary"
		if in.Plan != nil && in.Plan.Scope != "market" {
			in.View = "track"
		}
	}
	return nil
}

func (in MarketReviewInput) query(all bool) (string, error) {
	if in.Control != "" {
		if in.View != "compare" {
			return "", fmt.Errorf("--control requires --view compare")
		}
		return reviewMatched(in)
	}
	switch in.View {
	case "sql":
		if in.SQL != "" {
			return in.SQL, nil
		}
	case "summary":
		if all {
			return strings.Replace(reviewSummary, "from selected", "from daily", 1), nil
		}
		return reviewSummary, nil
	case "rows", "inspect":
		if all {
			return "select * from daily order by date desc,yuan desc,code", nil
		}
		return "select * from selected order by date desc,yuan desc,code", nil
	case "compare":
		return reviewCompare, nil
	case "track":
		return reviewTrack, nil
	case "reactions":
		return reviewReactions, nil
	case "relative":
		return reviewRelative, nil
	case "groups":
		return "select * from groups_daily order by date,cohort", nil
	case "decisions":
		return "select * from decisions order by date desc,cohort,code", nil
	case "regime":
		return reviewRegime, nil
	case "feedback":
		return reviewFeedback, nil
	case "peers", "panorama":
		return "", nil
	case "schema":
		return "select name,sql from sqlite_master where type in ('table','view') order by name", nil
	}
	return "", fmt.Errorf("unknown review view %q", in.View)
}

func (s AnomalySource) reviewMovement(ctx context.Context, db *sql.Conn, p ReviewPlan, day string) (map[string]any, error) {
	var codes []string
	var err error
	if day == p.Anchor {
		codes = uniqueMemberCodes(p.Members)
	} else if p.Pick != "" {
		// Slide the original visible window intact. Otherwise a longer history
		// alone can create apparent entrants. Restore the full history for output.
		tx, e := db.BeginTx(ctx, nil)
		if e != nil {
			return nil, e
		}
		defer tx.Rollback()
		_, err = tx.ExecContext(ctx, `delete from sessions where seq < (select seq from clock) -
		 (select max(seq)-min(seq) from sessions where date<=?);
		 delete from quotes where seq not in (select seq from sessions);
		 delete from members`, p.Anchor)
		if err == nil {
			var picked []ReviewMember
			if picked, err = reviewPick(ctx, db, p.Pick); err == nil {
				codes = uniqueMemberCodes(picked)
			}
		}
		if e = tx.Rollback(); e != nil {
			return nil, e
		}
	} else {
		codes, err = s.reviewCodes(ctx, MarketReviewInput{Pool: strings.TrimPrefix(p.Selection, "pool:")}, day)
	}
	if err != nil {
		return nil, err
	}
	now := map[string]bool{}
	for _, c := range codes {
		now[c] = true
	}
	left := []string{}
	unavailable := []string{}
	quotes, _, err := reviewRead(ctx, db, "select code from latest", 0)
	if err != nil {
		return nil, err
	}
	present := map[string]bool{}
	for _, q := range quotes {
		present[q["code"].(string)] = true
	}
	fixed := uniqueMemberCodes(p.Members)
	for _, code := range fixed {
		if !now[code] {
			if !present[code] {
				unavailable = append(unavailable, code)
			} else {
				left = append(left, code)
			}
		}
		delete(now, code)
	}
	added := []string{}
	for c := range now {
		added = append(added, c)
	}
	slices.Sort(added)
	if _, err = db.ExecContext(ctx, "create table changes(code text primary key,change text)"); err != nil {
		return nil, err
	}
	for label, list := range map[string][]string{"entered": added, "exited": left, "unavailable": unavailable} {
		for _, c := range list {
			if _, err = db.ExecContext(ctx, "insert into changes values(?,?)", c, label); err != nil {
				return nil, err
			}
		}
	}
	return map[string]any{"entered": len(added), "exited": len(left), "unavailable": len(unavailable), "retained": len(fixed) - len(left) - len(unavailable)}, nil
}

func (s AnomalySource) ReviewMarket(ctx context.Context, in MarketReviewInput) (Packet, *ReviewPlan, error) {
	if err := in.validate(); err != nil {
		return Packet{}, nil, err
	}
	params := map[string]any{"date": in.Date, "view": in.View, "days": in.Days, "limit": in.Limit, "sql": in.SQL, "pick": in.Pick, "codes": in.Codes, "pool": in.Pool, "group": in.Group, "neighbors": in.Neighbors}
	pct := "百分数（3.5 表示 3.5%）"
	p := Packet{Layer: "frozen", Provider: text("tdx.day"), Projection: "review_market", Params: params, Status: contract.StatusUnavailable, Errors: map[string]string{}, Note: text("仅用指定截止日以内的定稿归档，可能含修订。价格未复权，跨除权或缺档须另核。t=0 是当前截止日。自定义 SQL 的别名及换算单位由查询定义。"), Units: map[string]string{"o": "元", "h": "元", "l": "元", "c": "元", "prev": "元", "vwap": "元", "level": "元", "shares": "股", "yuan": "元", "amount_yuan": "元", "amount_delta": "元", "amount20": "元", "ret": pct, "ret5": pct, "gap": pct, "body": pct, "low_pct": pct, "from_high": pct, "location": pct, "vwap_gap": pct, "median_pct": pct, "drawdown_pct": pct, "median_ret_pct": pct, "amount_change_pct": pct, "gap_pp": "百分点", "n": "只"}}
	fail := func(msg string) (Packet, *ReviewPlan, error) { p.Errors["history"] = msg; return p, nil, nil }
	n := in.Days
	start := ""
	if in.Plan != nil {
		start = in.Plan.Start
	}
	earliest := in.Anchor
	if start != "" {
		earliest = start
	}
	if earliest != "" {
		a, _ := time.Parse(time.DateOnly, earliest)
		b, _ := time.Parse(time.DateOnly, in.Date)
		n = max(n, int(b.Sub(a).Hours()/24)+1)
	}
	if in.View != "schema" && (s.Standalone || s.HistoryDB == "") {
		var ready bool
		ctx, ready = prepareDailyWindow(ctx, &p, resolve.SystemClock(), in.Date, n+19, nil,
			[]string{"review", "market", "--date", in.Date, "--days", strconv.Itoa(in.Days), "--view", in.View})
		if !ready {
			return p, nil, nil
		}
	}
	ctx = resolve.WithOffline(ctx)
	dates, gaps, err := reviewDates(ctx, in.Date, n+19)
	if err != nil {
		return fail(err.Error())
	}
	if start == "" {
		start = dates[max(0, len(dates)-in.Days)]
		if in.Anchor != "" && in.Anchor < start {
			start = in.Anchor
		}
	}
	if err = in.resolveScope(start); err != nil {
		return p, nil, err
	}
	idx := slices.Index(dates, start)
	if idx < 0 || !slices.Contains(dates, in.Anchor) {
		return fail("窗口或固定名单日期不在交易日序列中")
	}
	dates = dates[max(0, idx-19):]
	db, closeDB, err := openReviewDB(ctx)
	if err != nil {
		return p, nil, err
	}
	defer closeDB()
	needPools, needFeedback := reviewNeeds(in)
	plan := in.Plan
	var history []reviewDay
	outcome := "unscored"
	if in.Expect != "" {
		outcome = "pending"
		if in.Date >= in.Due {
			outcome = "unknown"
		}
	}
	var proof map[string]any
	var coverage map[string]any
	poolsFetched := map[string]string{}
	backfilledDays := []string{}
	missingPools := []string{}
	for seq, day := range dates {
		bars, indexes, e := readReviewDay(ctx, day)
		if e != nil {
			if day == in.Date || day == in.Anchor {
				return fail(day + ": " + e.Error())
			}
			gaps = append(gaps, day+" 缺日线，未补值")
		}
		history = append(history, bars)
		if len(history) > 20 {
			history[0] = nil
			history = history[1:]
		}
		if day < start {
			continue
		}
		if err = appendReviewDay(ctx, db, day, seq, history, indexes); err != nil {
			return p, nil, err
		}
		if needPools {
			status, fetchedAt, e := appendReviewPools(ctx, db, day, seq)
			if e != nil {
				return p, nil, e
			}
			if status == contract.StatusUnavailable {
				missingPools = append(missingPools, day)
			} else {
				poolsFetched[day] = fetchedAt
				if backfilled(day, fetchedAt) {
					backfilledDays = append(backfilledDays, day)
				}
			}
		}
		if day == in.Anchor {
			if plan == nil {
				v, e := s.freezeReview(ctx, db, in, start)
				if e != nil {
					return p, nil, e
				}
				plan = &v
			}
			if len(plan.Members) == 0 && in.Save && plan.Scope != "market" {
				return p, nil, fmt.Errorf("不能保存空名单")
			}
			if err = installReviewMembers(ctx, db, *plan); err != nil {
				return p, nil, err
			}
			if strings.HasPrefix(plan.Selection, "current_watchlist:") {
				gaps = append(gaps, "自选组为保存时名单，不能证明历史成分")
			}
			rows, digest, e := reviewAnchorDigest(ctx, db, plan.Scope)
			if e != nil {
				return p, nil, e
			}
			if in.Save && in.Plan == nil {
				plan.EvidenceMeta = &ReviewEvidenceMeta{WindowStart: start, WindowEnd: in.Date, AnchorRows: rows, AnchorDigest: digest}
			} else if in.Plan != nil && plan.EvidenceMeta != nil && (plan.EvidenceMeta.AnchorRows != rows || plan.EvidenceMeta.AnchorDigest != digest) {
				gaps = append(gaps, fmt.Sprintf("固定日 %s 归档与签发时不一致（%d→%d 行或内容摘要不同），结算基于现行定稿，非签发时原样", plan.Anchor, plan.EvidenceMeta.AnchorRows, rows))
			}
		}
		// Evaluate before appending any later date, even when replaying after expiry.
		if in.Expect != "" && day == in.Due && bars != nil {
			if needFeedback {
				if err = materializeReviewFeedback(ctx, db); err != nil {
					return p, nil, err
				}
			}
			outcome, proof, err = evaluateReview(ctx, db, in.Expect)
			if err != nil {
				return p, nil, err
			}
			outcome, coverage, gaps, err = reviewDueCoverage(ctx, db, plan, in.Expect, outcome, proof, gaps)
			if err != nil {
				return p, nil, err
			}
		}
	}
	if needFeedback {
		if err = materializeReviewFeedback(ctx, db); err != nil {
			return p, nil, err
		}
	}
	conceptsAsOf := ""
	if reviewNeedsPanorama(in) {
		if len(dates) > 1 {
			if conceptsAsOf, err = loadPanoramaAttr(ctx, db, dates[len(dates)-2]); err != nil {
				return p, nil, err
			}
		}
		if conceptsAsOf == "" {
			gaps = append(gaps, "截止日前一交易日及以前 10 个交易日内无完整概念快照，概念关系缺")
		}
		missing, partial, err := loadPanoramaMinute(ctx, db)
		if err != nil {
			return p, nil, err
		}
		if len(missing) > 0 {
			gaps = append(gaps, fmt.Sprintf("%d 个交易日本地没有分时特征（%s 至 %s），分时关系在这些日子缺值；data collect --domain minute 回补最近 60 个交易日",
				len(missing), missing[0], missing[len(missing)-1]))
		}
		if len(partial) > 0 {
			gaps = append(gaps, "分时特征有批次未取到的交易日（data collect --domain minute 会重取）："+strings.Join(partial, ","))
		}
		if err = materializePanorama(ctx, db); err != nil {
			return p, nil, err
		}
	}
	if len(missingPools) > 0 {
		gaps = append(gaps, "四池缺档："+strings.Join(missingPools, ",")+"，相关列为空，未用其他日期替代")
	}
	if len(backfilledDays) > 0 {
		gaps = append(gaps, fmt.Sprintf("%d 个交易日的四池于次日或更晚采集（补录档），不能证明当晚可得：%s", len(backfilledDays), strings.Join(backfilledDays, ",")))
	}
	if plan != nil && in.Save && in.Plan == nil && plan.EvidenceMeta != nil && len(poolsFetched) > 0 {
		plan.EvidenceMeta.PoolsFetchedAt = map[string]string{}
		for d, f := range poolsFetched {
			if d <= plan.Anchor {
				plan.EvidenceMeta.PoolsFetchedAt[d] = f
			}
		}
	}
	if plan != nil && in.Plan != nil && plan.EvidenceMeta != nil {
		changed := []string{}
		for d, f := range plan.EvidenceMeta.PoolsFetchedAt {
			if now, ok := poolsFetched[d]; ok && now != f {
				changed = append(changed, d)
			}
		}
		slices.Sort(changed)
		if len(changed) > 0 {
			gaps = append(gaps, "四池归档采集时点与签发时不同（已修订）："+strings.Join(changed, ","))
		}
	}
	if plan != nil && in.Save && in.Plan == nil {
		plan.Digest = plan.fingerprint()
	}
	if in.Save && in.Expect != "" {
		if _, _, err = evaluateReview(ctx, db, in.Expect); err != nil {
			return p, nil, fmt.Errorf("预见表达式在保存日试算失败: %w", err)
		}
	}
	if outcome == "unknown" {
		gaps = append(gaps, "到期日或预见结果不可判定，未用其他日期替代")
	}
	evidence := map[string]any{"outcome": outcome, "proof": proof, "thesis": plan.Thesis, "due": plan.Due, "expect": plan.Expect, "issued": plan.Issued, "amount_scope": amountScopeAllA}
	for k, v := range map[string]string{"layer": plan.Layer, "parent_digest": plan.ParentDigest, "revision": plan.Revision} {
		if v != "" {
			evidence[k] = v
		}
	}
	all := in.ScopeMode == scopeDailyMarket
	evidence["due_coverage"] = coverage
	switch in.View {
	case "groups":
		evidence["context"] = "按固定日 cohort 逐日对照，成员不换。分母分别看 observed、comparable、vwap_n、amount_n。"
	case "decisions":
		evidence["context"] = "决策晚到下一开盘的 prior_gap_pct 已由原持有人承担。续持相对开盘退出看 open_to_open_pct，拆为 first_body_pct 和 exit_gap_pct 复合。未含成本和分红，未验证成交。一价日另标，跨基准变化须核对。"
	case "relative":
		evidence["context"] = "固定名单含本人，按 cohort 分别排名。day_rank 按当日涨幅，position_rank 按距固定价涨幅。touches / breaches 累计固定日之后可比日最低恰好触及 / 跌破次数。均价差与成交额变化另列。"
	case "track":
		evidence["context"] = "收盘等于参考价计守住。缺档或价格基准变化后停止跨段比较。逐股查 track，原始参考价为 frozen_level。"
	case "reactions":
		evidence["context"] = "从阶段收盘高点算到首次收复。open 尚未收复，interrupted 中断。others_at_or_above 按同 cohort 其他成员各自固定参考价计算。"
	case "peers":
		evidence["context"] = "按截止日前完整窗口内相对全市场中位涨幅的相关性找同伴。gap_pp 为当日涨幅减同伴中位数，未调整波动。"
	case "regime":
		evidence["context"] = "逐日全市场过程：广度、成交额变化、昨日成交额前 50 今日承接（收在均价上家数、开到收中位）、四池梯队与昨日连板晋级（以当日涨停池确认）。只描述，不打分。"
	case "feedback":
		evidence["context"] = "已结算的参与方式反馈：信号日收盘可知的分组，s+1 开盘买、s+2 开盘卖；只计 s+2 不晚于截止日的样本，一字买不到计 blocked，跨基准不计收益。active50 为前一日成交额前 50。建议 --days 15 以上。"
		rolling := map[string]any{}
		for _, k := range []int{5, 10} {
			rows, _, e := reviewRead(ctx, db, reviewFeedbackRolling(k), 0)
			if e != nil {
				return p, nil, e
			}
			rolling[fmt.Sprintf("last%d", k)] = rows
		}
		evidence["rolling"] = rolling
	case "panorama":
		evidence["context"] = "固定几条关系，逐条给今日值、昨日值、在此前各日（不含今日）中的分位与至少同样极端的天数（as_extreme_days / window_days）。" +
			"按头条的罕见程度排序；分组各取自身最罕见的 3 个，是从 groups_compared 个里挑出的，存在多重比较。不打分、不贴标签、不含新闻。" +
			"概念成员用截止日前一交易日及以前最新快照回套窗口各日，窗口内成分变动未还原。下钻把 drill 里的 SQL 交给 --sql。建议 --days 60。"
		if conceptsAsOf != "" {
			evidence["concepts_as_of"] = conceptsAsOf
		}
	case "summary", "inspect":
		if all {
			evidence["context"] = "逐日全市场。固定名单数仅描述固定日，实际分母看各日。"
		}
	}
	evidence["scope"] = "只核对到期表达式。解释、成交、退出窗口与净收益需单独验证。"
	if plan.Reference != "" {
		evidence["reference"] = plan.Reference
		evidence["stance"] = plan.Stance
		if (plan.Stance == "aligned" || plan.Stance == "opposed") && (outcome == "hit" || outcome == "miss") {
			evidence["relative_result"] = plan.Stance + "_" + outcome
		}
	}
	if plan.Pick != "" || strings.HasPrefix(plan.Selection, "pool:") {
		changes, e := s.reviewMovement(ctx, db, *plan, in.Date)
		if e != nil {
			gaps = append(gaps, "无法重算当日名单，固定名单保留。"+e.Error())
		}
		evidence["membership_change"] = changes
		params["pick"] = plan.Pick
	}
	var absent, noLevel int
	err = db.QueryRowContext(ctx, "select count(*) filter(where q.code is null),count(*) filter(where m.level is null) from members m left join latest q using(code)").Scan(&absent, &noLevel)
	if err != nil {
		return p, nil, err
	}
	if absent > 0 || noLevel > 0 {
		gaps = append(gaps, fmt.Sprintf("名单中截止日缺行情 %d 只，缺参考价 %d 只", absent, noLevel))
	}
	query, err := in.query(all)
	if err != nil {
		return p, nil, err
	}
	var rows, quality []map[string]any
	var more bool
	switch in.View {
	case "peers":
		var missing []string
		rows, more, missing, err = reviewPeers(ctx, db, *plan, in.Neighbors, in.Limit)
		gaps = append(gaps, missing...)
	case "panorama":
		if rows, quality, err = reviewPanorama(ctx, db); err == nil {
			for _, q := range quality {
				if q["today"] != true {
					gaps = append(gaps, fmt.Sprintf("%v 截止日无观测", q["relation"]))
				} else if w, _ := q["window_days"].(int); w < 20 {
					gaps = append(gaps, fmt.Sprintf("%v 此前只有 %d 日可比，罕见程度不稳", q["relation"], w))
				}
			}
		}
	default:
		rows, more, err = reviewRead(ctx, db, query, in.Limit)
	}
	if err != nil {
		return p, nil, err
	}
	if rows == nil {
		rows = []map[string]any{}
	}
	if more {
		gaps = append(gaps, "结果按 limit 截断。增大 --limit 或使用 --limit 0 导出全部，SQL 可自行排序分页")
	}
	params["anchor"] = plan.Anchor
	if in.Control != "" {
		params["control"] = in.Control
		params["metric"] = in.Metric
		params["min_cell"] = in.MinCell
		evidence["comparison"] = "在固定日有行情的股票中，按固定日特征分层。差值为名单内减名单外。common 只缩小到共同样本，adjusted 再统一层权重。比例差为百分点。"
		for _, r := range rows {
			if r["adjusted_diff"] == nil {
				gaps = append(gaps, "部分日期没有共同覆盖，调整值为空")
				break
			}
		}
	}
	params["level"] = plan.Level
	mode := in.ScopeMode
	if mode == scopeLookback && start == plan.Anchor {
		mode = "cutoff_snapshot"
	}
	if mode == scopeLookback && (plan.Selection == "pick" || strings.HasPrefix(plan.Selection, "pool:")) {
		gaps = append(gaps, "名单按截止日结果选出，截止日之前的行是回看，含结果日筛选，不能当作事前可知")
	}
	process := map[string]any{"start": start, "selection": plan.Selection, "scope_mode": mode, "member_count": len(plan.Members), "missing_today": absent, "missing_level": noLevel, "truncated": more}
	if plan.Scope != "" {
		process["scope"] = plan.Scope
	}
	if in.Save || in.Plan != nil {
		process["record_digest"] = plan.Digest
		process["saved_at"] = plan.SavedAt
		process["frozen_anchor"] = plan.Anchor
		process["member_preview"] = plan.Members[:min(10, len(plan.Members))]
		process["all_members_sql"] = "select * from members order by code,cohort"
		if plan.EvidenceMeta != nil {
			process["evidence_meta"] = plan.EvidenceMeta
		}
	}
	p.AsOf = text(in.Date)
	p.Status = contract.StatusOK
	if len(rows) == 0 {
		p.Status = contract.StatusEmpty
	}
	if len(gaps) > 0 {
		p.Status = contract.StatusPartial
	}
	state := map[string]any{"rows": rows, "returned": len(rows)}
	if quality != nil {
		// 数据质量单列在前：每条关系今日有没有观测、样本数、可比天数。
		state["quality"] = quality
	}
	p.Data = &Result{CurrentState: state, Process: process, Evidence: evidence, Gaps: gaps}
	return p, plan, nil
}

const (
	scopeDailyMarket  = "daily_market"
	scopeLookback     = "lookback_from_cutoff"
	scopeFixedForward = "fixed_forward"
)

func reviewTrackFamily(view string) bool {
	return slices.Contains([]string{"track", "reactions", "relative", "groups", "decisions"}, view)
}

// resolveScope 先定样本语义，再定固定日。显式 --scope-mode / --anchor 优先；
// 未显式时按视图取默认，且默认与是否 --save 无关：--save 不得悄悄改变固定日或名单。
func (in *MarketReviewInput) resolveScope(start string) error {
	noSelector := len(in.Codes) == 0 && in.Pool == "" && in.Group == "" && in.Pick == ""
	if p := in.Plan; p != nil {
		switch {
		case p.Scope == "market":
			in.ScopeMode = scopeDailyMarket
		case p.Anchor < in.Date:
			in.ScopeMode = scopeFixedForward
		default:
			in.ScopeMode = scopeLookback
		}
		return nil
	}
	mode := in.ScopeMode
	if mode == "" && in.Anchor != "" {
		mode = scopeFixedForward
		if in.Anchor == in.Date {
			mode = scopeLookback
		}
	}
	if mode == "" {
		switch {
		case reviewTrackFamily(in.View) && in.Pick == "" && in.Pool == "":
			mode = scopeFixedForward
		case noSelector && slices.Contains([]string{"summary", "inspect", "rows", "regime", "feedback", "panorama"}, in.View):
			mode = scopeDailyMarket
		default:
			mode = scopeLookback
		}
		if in.Save && mode == scopeFixedForward {
			return fmt.Errorf("%s 视图不加 --save 时从窗口首日 %s 固定名单；保存原判须显式给 --anchor 或 --scope-mode", in.View, start)
		}
		if in.Save && noSelector && mode != scopeDailyMarket {
			return fmt.Errorf("不选人时 --save 只保存不冻结成员的市场层原判；请给出名单，或显式 --scope-mode daily_market")
		}
	}
	if in.View == "panorama" && mode != scopeDailyMarket {
		return fmt.Errorf("panorama 逐日看全市场，不能给名单或更早的 --anchor")
	}
	switch mode {
	case scopeDailyMarket:
		if !noSelector || (in.Anchor != "" && in.Anchor != in.Date) {
			return fmt.Errorf("daily_market 逐日看全市场，不能同时给名单或更早的 --anchor")
		}
		if reviewTrackFamily(in.View) || in.View == "peers" || in.View == "compare" {
			return fmt.Errorf("daily_market 不冻结成员，%s 视图需要名单", in.View)
		}
		in.Anchor = in.Date
	case scopeLookback:
		if in.Anchor != "" && in.Anchor != in.Date {
			return fmt.Errorf("lookback_from_cutoff 在截止日固定名单，--anchor 须等于 --date")
		}
		in.Anchor = in.Date
	case scopeFixedForward:
		if in.Anchor == "" {
			in.Anchor = start
		}
		if in.Save && noSelector {
			return fmt.Errorf("fixed_forward 保存时须给出名单，不冻结全市场成员")
		}
	}
	in.ScopeMode = mode
	return nil
}

// reviewMarketMinCoverage 市场层原判的到期覆盖下限。A 股单日停牌通常不到 1%，
// 缺一个交易所或半份归档会远低于此值；表达式自带 min_coverage 时另按其声明核对。
const reviewMarketMinCoverage = 0.98

// reviewDueCoverage 在到期日核对样本覆盖，覆盖不足时保守记 unknown，不以缺数冒充命中或落空。
func reviewDueCoverage(ctx context.Context, db *sql.Conn, plan *ReviewPlan, expect, outcome string, proof map[string]any, gaps []string) (string, map[string]any, []string, error) {
	var coverage map[string]any
	if plan.Scope == "market" {
		// 分母是固定日有行情的全市场股票；到期日仍有行情的比例低于门槛，多半是归档残缺而非停牌。
		v, _, err := reviewRead(ctx, db, `select count(*) expected,count(d.c) observed,count(d.c)-count(d.yuan) missing_amount
 from daily a left join latest d using(code) where a.date='`+plan.Anchor+`'`, 1)
		if err != nil {
			return outcome, nil, gaps, err
		}
		coverage = v[0]
		coverage["scope"] = "market"
		coverage["min_coverage"] = reviewMarketMinCoverage
		expected, _ := reviewNumber(coverage["expected"])
		observed, _ := reviewNumber(coverage["observed"])
		if expected == 0 || observed < reviewMarketMinCoverage*expected {
			outcome = "unknown"
			gaps = append(gaps, fmt.Sprintf("到期日全市场覆盖 %v/%v 低于 %v，疑似归档残缺，记为不可判定", observed, expected, reviewMarketMinCoverage))
		}
		if n, ok := reviewNumber(coverage["missing_amount"]); ok && n > 0 && amountWord.MatchString(expect) && n > (1-reviewMarketMinCoverage)*expected {
			outcome = "unknown"
			gaps = append(gaps, fmt.Sprintf("到期日 %v 只缺成交额，表达式引用均价或成交额，记为不可判定", n))
		}
	} else {
		v, _, err := reviewRead(ctx, db, "select count(*) expected,count(c) observed,count(level) comparable,count(c)-count(yuan) missing_amount from track where t=0", 1)
		if err != nil {
			return outcome, nil, gaps, err
		}
		coverage = v[0]
		if coverage["expected"] != coverage["observed"] || coverage["expected"] != coverage["comparable"] {
			outcome = "unknown"
			gaps = append(gaps, "到期名单行情或参考价不完整，保留表达式原值供核查")
		}
		if n, ok := reviewNumber(coverage["missing_amount"]); ok && n > 0 && amountWord.MatchString(expect) {
			outcome = "unknown"
			gaps = append(gaps, fmt.Sprintf("到期日 %v 只成员缺成交额，表达式引用均价或成交额，记为不可判定", n))
		}
	}
	if proof != nil {
		expected, okE := reviewNumber(proof["expected_n"])
		valid, okV := reviewNumber(proof["valid_n"])
		if okE && okV && expected > 0 {
			if valid < expected {
				if minCov, ok := reviewNumber(proof["min_coverage"]); ok {
					if valid/expected < minCov {
						outcome = "unknown"
						gaps = append(gaps, fmt.Sprintf("表达式声明覆盖 %v/%v 低于 min_coverage %v，记为不可判定", valid, expected, minCov))
					}
				} else {
					outcome = "unknown"
					gaps = append(gaps, fmt.Sprintf("表达式声明覆盖 %v/%v 不完整，记为不可判定（可返回 min_coverage 放宽）", valid, expected))
				}
			}
		}
	}
	return outcome, coverage, gaps, nil
}
