package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
)

const maxMarkdownBytes = capability.DefaultPacketMaxBytes

type outputOpts struct {
	storeWarning string
	format       string
	fields       []string
	strictExit   bool
	boundRows    bool
}

func emitCapabilityPacket(out, stderr io.Writer, packet capability.Packet, opts outputOpts) error {
	if opts.boundRows {
		if err := capability.BoundPacketRows(&packet, "rows", capability.DefaultPacketMaxBytes, "请缩小查询范围或使用 --detail full"); err != nil {
			return err
		}
		if err := capability.BoundPacketRows(&packet, "hits", capability.DefaultPacketMaxBytes, "请缩小查询范围或使用 --detail full"); err != nil {
			return err
		}
	}
	raw, err := packet.JSON()
	if err != nil {
		return err
	}
	return emitRawPacket(out, stderr, raw, opts)
}

func emitRawPacket(out, stderr io.Writer, raw []byte, opts outputOpts) error {
	if opts.storeWarning != "" {
		var err error
		raw, err = contract.AppendPacketNote(raw, opts.storeWarning)
		if err != nil {
			return err
		}
	}
	if err := contract.ValidatePacket(raw); err != nil {
		return err
	}
	format := opts.format
	if format == "" {
		format = "json"
	}
	if format != "json" && format != "md" && format != "csv" {
		return flagErrorf("--format must be one of {json|md|csv}, got %q", format)
	}

	var packet map[string]any
	var rows []map[string]any
	var rowKey string
	var hasRows bool
	needDecode := format != "json" || len(opts.fields) > 0
	if needDecode {
		var err error
		packet, err = decodePacketUseNumber(raw)
		if err != nil {
			return err
		}
		rows, rowKey, hasRows = extractTabularRows(packet)
		if len(opts.fields) > 0 {
			if !hasRows {
				proj, _ := packet["projection"].(string)
				return flagErrorf("--fields is only supported for tabular projections (projection %q has no rows/hits table)", proj)
			}
			filtered, err := filterRowFields(packet, rows, opts.fields)
			if err != nil {
				return err
			}
			rows = filtered
			setTabularRows(packet, rowKey, rows, opts.fields)
		}
	}

	switch format {
	case "json":
		if len(opts.fields) > 0 {
			encoded, err := json.Marshal(packet)
			if err != nil {
				return err
			}
			if err := contract.ValidatePacket(encoded); err != nil {
				return err
			}
			if err := writeRawPacket(out, encoded); err != nil {
				return err
			}
		} else {
			if err := writeRawPacket(out, raw); err != nil {
				return err
			}
		}
	case "csv":
		if err := writePacketCSV(out, packet, rows, rowKey, opts.fields); err != nil {
			return err
		}
	case "md":
		if err := writePacketMarkdown(out, packet, rows, hasRows, opts.fields); err != nil {
			return err
		}
	}

	if opts.strictExit {
		code, summary := packetExitStatus(raw)
		if code != exitOK {
			_, _ = fmt.Fprintln(stderr, summary)
			return &codedError{code: code, err: errors.New(summary), silent: true}
		}
	}
	return nil
}

func decodePacketUseNumber(raw []byte) (map[string]any, error) {
	var packet map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&packet); err != nil {
		return nil, err
	}
	return packet, nil
}

func extractTabularRows(packet map[string]any) ([]map[string]any, string, bool) {
	data, ok := packet["data"].(map[string]any)
	if !ok {
		return nil, "", false
	}
	state, ok := data["current_state"].(map[string]any)
	if !ok {
		return nil, "", false
	}
	for _, key := range []string{"rows", "hits"} {
		val, exists := state[key]
		if !exists {
			continue
		}
		items, ok := val.([]any)
		if !ok {
			continue
		}
		rows := make([]map[string]any, 0, len(items))
		columns := tabularColumnNames(state)
		for _, item := range items {
			switch row := item.(type) {
			case map[string]any:
				rows = append(rows, maps.Clone(row))
			case []any:
				if len(columns) == 0 || len(row) != len(columns) {
					return nil, "", false
				}
				named := make(map[string]any, len(columns)+1)
				if date, ok := state["date"].(string); ok {
					named["date"] = date
				}
				for i, col := range columns {
					named[col] = row[i]
				}
				rows = append(rows, named)
			default:
				return nil, "", false
			}
		}
		return rows, key, true
	}
	return nil, "", false
}

func tabularColumnNames(state map[string]any) []string {
	columns, _ := state["columns"].([]any)
	out := make([]string, 0, len(columns))
	for _, column := range columns {
		name, ok := column.(string)
		if !ok || name == "" {
			return nil
		}
		out = append(out, name)
	}
	return out
}

func setTabularRows(packet map[string]any, rowKey string, rows []map[string]any, fields []string) {
	data, _ := packet["data"].(map[string]any)
	state, _ := data["current_state"].(map[string]any)
	if state == nil || rowKey == "" {
		return
	}
	out := make([]any, len(rows))
	if len(tabularColumnNames(state)) > 0 {
		state["columns"] = fields
		for i, row := range rows {
			compact := make([]any, len(fields))
			for j, field := range fields {
				compact[j] = row[field]
			}
			out[i] = compact
		}
		state[rowKey] = out
		return
	}
	for i, r := range rows {
		out[i] = r
	}
	state[rowKey] = out
}

func filterRowFields(packet map[string]any, rows []map[string]any, fields []string) ([]map[string]any, error) {
	availSet := map[string]bool{}
	for _, row := range rows {
		for k := range row {
			availSet[k] = true
		}
	}
	if cols, ok := packet["columns"].([]any); ok {
		for _, item := range cols {
			if cm, ok := item.(map[string]any); ok {
				if key, ok := cm["key"].(string); ok && key != "" {
					availSet[key] = true
				}
			}
		}
	}
	avail := slices.Sorted(maps.Keys(availSet))
	if len(avail) > 0 {
		for _, f := range fields {
			if !availSet[f] {
				return nil, flagErrorf("unknown field %q; available fields: %s", f, strings.Join(avail, ", "))
			}
		}
	}
	out := make([]map[string]any, len(rows))
	for i, row := range rows {
		trimmed := make(map[string]any, len(fields))
		for _, f := range fields {
			if v, ok := row[f]; ok {
				trimmed[f] = v
			} else {
				trimmed[f] = nil
			}
		}
		out[i] = trimmed
	}
	return out, nil
}

func writePacketCSV(out io.Writer, packet map[string]any, rows []map[string]any, rowKey string, fieldOrder []string) error {
	metaPacket := maps.Clone(packet)
	if data, ok := metaPacket["data"].(map[string]any); ok {
		dataClone := maps.Clone(data)
		if state, ok := dataClone["current_state"].(map[string]any); ok && rowKey != "" {
			stateClone := maps.Clone(state)
			delete(stateClone, rowKey)
			dataClone["current_state"] = stateClone
		}
		metaPacket["data"] = dataClone
	}
	cols := fieldOrder
	if len(cols) == 0 {
		keySet := map[string]bool{}
		for _, row := range rows {
			for k := range row {
				keySet[k] = true
			}
		}
		cols = slices.Sorted(maps.Keys(keySet))
	}
	headers := append([]string{"_record", "_metadata"}, cols...)
	matrix := make([][]string, 0, len(rows)+2)
	matrix = append(matrix, headers)
	metadata, err := json.Marshal(metaPacket)
	if err != nil {
		return err
	}
	metaRow := make([]string, len(headers))
	metaRow[0], metaRow[1] = "packet", string(metadata)
	matrix = append(matrix, metaRow)
	for _, row := range rows {
		cells := make([]string, len(headers))
		cells[0] = "row"
		for i, key := range cols {
			cells[i+2] = formatCellRaw(row, key)
		}
		matrix = append(matrix, cells)
	}
	writer := csv.NewWriter(out)
	if err := writer.WriteAll(matrix); err != nil {
		return err
	}
	return writer.Error()
}

func formatCellRaw(row map[string]any, key string) string {
	val, ok := row[key]
	if !ok || val == nil {
		return "null"
	}
	if s, ok := val.(string); ok {
		return s
	}
	if n, ok := val.(json.Number); ok {
		return n.String()
	}
	raw, err := json.Marshal(val)
	if err != nil {
		return fmt.Sprint(val)
	}
	return string(raw)
}

func escapeMDCell(s string) string {
	return strings.NewReplacer("|", "\\|", "\r", "", "\n", "<br>").Replace(s)
}

func formatScalarInline(v any, maxLen int) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return truncateUTF8(x, maxLen)
	case json.Number:
		return x.String()
	case bool:
		if x {
			return "true"
		}
		return "false"
	case []any:
		raw, err := json.Marshal(x)
		if err == nil && len(raw) <= maxLen {
			return string(raw)
		}
		return fmt.Sprintf("[array len=%d, use --format json]", len(x))
	case map[string]any:
		raw, err := json.Marshal(x)
		if err == nil && len(raw) <= maxLen {
			return string(raw)
		}
		return fmt.Sprintf("{object keys=%d, use --format json}", len(x))
	default:
		raw, err := json.Marshal(x)
		if err != nil {
			return truncateUTF8(fmt.Sprint(x), maxLen)
		}
		return truncateUTF8(string(raw), maxLen)
	}
}

func truncateUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	cut := 0
	for i := range s {
		if i > maxBytes-3 {
			break
		}
		cut = i
	}
	if cut == 0 {
		return "..."
	}
	return s[:cut] + "..."
}

// writePacketMarkdown 渲染干净、零整包 JSON 倾倒的多段 Markdown，并严格控制在 maxMarkdownBytes UTF-8 字节以内。
func writePacketMarkdown(out io.Writer, packet map[string]any, rows []map[string]any, hasRows bool, fieldOrder []string) error {
	var b strings.Builder
	writeLimited := func(s string) bool {
		if b.Len()+len(s) > maxMarkdownBytes {
			return false
		}
		b.WriteString(s)
		return true
	}

	proj := fmt.Sprint(packet["projection"])
	status := fmt.Sprint(packet["status"])
	fmt.Fprintf(&b, "%s · %s\n\n", proj, status)

	// 紧凑外壳头
	metaParts := []string{}
	for _, k := range []string{"layer", "provider", "as_of", "fetched_at"} {
		if v := packet[k]; v != nil && fmt.Sprint(v) != "" {
			metaParts = append(metaParts, fmt.Sprintf("%s=%s", k, formatScalarInline(v, 120)))
		}
	}
	if len(metaParts) > 0 {
		writeLimited(strings.Join(metaParts, " | ") + "\n")
	}
	if trunc, ok := packet["truncated"].(bool); ok && trunc {
		line := "- truncated  true"
		if ret := packet["returned_rows"]; ret != nil {
			line += fmt.Sprintf(" (%v/%v rows)", ret, packet["total_rows"])
		}
		if cur := packet["next_cursor"]; cur != nil && fmt.Sprint(cur) != "" {
			line += fmt.Sprintf(" next_cursor=%v", cur)
		}
		writeLimited(line + "\n")
	}
	if note := packet["note"]; note != nil && fmt.Sprint(note) != "" {
		writeLimited(fmt.Sprintf("- note  %s\n", truncateUTF8(fmt.Sprint(note), 600)))
	}
	if units, ok := packet["units"].(map[string]any); ok && len(units) > 0 {
		writeLimited(fmt.Sprintf("- units  %s\n", formatScalarInline(units, 500)))
	}
	if errs, ok := packet["errors"].(map[string]any); ok && len(errs) > 0 {
		writeLimited(fmt.Sprintf("- errors  %s\n", formatScalarInline(errs, 600)))
	}

	data, _ := packet["data"].(map[string]any)
	if data != nil {
		if gaps, ok := data["gaps"].([]any); ok && len(gaps) > 0 {
			writeLimited(fmt.Sprintf("- gaps  %s\n", formatScalarInline(gaps, 600)))
		}
		if proj == "review_market" {
			writeReviewHeaderBody(&b, packet)
		} else {
			if ev, ok := data["evidence"].(map[string]any); ok && len(ev) > 0 {
				writeCompactKV(&b, "evidence", ev, 1200)
			}
			if proc, ok := data["process"].(map[string]any); ok && len(proc) > 0 {
				writeCompactKV(&b, "process", proc, 1200)
			}
		}
	}
	writeLimited("\n")

	// 正文渲染：单表 / 多段表 / 键值摘要
	if hasRows {
		writeMDTable(&b, rows, fieldOrder)
	} else if data != nil {
		if state, ok := data["current_state"].(map[string]any); ok && len(state) > 0 {
			writeMultiSectionState(&b, state)
		} else if state := data["current_state"]; state != nil {
			writeLimited(formatScalarInline(state, 2000) + "\n")
		}
	}

	_, err := io.WriteString(out, b.String())
	return err
}

func writeCompactKV(b *strings.Builder, label string, m map[string]any, budget int) {
	keys := slices.Sorted(maps.Keys(m))
	used := 0
	for _, k := range keys {
		v := m[k]
		if v == nil || v == "" {
			continue
		}
		line := fmt.Sprintf("- %s.%s  %s\n", label, k, formatScalarInline(v, 240))
		if used+len(line) > budget || b.Len()+len(line) > maxMarkdownBytes-512 {
			break
		}
		b.WriteString(line)
		used += len(line)
	}
}

func writeMultiSectionState(b *strings.Builder, state map[string]any) {
	keys := slices.Sorted(maps.Keys(state))
	tableKeys := []string{}
	for _, k := range keys {
		v := state[k]
		if items, ok := asObjectSlice(v); ok {
			if len(items) > 0 {
				tableKeys = append(tableKeys, k)
			} else {
				line := fmt.Sprintf("- %s  []\n", k)
				if b.Len()+len(line) <= maxMarkdownBytes-128 {
					b.WriteString(line)
				}
			}
			continue
		}
		line := fmt.Sprintf("- %s  %s\n", k, formatScalarInline(v, 300))
		if b.Len()+len(line) <= maxMarkdownBytes-128 {
			b.WriteString(line)
		}
	}
	for _, k := range tableKeys {
		items, _ := asObjectSlice(state[k])
		header := fmt.Sprintf("\n### %s (%d)\n\n", k, len(items))
		if b.Len()+len(header) > maxMarkdownBytes-256 {
			notice := fmt.Sprintf("\n_...已达 %d 字节上限，剩余分段未展开，请用 --format json 获取全量。_\n", maxMarkdownBytes)
			if b.Len()+len(notice) <= maxMarkdownBytes {
				b.WriteString(notice)
			}
			break
		}
		b.WriteString(header)
		writeMDTable(b, items, nil)
	}
}

func asObjectSlice(v any) ([]map[string]any, bool) {
	arr, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]map[string]any, 0, len(arr))
	for _, item := range arr {
		m, ok := item.(map[string]any)
		if !ok {
			return nil, false
		}
		out = append(out, m)
	}
	return out, true
}

func writeMDTable(b *strings.Builder, rows []map[string]any, fieldOrder []string) {
	if len(rows) == 0 {
		return
	}
	cols := fieldOrder
	if len(cols) == 0 {
		keySet := map[string]bool{}
		for _, r := range rows {
			for k := range r {
				keySet[k] = true
			}
		}
		cols = slices.Sorted(maps.Keys(keySet))
	}
	if len(cols) == 0 {
		return
	}
	var hdr strings.Builder
	hdr.WriteString("| " + strings.Join(cols, " | ") + " |\n")
	seps := make([]string, len(cols))
	for i := range seps {
		seps[i] = "---"
	}
	hdr.WriteString("| " + strings.Join(seps, " | ") + " |\n")
	const footerReserve = 160
	if b.Len()+hdr.Len() > maxMarkdownBytes-footerReserve {
		notice := fmt.Sprintf("_...已达 %d 字节上限，%d 行未渲染，请使用 --fields / --limit / --format json。_\n", maxMarkdownBytes, len(rows))
		if b.Len()+len(notice) <= maxMarkdownBytes {
			b.WriteString(notice)
		}
		return
	}
	b.WriteString(hdr.String())
	for idx, row := range rows {
		cells := make([]string, len(cols))
		for j, key := range cols {
			cells[j] = escapeMDCell(formatCellRaw(row, key))
		}
		line := "| " + strings.Join(cells, " | ") + " |\n"
		if b.Len()+len(line) > maxMarkdownBytes-footerReserve {
			remaining := len(rows) - idx
			notice := fmt.Sprintf("\n_...已按 %d 字节上限截断，剩余 %d 行，请用 --limit / --fields / --format json 获取全量。_\n", maxMarkdownBytes, remaining)
			if b.Len()+len(notice) <= maxMarkdownBytes {
				b.WriteString(notice)
			}
			return
		}
		b.WriteString(line)
	}
}
