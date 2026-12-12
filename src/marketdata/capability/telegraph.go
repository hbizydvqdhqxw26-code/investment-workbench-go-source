package capability

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

const (
	telegraphProviderLocal = "本机市场快讯归档(telegraph_list)"
	telegraphSourceCLS     = "财联社电报"
)

// TelegraphInput controls market telegraph / CLS anchor article lookup.
type TelegraphInput struct {
	ArticleIDs []string `json:"article_ids,omitempty" jsonschema:"One or more CLS article_id / source_id values (e.g. from board_resonance sector_anchors)"`
	Date       string   `json:"date,omitempty" jsonschema:"Optional Shanghai calendar date YYYY-MM-DD (filters local telegraph_list)"`
	Keyword    string   `json:"keyword,omitempty" jsonschema:"Optional literal substring matched against title or content"`
	Source     string   `json:"source,omitempty" jsonschema:"Optional exact source filter, e.g. 财联社电报, 新浪财经, 外媒"`
	Limit      int      `json:"limit,omitempty" jsonschema:"Max rows returned (1 to 50, default 20)"`
}

type telegraphItem struct {
	SourceID string  `json:"source_id"`
	Source   string  `json:"source"`
	Time     *string `json:"time"`
	Title    string  `json:"title"`
	Content  string  `json:"content"`
	URL      string  `json:"url,omitempty"`
	IsRed    bool    `json:"is_red,omitempty"`
}

// Telegraph reads full market telegraph articles (including CLS anchor article_ids)
// from the local read-only telegraph_list archive with an optional live CLS roll fallback.
func (s AnomalySource) Telegraph(ctx context.Context, in TelegraphInput) (Packet, error) {
	if err := ctx.Err(); err != nil {
		return Packet{}, err
	}
	ids := normalizeTelegraphIDs(in.ArticleIDs)
	rawDate := strings.TrimSpace(in.Date)
	day := ""
	if rawDate != "" {
		day = normYMD10(rawDate)
	}
	keyword := strings.TrimSpace(in.Keyword)
	source := strings.TrimSpace(in.Source)
	limit := in.Limit
	if limit == 0 {
		limit = 20
	}
	params := map[string]any{
		"article_ids": ids,
		"date":        day,
		"keyword":     keyword,
		"source":      source,
		"limit":       limit,
	}
	p := Packet{
		Layer:      "frozen",
		Provider:   text(telegraphProviderLocal),
		Projection: "telegraph",
		Status:     contract.StatusUnavailable,
		Params:     params,
		Errors:     map[string]string{},
		Units:      map[string]string{"returned": contract.UnitRecord, "total_matches": contract.UnitRecord},
		Note:       text("按编号或上海日期/关键词读取本机市场快讯归档（财联社电报/新浪财经/外媒，含正文），时间已统一换算为上海时间；缺失编号或缺少近期快讯时可在线读取财联社近期快讯。"),
	}
	if len(ids) > 50 {
		p.Errors["article_ids"] = "单次最多查询 50 个快讯编号"
	}
	if rawDate != "" && !validDay(day) {
		p.Errors["date"] = "date 须为有效上海日期 YYYY-MM-DD"
	}
	if limit < 1 || limit > 50 {
		p.Errors["limit"] = "limit 须在 1 至 50 之间"
	}
	if len(p.Errors) > 0 {
		return p, nil
	}

	items := []telegraphItem{}
	gaps := []string{}
	localOK := false
	onlineUsed := false
	var localErr error

	if len(ids) > 0 {
		foundByID := map[string][]telegraphItem{}
		if s.HistoryDB != "" {
			localMap, err := readTelegraphByIDsSQLite(ctx, s.HistoryDB, ids, source)
			if err != nil {
				if ctx.Err() != nil {
					return Packet{}, ctx.Err()
				}
				localErr = err
				gaps = append(gaps, "本机快讯库不可用："+err.Error())
			} else {
				localOK = true
				for k, v := range localMap {
					foundByID[k] = v
				}
			}
		} else {
			gaps = append(gaps, "未配置本机快讯归档路径")
		}

		missing := missingTelegraphIDsMulti(ids, foundByID)
		if len(missing) > 0 && !resolve.Offline(ctx) && (source == "" || source == telegraphSourceCLS) {
			rollRows, err := fetchCLSRollTelegraphs(ctx)
			if err != nil {
				gaps = append(gaps, "财联社在线快讯缓存不可用："+err.Error())
			} else {
				onlineUsed = true
				if writeErr := s.saveTelegraphs(ctx, rollRows); writeErr != nil {
					gaps = append(gaps, "本次快讯未持久化："+writeErr.Error())
				}
				want := make(map[string]bool, len(missing))
				for _, id := range missing {
					want[id] = true
				}
				for _, r := range rollRows {
					sid := strings.TrimSpace(r.SourceID)
					if sid != "" && want[sid] {
						foundByID[sid] = append(foundByID[sid], telegraphItem{
							SourceID: sid,
							Source:   r.Source,
							Time:     text(r.Time),
							Title:    r.Title,
							Content:  r.Content,
							URL:      r.URL,
							IsRed:    r.IsRed,
						})
					}
				}
			}
		}

		for _, id := range ids {
			if matched := foundByID[id]; len(matched) > 0 {
				items = append(items, matched...)
			}
		}
		stillMissing := missingTelegraphIDsMulti(ids, foundByID)
		if len(stillMissing) > 0 {
			gaps = append(gaps, "以下编号未在本机归档与在线近期快讯中找到："+strings.Join(stillMissing, ", "))
		}
		if len(items) == 0 && !localOK && !onlineUsed {
			if localErr != nil {
				p.Errors["telegraph"] = localErr.Error()
			} else {
				p.Errors["telegraph"] = "本机快讯归档未配置且在线快讯兜底不可用"
			}
			return p, nil
		}
		if onlineUsed {
			if localOK {
				p.Provider = text(telegraphProviderLocal + " + 财联社实时缓存")
			} else {
				p.Provider = text("财联社实时缓存")
			}
			p.Layer = "live"
		}
		if len(items) == 0 {
			p.Status = contract.StatusEmpty
		} else if len(stillMissing) > 0 || len(gaps) > 0 {
			p.Status = contract.StatusPartial
		} else {
			p.Status = contract.StatusOK
		}
		p.AsOf = latestTelegraphTime(items)
		p.Data = &Result{
			CurrentState: map[string]any{
				"requested_ids": len(ids),
				"returned":      len(items),
				"missing_ids":   stillMissing,
				"rows":          items,
			},
			Process: items,
			Evidence: map[string]any{
				"table":       "telegraph_list",
				"local_ok":    localOK,
				"online_used": onlineUsed,
			},
			Gaps: gaps,
		}
		return p, nil
	}

	// Filter mode: date / keyword / source / latest from local telegraph_list.
	rows, totalMatched, truncated, err := queryTelegraphArchiveSQLite(ctx, s.HistoryDB, day, keyword, source, limit)
	if len(rows) == 0 && s.Standalone && !resolve.Offline(ctx) &&
		(source == "" || source == telegraphSourceCLS) &&
		(day == "" || day == resolve.SystemClock().Now().In(market.TradingLocation).Format(time.DateOnly)) {
		rollRows, fetchErr := fetchCLSRollTelegraphs(ctx)
		if fetchErr != nil {
			gaps = append(gaps, "财联社在线快讯不可用："+fetchErr.Error())
			if err == nil {
				err = fetchErr
			}
		} else {
			p.Layer = resolve.LayerLive
			p.Provider = text("财联社实时缓存")
			err = nil
			totalMatched = 0
			if writeErr := s.saveTelegraphs(ctx, rollRows); writeErr != nil {
				gaps = append(gaps, "本次快讯未持久化："+writeErr.Error())
			}
			for _, r := range rollRows {
				if day != "" && !strings.HasPrefix(r.Time, day+" ") ||
					keyword != "" && !strings.Contains(r.Title, keyword) && !strings.Contains(r.Content, keyword) {
					continue
				}
				totalMatched++
				if len(rows) < limit {
					rows = append(rows, telegraphItem{r.SourceID, r.Source, text(r.Time), r.Title, r.Content, r.URL, r.IsRed})
				}
			}
			truncated = totalMatched > limit
		}
	}
	if err != nil {
		if ctx.Err() != nil {
			return Packet{}, ctx.Err()
		}
		p.Errors["telegraph"] = err.Error()
		return p, nil
	}
	p.AsOf = latestTelegraphTime(rows)
	if len(rows) == 0 {
		p.Status = contract.StatusEmpty
	} else if len(gaps) > 0 {
		p.Status = contract.StatusPartial
	} else {
		p.Status = contract.StatusOK
	}
	p.Data = &Result{
		CurrentState: map[string]any{
			"total_matches": totalMatched,
			"returned":      len(rows),
			"truncated":     truncated,
			"rows":          rows,
		},
		Process:  rows,
		Evidence: map[string]any{"table": "telegraph_list", "timezone": "Asia/Shanghai"},
		Gaps:     gaps,
	}
	return p, nil
}

// TelegraphCollectResult 一次财联社近期快讯留存：本次取到的条数与其中最早、最晚的上海时间。
type TelegraphCollectResult struct {
	Fetched  int    `json:"fetched"`
	Earliest string `json:"earliest,omitempty"`
	Latest   string `json:"latest,omitempty"`
	Gap      string `json:"gap,omitempty"`
}

// CollectCLSTelegraphs 读取财联社近期快讯缓存并写入 db 的 telegraph_list（与按需查询的在线补读同一写法）。
// 缓存只有最近一段，两次之间的空档由调用方按 Earliest 与上次 Latest 判定。
func CollectCLSTelegraphs(ctx context.Context, db *sql.DB) (TelegraphCollectResult, error) {
	var result TelegraphCollectResult
	rows, err := fetchCLSRollTelegraphs(ctx)
	if err != nil {
		return result, err
	}
	if err := (AnomalySource{ArchiveDB: db}).saveTelegraphs(ctx, rows); err != nil {
		return result, err
	}
	for _, row := range rows {
		if row.Time == "" || row.SourceID == "" {
			continue
		}
		result.Fetched++
		if result.Earliest == "" || row.Time < result.Earliest {
			result.Earliest = row.Time
		}
		if row.Time > result.Latest {
			result.Latest = row.Time
		}
	}
	return result, nil
}

func (s AnomalySource) saveTelegraphs(ctx context.Context, rows []DesktopTelegraphRow) error {
	if s.ArchiveDB == nil || resolve.Offline(ctx) {
		return nil
	}
	tx, err := s.ArchiveDB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// 正文更长才改标题、正文、链接与焦点标记；正文状态另外推进（待补 → 已补或源端无正文），已补全的不回退。
	const longer = "length(excluded.content) > length(COALESCE(telegraph_list.content, ''))"
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO telegraph_list
		(source_id, source, time, data_time, title, content, url, is_red, body_status)
		VALUES (?,?,?,?,?,?,?,?,?) ON CONFLICT(source, source_id) DO UPDATE SET
		title = CASE WHEN `+longer+` THEN excluded.title ELSE telegraph_list.title END,
		content = CASE WHEN `+longer+` THEN excluded.content ELSE telegraph_list.content END,
		url = CASE WHEN `+longer+` THEN excluded.url ELSE telegraph_list.url END,
		is_red = CASE WHEN `+longer+` THEN excluded.is_red ELSE telegraph_list.is_red END,
		body_status = CASE WHEN `+longer+` OR COALESCE(telegraph_list.body_status, '') <> 'complete'
			THEN excluded.body_status ELSE telegraph_list.body_status END
		WHERE (`+longer+` OR COALESCE(telegraph_list.body_status, '') NOT IN ('complete', excluded.body_status))
			AND telegraph_list.deleted_at IS NULL`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	// The archive orders rows by insertion ID descending; the roll is newest first.
	for i := len(rows) - 1; i >= 0; i-- {
		row := rows[i]
		if row.Time == "" || row.SourceID == "" {
			continue
		}
		at, err := time.ParseInLocation(time.DateTime, row.Time, market.TradingLocation)
		if err != nil {
			continue
		}
		status := row.BodyStatus
		if status == "" {
			status = TelegraphBodyComplete
		}
		if _, err := stmt.ExecContext(ctx, row.SourceID, row.Source, row.Time, at.Format(time.RFC3339),
			row.Title, row.Content, row.URL, row.IsRed, status); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func normalizeTelegraphIDs(raw []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		for _, part := range strings.Split(entry, ",") {
			id := strings.TrimSpace(part)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func missingTelegraphIDs(ids []string, found map[string]telegraphItem) []string {
	out := []string{}
	for _, id := range ids {
		if _, ok := found[id]; !ok {
			out = append(out, id)
		}
	}
	return out
}

func missingTelegraphIDsMulti(ids []string, found map[string][]telegraphItem) []string {
	out := []string{}
	for _, id := range ids {
		if len(found[id]) == 0 {
			out = append(out, id)
		}
	}
	return out
}

func latestTelegraphTime(items []telegraphItem) *string {
	var best string
	for _, it := range items {
		if it.Time != nil && *it.Time > best {
			best = *it.Time
		}
	}
	return text(best)
}

func readTelegraphByIDsSQLite(ctx context.Context, path string, ids []string, source string) (map[string][]telegraphItem, error) {
	out := make(map[string][]telegraphItem, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	db, err := openArchiveSQLite(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	source = strings.TrimSpace(source)
	phIDs := make([]string, len(ids))
	args := make([]any, 0, len(ids)*2+1)
	for i, id := range ids {
		phIDs[i] = "?"
		args = append(args, id)
	}
	matchClause := "source_id IN (" + strings.Join(phIDs, ",") + ")"
	if source == "" || source == telegraphSourceCLS {
		phURLs := make([]string, len(ids))
		for i, id := range ids {
			phURLs[i] = "?"
			args = append(args, "https://www.cls.cn/telegraph/"+id)
		}
		matchClause = "(" + matchClause + " OR url IN (" + strings.Join(phURLs, ",") + "))"
	}
	where := "deleted_at IS NULL AND " + matchClause
	if source != "" {
		where += " AND source = ?"
		args = append(args, source)
	}
	query := `SELECT COALESCE(source_id, ''), COALESCE(source, ''), COALESCE(CAST(data_time AS TEXT), ''),
		COALESCE(title, ''), COALESCE(content, ''), COALESCE(url, ''), COALESCE(is_red, 0)
		FROM telegraph_list
		WHERE ` + where + `
		ORDER BY CASE WHEN source = '财联社电报' THEN 0 ELSE 1 END, id DESC`
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type compositeKey struct {
		source string
		id     string
	}
	seen := map[compositeKey]bool{}
	for rows.Next() {
		var sid, src, rawTime, title, content, link string
		var isRedInt int
		if err := rows.Scan(&sid, &src, &rawTime, &title, &content, &link, &isRedInt); err != nil {
			return nil, err
		}
		key := strings.TrimSpace(sid)
		if key == "" && strings.HasPrefix(link, "https://www.cls.cn/telegraph/") {
			key = strings.TrimPrefix(link, "https://www.cls.cn/telegraph/")
		}
		if key == "" {
			continue
		}
		ck := compositeKey{source: strings.TrimSpace(src), id: key}
		if seen[ck] {
			continue
		}
		seen[ck] = true
		var at *string
		if normalized, ok := normalizeArchiveTimestamp(rawTime, market.TradingLocation); ok {
			at = &normalized
		}
		out[key] = append(out[key], telegraphItem{
			SourceID: key,
			Source:   src,
			Time:     at,
			Title:    strings.TrimSpace(title),
			Content:  strings.TrimSpace(content),
			URL:      strings.TrimSpace(link),
			IsRed:    isRedInt != 0,
		})
	}
	return out, rows.Err()
}

func queryTelegraphArchiveSQLite(ctx context.Context, path, day, keyword, source string, limit int) ([]telegraphItem, int, bool, error) {
	db, err := openArchiveSQLite(path)
	if err != nil {
		return nil, 0, false, err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, 0, false, err
	}
	defer tx.Rollback()

	clauses := []string{"deleted_at IS NULL"}
	args := []any{}
	if source != "" {
		clauses = append(clauses, "source = ?")
		args = append(args, source)
	}
	if keyword != "" {
		clauses = append(clauses, "(instr(title, ?) > 0 OR instr(content, ?) > 0)")
		args = append(args, keyword, keyword)
	}
	if day != "" {
		// data_time 可能以非东八区本地时区偏移落库（如 -0500 EST），先在 SQL 按 ±1 天初筛，再在 Go 转上海时区精确匹配。
		parsed, err := time.Parse(time.DateOnly, day)
		if err != nil {
			return nil, 0, false, err
		}
		prevDay := parsed.AddDate(0, 0, -1).Format(time.DateOnly)
		nextDay := parsed.AddDate(0, 0, 1).Format(time.DateOnly)
		clauses = append(clauses, "substr(CAST(data_time AS TEXT), 1, 10) BETWEEN ? AND ?")
		args = append(args, prevDay, nextDay)
	}

	query := `SELECT COALESCE(source_id, ''), COALESCE(source, ''), COALESCE(CAST(data_time AS TEXT), ''),
		COALESCE(title, ''), COALESCE(content, ''), COALESCE(url, ''), COALESCE(is_red, 0)
		FROM telegraph_list WHERE ` + strings.Join(clauses, " AND ") + ` ORDER BY id DESC`
	if day == "" {
		// 无日期过滤时多取一条判断是否截断，避免无界全表扫出过多行。
		query += fmt.Sprintf(" LIMIT %d", limit+1)
	}
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, false, err
	}
	defer rows.Close()

	items := make([]telegraphItem, 0, min(limit, 50))
	totalMatched := 0
	truncated := false
	for rows.Next() {
		var sid, src, rawTime, title, content, link string
		var isRedInt int
		if err := rows.Scan(&sid, &src, &rawTime, &title, &content, &link, &isRedInt); err != nil {
			return nil, 0, false, err
		}
		var at *string
		if normalized, ok := normalizeArchiveTimestamp(rawTime, market.TradingLocation); ok {
			at = &normalized
		}
		if day != "" {
			if at == nil || !strings.HasPrefix(*at, day) {
				continue
			}
		}
		totalMatched++
		if len(items) < limit {
			items = append(items, telegraphItem{
				SourceID: strings.TrimSpace(sid),
				Source:   src,
				Time:     at,
				Title:    title,
				Content:  content,
				URL:      strings.TrimSpace(link),
				IsRed:    isRedInt != 0,
			})
		} else {
			truncated = true
			if day == "" {
				break
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, 0, false, err
	}
	return items, totalMatched, truncated, nil
}

// enrichSectorAnchors 用本机 telegraph_list（及在线近期缓存兜底）为财联社板块锚点批量补全标题与摘要。
func enrichSectorAnchors(ctx context.Context, historyDB string, anchors []DesktopSectorAnchor) error {
	if len(anchors) == 0 {
		return nil
	}
	ids := make([]string, 0, len(anchors))
	seen := make(map[string]bool, len(anchors))
	for _, a := range anchors {
		if a.ArticleID > 0 {
			id := strconv.Itoa(a.ArticleID)
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	found := map[string]telegraphItem{}
	var sourceErr error
	if historyDB != "" {
		if m, err := readTelegraphByIDsSQLite(ctx, historyDB, ids, telegraphSourceCLS); err == nil {
			for k, list := range m {
				if len(list) > 0 {
					found[k] = list[0]
				}
			}
		} else {
			sourceErr = err
		}
	}
	missing := missingTelegraphIDs(ids, found)
	if len(missing) > 0 && !resolve.Offline(ctx) {
		if rollRows, err := fetchCLSRollTelegraphs(ctx); err == nil {
			want := make(map[string]bool, len(missing))
			for _, id := range missing {
				want[id] = true
			}
			for _, r := range rollRows {
				sid := strings.TrimSpace(r.SourceID)
				if sid != "" && want[sid] {
					found[sid] = telegraphItem{
						SourceID: sid,
						Title:    strings.TrimSpace(r.Title),
						Content:  strings.TrimSpace(r.Content),
					}
				}
			}
		} else {
			sourceErr = err
		}
	}
	for i := range anchors {
		if anchors[i].ArticleID <= 0 {
			continue
		}
		if item, ok := found[strconv.Itoa(anchors[i].ArticleID)]; ok {
			anchors[i].Title = item.Title
			anchors[i].Brief = truncateRunes(item.Content, 180)
		}
	}
	if missing := missingTelegraphIDs(ids, found); len(missing) > 0 {
		if sourceErr != nil {
			return sourceErr
		}
		return fmt.Errorf("%d 条锚点未匹配到电报正文", len(missing))
	}
	return nil
}

func fetchCLSRollTelegraphs(ctx context.Context) ([]DesktopTelegraphRow, error) {
	var lastErr error
	for _, name := range []string{"telegraph", "telegraphList"} {
		endpoint := "https://www.cls.cn/api/cache?app=CailianpressWeb&name=" + name + "&os=web&sv=8.7.9"
		raw, err := market.SourceJSONGet(ctx, endpoint, "https://www.cls.cn/")
		if err != nil {
			lastErr = err
			continue
		}
		var res struct {
			Errno *int `json:"errno"`
			Data  struct {
				RollData []struct {
					ID       json.RawMessage `json:"id"`
					CTime    int64           `json:"ctime"`
					Title    string          `json:"title"`
					Content  string          `json:"content"`
					ShareURL string          `json:"shareurl"`
					Level    string          `json:"level"`
				} `json:"roll_data"`
			} `json:"data"`
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			lastErr = err
			continue
		}
		if res.Errno == nil || *res.Errno != 0 || len(res.Data.RollData) == 0 {
			lastErr = fmt.Errorf("财联社快讯缓存未返回有效 roll_data")
			continue
		}
		out := make([]DesktopTelegraphRow, 0, len(res.Data.RollData))
		for _, item := range res.Data.RollData {
			sid := strings.Trim(strings.TrimSpace(string(item.ID)), `"`)
			if sid == "" {
				continue
			}
			link := strings.TrimSpace(item.ShareURL)
			if link == "" {
				link = "https://www.cls.cn/telegraph/" + sid
			}
			at := ""
			if item.CTime > 0 {
				at = time.Unix(item.CTime, 0).In(market.TradingLocation).Format(contract.AsOfDateTimeLayout)
			}
			out = append(out, DesktopTelegraphRow{
				SourceID: sid,
				Source:   "财联社电报",
				Time:     at,
				Title:    strings.TrimSpace(item.Title),
				Content:  strings.TrimSpace(item.Content),
				URL:      link,
				IsRed:    item.Level != "C",
			})
		}
		return out, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("财联社快讯缓存不可用")
	}
	return nil, lastErr
}

func truncateRunes(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	return string(runes[:maxRunes]) + "…"
}
