package capability

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
)

// DefaultPacketMaxBytes 是面向模型与 CLI 默认档的单份 C06 包 UTF-8 字节上限。
const DefaultPacketMaxBytes = 24000

// BoundPacketRows 按完整明细行将 Packet 的行数组裁减至 maxBytes（UTF-8 字节）以内。
// 只裁剪 data.current_state[rowsKey] 的尾部完整行，绝不修改行内字段或插入非结构化标记键；
// 永远保留外壳、units、errors、issues、gaps 与汇总字段，并校验结果符合 C06 packet.schema.json。
func BoundPacketRows(p *Packet, rowsKey string, maxBytes int, drillHint string) error {
	if p == nil || p.Data == nil || maxBytes <= 0 {
		return nil
	}
	raw, err := json.Marshal(*p)
	if err != nil {
		return err
	}
	if len(raw) <= maxBytes {
		return nil
	}
	state, ok := p.Data.CurrentState.(map[string]any)
	if !ok {
		return nil
	}
	rowsVal, exists := state[rowsKey]
	if !exists || rowsVal == nil {
		return nil
	}
	rv := reflect.ValueOf(rowsVal)
	if rv.Kind() != reflect.Slice {
		return nil
	}
	total := rv.Len()
	truncated := true
	p.Truncated = &truncated
	p.TotalRows = &total

	baseNote := ""
	if p.Note != nil {
		baseNote = *p.Note
	}
	setNote := func(kept int) {
		msg := fmt.Sprintf("受 %d 字节默认上限约束，已按完整行返回 %d/%d 行", maxBytes, kept, total)
		if strings.TrimSpace(drillHint) != "" {
			msg += "；" + strings.TrimSpace(drillHint)
		}
		if baseNote == "" {
			p.Note = text(msg)
		} else if !strings.Contains(baseNote, msg) {
			p.Note = text(baseNote + " " + msg)
		}
	}
	measure := func(n int) (int, error) {
		state[rowsKey] = rv.Slice(0, n).Interface()
		p.ReturnedRows = &n
		setNote(n)
		b, e := json.Marshal(*p)
		if e != nil {
			return 0, e
		}
		return len(b), nil
	}

	lo, hi := 0, total
	best := 0
	// 先检查 0 行骨架是否已超限。
	zeroLen, err := measure(0)
	if err != nil {
		return err
	}
	if zeroLen > maxBytes {
		gap := fmt.Sprintf("骨架本身已达 %d 字节（超过 %d 字节默认上限），已保留 0/%d 行，请缩小查询范围或按主键钻取", zeroLen, maxBytes, total)
		p.Data.Gaps = append(p.Data.Gaps, gap)
		state[rowsKey] = rv.Slice(0, 0).Interface()
		zero := 0
		p.ReturnedRows = &zero
		setNote(0)
		finalRaw, err := json.Marshal(*p)
		if err != nil {
			return err
		}
		return contract.ValidatePacket(finalRaw)
	}
	for lo <= hi {
		mid := lo + (hi-lo)/2
		nBytes, err := measure(mid)
		if err != nil {
			return err
		}
		if nBytes <= maxBytes {
			best = mid
			lo = mid + 1
		} else {
			hi = mid - 1
		}
	}
	state[rowsKey] = rv.Slice(0, best).Interface()
	p.ReturnedRows = &best
	setNote(best)
	finalRaw, err := json.Marshal(*p)
	if err != nil {
		return err
	}
	return contract.ValidatePacket(finalRaw)
}
