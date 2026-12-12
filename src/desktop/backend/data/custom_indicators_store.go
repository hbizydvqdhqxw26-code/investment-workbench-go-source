package data

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
	"go-stock/backend/apppath"
)

type customIndicatorsDoc struct {
	Version    int                            `json:"version"`
	Indicators []screener.CustomIndicatorSpec `json:"indicators"`
}

// CustomIndicatorDraftResult 校验自定义指标（可选先解析通达信多行粘贴公式）的回执。
type CustomIndicatorDraftResult struct {
	Spec          screener.CustomIndicatorSpec       `json:"spec"`
	Validation    screener.CustomIndicatorValidation `json:"validation"`
	ParseErrors   []string                           `json:"parseErrors,omitempty"`
	ParseWarnings []string                           `json:"parseWarnings,omitempty"`
}

// EvalCustomIndicatorsRequest 单股自定义指标实时求值入参（超级图表直接传内存 K 线，零额外取数）。
type EvalCustomIndicatorsRequest struct {
	Code         string                         `json:"code"`
	Bars         []KLineData                    `json:"bars,omitempty"`
	IndicatorIDs []string                       `json:"indicatorIds,omitempty"`
	Drafts       []screener.CustomIndicatorSpec `json:"drafts,omitempty"`
	Source       string                         `json:"source,omitempty"`
	Adjust       string                         `json:"adjust,omitempty"`
}

var (
	customIndMu   sync.Mutex
	customIndPath string
	customIndMem  *customIndicatorsDoc
)

// ConfigureCustomIndicatorsFile 配置自定义指标持久化文件路径（同文件原子提交）。
func ConfigureCustomIndicatorsFile(path string) {
	customIndMu.Lock()
	customIndPath = strings.TrimSpace(path)
	customIndMem = nil
	customIndMu.Unlock()
}

func resolveCustomIndicatorsPathLocked() string {
	if customIndPath != "" {
		return customIndPath
	}
	return apppath.File("custom-indicators.json")
}

func cloneCustomIndicatorSpecs(in []screener.CustomIndicatorSpec) []screener.CustomIndicatorSpec {
	if in == nil {
		return []screener.CustomIndicatorSpec{}
	}
	out := make([]screener.CustomIndicatorSpec, len(in))
	for i, spec := range in {
		cp := spec
		if spec.Vars != nil {
			cp.Vars = slices.Clone(spec.Vars)
		}
		if spec.Outputs != nil {
			cp.Outputs = make([]screener.CustomIndicatorOutput, len(spec.Outputs))
			for j, o := range spec.Outputs {
				ocp := o
				if o.Rules != nil {
					ocp.Rules = slices.Clone(o.Rules)
				}
				cp.Outputs[j] = ocp
			}
		}
		if spec.Glossary.LegendGuide != nil {
			cp.Glossary.LegendGuide = slices.Clone(spec.Glossary.LegendGuide)
		}
		out[i] = cp
	}
	return out
}

func loadCustomIndicatorsDocFromDiskLocked() (*customIndicatorsDoc, error) {
	path := resolveCustomIndicatorsPathLocked()
	if path == "" {
		if customIndMem == nil {
			customIndMem = &customIndicatorsDoc{Version: 1, Indicators: []screener.CustomIndicatorSpec{}}
		}
		return customIndMem, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			doc := &customIndicatorsDoc{Version: 1, Indicators: []screener.CustomIndicatorSpec{}}
			customIndMem = doc
			return doc, nil
		}
		return nil, err
	}
	var doc customIndicatorsDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("解析 custom-indicators.json 失败: %w", err)
	}
	if doc.Indicators == nil {
		doc.Indicators = []screener.CustomIndicatorSpec{}
	}
	customIndMem = &doc
	return &doc, nil
}

func withCustomIndicatorsFileLockLocked(fn func() error) error {
	return apppath.WithFileLock(resolveCustomIndicatorsPathLocked(), fn)
}

func commitCustomIndicatorsDocLocked(next *customIndicatorsDoc) error {
	if next == nil {
		return errors.New("custom indicators doc is nil")
	}
	path := resolveCustomIndicatorsPathLocked()
	if path == "" {
		customIndMem = next
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	payload, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "custom-indicators-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	customIndMem = next
	return nil
}

// ListCustomIndicators 返回全部已保存的自定义指标定义（深拷贝只读安全，每次从磁盘读取最新内容以兼容多实例共享目录）。
func ListCustomIndicators() ([]screener.CustomIndicatorSpec, error) {
	customIndMu.Lock()
	defer customIndMu.Unlock()
	doc, err := loadCustomIndicatorsDocFromDiskLocked()
	if err != nil {
		return nil, err
	}
	return cloneCustomIndicatorSpecs(doc.Indicators), nil
}

// SaveCustomIndicator 校验并原子保存或更新一个自定义指标（术语 summary 为空硬拦截；新建拒绝重复 ID；跨进程读改写加文件锁）。
func SaveCustomIndicator(spec screener.CustomIndicatorSpec) (screener.CustomIndicatorSpec, error) {
	spec.ID = strings.ToLower(strings.TrimSpace(spec.ID))
	spec.Name = strings.TrimSpace(spec.Name)
	spec.Abbr = strings.TrimSpace(spec.Abbr)
	spec.CreatedAt = strings.TrimSpace(spec.CreatedAt)
	if strings.TrimSpace(spec.Glossary.Origin) == "" {
		spec.Glossary.Origin = screener.GlossaryOriginCustom
	}
	validation := screener.ValidateCustomIndicator(spec)
	if !validation.Valid {
		return screener.CustomIndicatorSpec{}, errors.New(strings.Join(validation.Errors, "；"))
	}

	customIndMu.Lock()
	defer customIndMu.Unlock()
	var saved screener.CustomIndicatorSpec
	err := withCustomIndicatorsFileLockLocked(func() error {
		doc, err := loadCustomIndicatorsDocFromDiskLocked()
		if err != nil {
			return err
		}
		now := resolve.OfflineSystemClock().Now().Format(time.RFC3339)
		nextList := cloneCustomIndicatorSpecs(doc.Indicators)
		replaced := false
		for i := range nextList {
			if nextList[i].ID == spec.ID {
				if spec.CreatedAt == "" {
					return fmt.Errorf("自定义指标 ID %q 已存在，请更换唯一 ID 或在列表中点击编辑", spec.ID)
				}
				if nextList[i].CreatedAt != spec.CreatedAt {
					return fmt.Errorf("自定义指标 ID %q 属于其他已有指标，禁止编辑覆盖", spec.ID)
				}
				spec.CreatedAt = nextList[i].CreatedAt
				spec.UpdatedAt = now
				nextList[i] = spec
				replaced = true
				break
			}
		}
		if !replaced {
			if spec.CreatedAt != "" {
				return fmt.Errorf("自定义指标 %q 不存在或已被删除，请刷新后重新创建", spec.ID)
			}
			spec.CreatedAt = now
			spec.UpdatedAt = now
			nextList = append(nextList, spec)
		}
		nextDoc := &customIndicatorsDoc{Version: 1, Indicators: nextList}
		if err := commitCustomIndicatorsDocLocked(nextDoc); err != nil {
			return err
		}
		saved = spec
		return nil
	})
	if err != nil {
		return screener.CustomIndicatorSpec{}, err
	}
	return saved, nil
}

// DeleteCustomIndicator 按 ID 原子删除一个自定义指标（跨进程读改写加文件锁）。
func DeleteCustomIndicator(id string) error {
	target := strings.ToLower(strings.TrimSpace(id))
	if target == "" {
		return errors.New("自定义指标 ID 不能为空")
	}
	customIndMu.Lock()
	defer customIndMu.Unlock()
	return withCustomIndicatorsFileLockLocked(func() error {
		doc, err := loadCustomIndicatorsDocFromDiskLocked()
		if err != nil {
			return err
		}
		nextList := make([]screener.CustomIndicatorSpec, 0, len(doc.Indicators))
		found := false
		for _, item := range doc.Indicators {
			if item.ID == target {
				found = true
				continue
			}
			nextList = append(nextList, item)
		}
		if !found {
			return fmt.Errorf("未找到自定义指标 %q", target)
		}
		return commitCustomIndicatorsDocLocked(&customIndicatorsDoc{Version: 1, Indicators: nextList})
	})
}

// ValidateCustomIndicatorDraft 静态解析（当传入通达信多行公式时）并校验自定义指标草案，绝不落盘。
func ValidateCustomIndicatorDraft(rawFormula string, spec screener.CustomIndicatorSpec) CustomIndicatorDraftResult {
	out := CustomIndicatorDraftResult{Spec: spec}
	trimmedRaw := strings.TrimSpace(rawFormula)
	if trimmedRaw != "" {
		parsed := screener.ParseTDXFormulaBlock(trimmedRaw)
		out.ParseErrors = parsed.Errors
		out.ParseWarnings = parsed.Warnings
		merged := parsed.Spec
		if strings.TrimSpace(spec.ID) != "" {
			merged.ID = strings.TrimSpace(spec.ID)
		}
		if strings.TrimSpace(spec.Name) != "" {
			merged.Name = strings.TrimSpace(spec.Name)
		}
		if strings.TrimSpace(spec.Abbr) != "" {
			merged.Abbr = strings.TrimSpace(spec.Abbr)
		}
		if strings.TrimSpace(spec.Kind) != "" {
			merged.Kind = strings.TrimSpace(spec.Kind)
		}
		if strings.TrimSpace(spec.Glossary.Summary) != "" {
			merged.Glossary = spec.Glossary
		} else if merged.Glossary.Origin == "" {
			merged.Glossary.Origin = screener.GlossaryOriginCustom
		}
		merged.RawFormula = rawFormula
		out.Spec = merged
	}
	out.Validation = screener.ValidateCustomIndicator(out.Spec)
	if len(out.ParseErrors) > 0 {
		out.Validation.Valid = false
	}
	if len(out.ParseWarnings) > 0 {
		out.Validation.Warnings = append(out.Validation.Warnings, out.ParseWarnings...)
	}
	return out
}

func parseOptFloat(raw string) float64 {
	s := strings.TrimSpace(raw)
	if s == "" || s == "-" || s == "--" {
		return math.NaN()
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return math.NaN()
	}
	return v
}

func seriesFromKLineData(code string, bars []KLineData, unverifiedPreClose bool) *screener.Series {
	inputs := make([]screener.BarInput, len(bars))
	for i, b := range bars {
		vol := parseOptFloat(b.Volume)
		if !math.IsNaN(vol) && strings.EqualFold(strings.TrimSpace(b.VolumeUnit), "shares") {
			vol /= 100.0
		}
		prevClose := parseOptFloat(b.PreClose)
		if unverifiedPreClose {
			prevClose = math.NaN()
		}
		inputs[i] = screener.BarInput{
			Date:                strings.TrimSpace(b.Day),
			Open:                parseOptFloat(b.Open),
			High:                parseOptFloat(b.High),
			Low:                 parseOptFloat(b.Low),
			Close:               parseOptFloat(b.Close),
			PrevClose:           prevClose,
			Volume:              vol,
			Amount:              parseOptFloat(b.Amount),
			Turnover:            parseOptFloat(b.TurnoverRate),
			RawOpen:             parseOptFloat(b.RawOpen),
			RawHigh:             parseOptFloat(b.RawHigh),
			RawLow:              parseOptFloat(b.RawLow),
			RawClose:            parseOptFloat(b.RawClose),
			UnverifiedPrevClose: unverifiedPreClose,
		}
	}
	return screener.NewSeriesFromBars(code, inputs)
}

// EvalCustomIndicators 使用与选股器同一套 Go 单真源引擎，对单只证券求值指定自定义指标（支持已保存 ID 与未保存草案）。
func EvalCustomIndicators(ctx context.Context, req EvalCustomIndicatorsRequest) ([]screener.EvalCustomIndicatorResult, error) {
	saved, err := ListCustomIndicators()
	if err != nil {
		return nil, err
	}
	byID := make(map[string]screener.CustomIndicatorSpec, len(saved))
	for _, spec := range saved {
		byID[spec.ID] = spec
	}
	specs := make([]screener.CustomIndicatorSpec, 0, len(req.IndicatorIDs)+len(req.Drafts))
	seen := make(map[string]bool)
	for _, id := range req.IndicatorIDs {
		key := strings.ToLower(strings.TrimSpace(id))
		if key == "" || seen[key] {
			continue
		}
		if spec, ok := byID[key]; ok {
			specs = append(specs, spec)
			seen[key] = true
		}
	}
	for _, draft := range req.Drafts {
		key := strings.ToLower(strings.TrimSpace(draft.ID))
		if key != "" && seen[key] {
			continue
		}
		specs = append(specs, draft)
		if key != "" {
			seen[key] = true
		}
	}
	if len(specs) == 0 {
		return []screener.EvalCustomIndicatorResult{}, nil
	}

	var series *screener.Series
	if len(req.Bars) > 0 {
		unverifiedPreClose := strings.EqualFold(strings.TrimSpace(req.Adjust), "none") &&
			strings.EqualFold(strings.TrimSpace(req.Source), tdxDailyCacheSource)
		series = seriesFromKLineData(req.Code, req.Bars, unverifiedPreClose)
	} else if code := contract.NormalizeQuoteInput(req.Code); code != "" {
		wantDays := 120
		for _, spec := range specs {
			v := screener.ValidateCustomIndicator(spec)
			if v.MinBars+30 > wantDays {
				wantDays = v.MinBars + 30
			}
		}
		panel := screener.LoadPanel(resolve.WithOffline(ctx), resolve.OfflineSystemClock(), "", wantDays, screener.AdjustQFQ)
		if panel != nil {
			series = panel.ByCode[code]
		}
	}
	if series == nil || series.Len() == 0 {
		return []screener.EvalCustomIndicatorResult{}, nil
	}
	if err := series.SetCustomIndicators(saved); err != nil {
		// 忽略已损坏的无关自定义指标，仍评估当前请求的 specs
		_ = err
	}
	evalIdx := series.Len() - 1
	results := make([]screener.EvalCustomIndicatorResult, 0, len(specs))
	for _, spec := range specs {
		compiled, cErr := screener.CompileCustomIndicator(spec)
		if cErr != nil {
			results = append(results, screener.EvalCustomIndicatorResult{
				ID:     spec.ID,
				Name:   spec.Name,
				Abbr:   spec.Abbr,
				Kind:   spec.Kind,
				Errors: []string{cErr.Error()},
			})
			continue
		}
		results = append(results, screener.EvalCustomIndicator(compiled, series, evalIdx))
	}
	return results, nil
}
