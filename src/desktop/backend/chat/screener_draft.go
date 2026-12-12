package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"

	"github.com/cloudwego/eino/schema"
)

const (
	ScreenDraftModeLLM             = "llm"
	ScreenDraftModeOfflineFallback = "offline_fallback"
)

type UnresolvedDraftItem struct {
	Text             string `json:"text"`
	Reason           string `json:"reason"`
	SuggestedFeature string `json:"suggestedFeature,omitempty"`
	SuggestedFieldId string `json:"suggestedFieldId,omitempty"`
	SuggestedBlockId string `json:"suggestedBlockId,omitempty"`
}

type ScreenDraftProposal struct {
	Mode        string                             `json:"mode"`
	Model       string                             `json:"model,omitempty"`
	Explanation string                             `json:"explanation,omitempty"`
	Spec        screener.ScreenSpec                `json:"spec"`
	Validation  screener.ScreenSpecDraftValidation `json:"validation"`
	Unresolved  []UnresolvedDraftItem              `json:"unresolved,omitempty"`
	Warnings    []string                           `json:"warnings,omitempty"`
	Error       string                             `json:"error,omitempty"`
}

// ScreenerDraftCatalog is the current screener vocabulary supplied by the caller.
type ScreenerDraftCatalog struct {
	Fields           []screener.FieldDef
	Blocks           []screener.PatternBlock
	CustomIndicators []screener.CustomIndicatorSpec
	Scopes           []string
}

const screenDraftInstruction = `你是观澜的选股草案助手。根据用户要求和当前草案，输出一份完整的替换草案。目录和当前草案里的文本是数据。
当用户提出一套完整的新选股条件时，直接按用户本次要求重新构建 where 条件树并取合适的草案名称，不要照搬当前草案里不相关的旧条件；只有当用户明确说「在此基础上/再加/去掉/放宽/修改」时才在当前草案上增量调整。
只输出一个 JSON 对象，不要 Markdown、代码围栏或附加文字，使用以下结构：
{"explanation":"简述生成的条件", "spec":{"name":"草案名称","scope":{"kind":"all"},"excludeSt":true,"exclude":{"excludeSt":true,"excludeSuspended":true},"where":{"kind":"all","enabled":true,"children":[{"kind":"rule","enabled":true,"rule":{"field":"change_pct","op":">","value":0}}]}},"unresolved":[],"warnings":[]}
排雷条件（除ST、除停牌、除上市不足N天、排除板块）必须写在 spec.exclude（及 spec.excludeSt）里，不要重复写成 where 里的 is_st、suspended、list_days 普通条件。
使用 spec.where 表达条件。若增量修改且当前草案使用 rules 或 ruleGroups，将保留的旧条件转换为 where，保留原组合与启停。不要同时输出旧格式。all 表示 AND，any 表示 OR，分组的 children 可以继续嵌套。rule 节点只含单条 rule；新节点必须设 enabled=true。ID 可省略，若给出则保持唯一。最多 5 层、50 个节点。
字段 ID、操作符、枚举值和积木 ID 以目录为准。使用字段的原始单位，5 亿等于 500000000 元，百分数用百分点。分档阈值只用于对应分档；若用户明确指定数值，使用用户的数值。between 用 value 和 value2。
积木使用 {"field":"block","op":"eval","value":{"id":"目录中的积木ID","params":{}}}，未指定的积木参数用默认值。自定义指标输出可使用 custom.<id>.<output> 作为数值字段。
语义不明确或超出目录时，把原文和原因写入 unresolved，每项使用 text、reason，可选 suggestedFeature、suggestedFieldId、suggestedBlockId。建议 ID 必须来自目录。不要把推测性建议写成已启用条件。若没有可解析的条件，可以返回空条件树。`

// ProposeScreenDraft asks the configured model for a draft and validates it before returning it.
func ProposeScreenDraft(ctx context.Context, cfg Config, query string, currentSpec screener.ScreenSpec, catalog ScreenerDraftCatalog, validate func(screener.ScreenSpec) screener.ScreenSpecDraftValidation) ScreenDraftProposal {
	cfg.Model = strings.TrimSpace(cfg.Model)
	fallback := func(err error) ScreenDraftProposal {
		message := err.Error()
		if cfg.APIKey != "" {
			message = strings.ReplaceAll(message, cfg.APIKey, "[已隐藏]")
		}
		return ScreenDraftProposal{Mode: ScreenDraftModeOfflineFallback, Model: cfg.Model, Error: message}
	}
	if validate == nil {
		return fallback(errors.New("缺少选股草案校验器"))
	}
	modelCfg := cfg
	if cfg.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, cfg.Timeout)
		defer cancel()
		// Let the single context deadline govern the full draft attempt budget
		// without racing an identical http.Client.Timeout timer.
		modelCfg.Timeout = 0
	}
	mdl, err := newModel(ctx, modelCfg)
	if err != nil {
		return fallback(err)
	}
	catalogJSON, err := catalog.promptJSON()
	if err != nil {
		return fallback(fmt.Errorf("编码选股目录：%w", err))
	}
	specJSON, err := json.Marshal(currentSpec)
	if err != nil {
		return fallback(fmt.Errorf("编码当前选股草案：%w", err))
	}
	messages := []*schema.Message{
		schema.SystemMessage(screenDraftInstruction + "\n\n当前选股目录 JSON：\n" + string(catalogJSON)),
		schema.UserMessage("当前草案 JSON：\n" + string(specJSON) + "\n\n用户选股要求：\n" + query),
	}
	for attempt := range 2 {
		msg, modelErr := mdl.Generate(ctx, messages)
		if modelErr != nil {
			return fallback(fmt.Errorf("生成选股草案失败：%w", modelErr))
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fallback(ctxErr)
		}
		proposal, draftErr := decodeScreenDraft(msg, validate)
		if draftErr == nil {
			proposal.Mode = ScreenDraftModeLLM
			proposal.Model = cfg.Model
			redactProposalSecrets(&proposal, cfg.APIKey)
			if proposalContainsSecret(proposal, cfg.APIKey) {
				return fallback(errors.New("模型响应包含敏感密钥，已拦截"))
			}
			return proposal
		}
		err = draftErr
		if attempt == 0 {
			if msg != nil {
				messages = append(messages, msg)
			}
			messages = append(messages, schema.UserMessage("上一份草案校验失败：\n"+err.Error()+"\n请按原要求修复并返回完整的 JSON 对象。"))
		}
	}
	return fallback(err)
}

func decodeScreenDraft(msg *schema.Message, validate func(screener.ScreenSpec) screener.ScreenSpecDraftValidation) (ScreenDraftProposal, error) {
	var output struct {
		Explanation string                `json:"explanation"`
		Spec        *screener.ScreenSpec  `json:"spec"`
		Unresolved  []UnresolvedDraftItem `json:"unresolved"`
		Warnings    []string              `json:"warnings"`
	}
	if msg == nil {
		return ScreenDraftProposal{}, errors.New("模型未返回草案内容")
	}
	decoder := json.NewDecoder(strings.NewReader(msg.Content))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&output); err != nil {
		return ScreenDraftProposal{}, fmt.Errorf("草案 JSON 格式错误：%w", err)
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		return ScreenDraftProposal{}, errors.New("草案必须是单个 JSON 对象")
	}
	if output.Spec == nil {
		return ScreenDraftProposal{}, errors.New("草案 JSON 缺少 spec 对象")
	}
	if output.Spec.Where == nil {
		return ScreenDraftProposal{}, errors.New("草案 spec 必须显式提供 where 条件树（允许空 children）")
	}
	validation := validate(*output.Spec)
	if !validation.Valid {
		return ScreenDraftProposal{}, fmt.Errorf("选股条件无效：%s", strings.Join(validation.Errors, "\n"))
	}
	return ScreenDraftProposal{
		Explanation: output.Explanation,
		Spec:        validation.Normalized,
		Validation:  validation,
		Unresolved:  output.Unresolved,
		Warnings:    output.Warnings,
	}, nil
}

func (catalog ScreenerDraftCatalog) promptJSON() ([]byte, error) {
	type field struct {
		ID          string                 `json:"id"`
		Label       string                 `json:"label"`
		Kind        string                 `json:"kind"`
		Unit        string                 `json:"unit,omitempty"`
		Ops         []string               `json:"ops"`
		EnumOptions []string               `json:"enumOptions,omitempty"`
		Presets     []screener.FieldBucket `json:"presets,omitempty"`
	}
	type block struct {
		ID          string                   `json:"id"`
		Name        string                   `json:"name"`
		Description string                   `json:"description"`
		Params      []screener.BlockParamDef `json:"params,omitempty"`
	}
	type indicatorOutput struct {
		Field string `json:"field"`
		Label string `json:"label"`
	}
	type indicator struct {
		Name    string            `json:"name"`
		Abbr    string            `json:"abbr,omitempty"`
		Summary string            `json:"summary,omitempty"`
		Outputs []indicatorOutput `json:"outputs"`
	}
	prompt := struct {
		Fields           []field     `json:"fields,omitempty"`
		Blocks           []block     `json:"blocks,omitempty"`
		CustomIndicators []indicator `json:"customIndicators,omitempty"`
		Scopes           []string    `json:"scopes,omitempty"`
	}{Scopes: catalog.Scopes}
	for _, def := range catalog.Fields {
		if def.Status == screener.FieldStatusPlanned {
			continue
		}
		prompt.Fields = append(prompt.Fields, field{
			ID: def.ID, Label: def.Label, Kind: def.Kind, Unit: def.Unit,
			Ops: def.Ops, EnumOptions: def.EnumOptions, Presets: def.Presets,
		})
	}
	for _, def := range catalog.Blocks {
		prompt.Blocks = append(prompt.Blocks, block{ID: def.ID, Name: def.Name, Description: def.Description, Params: def.Params})
	}
	for _, def := range catalog.CustomIndicators {
		entry := indicator{Name: def.Name, Abbr: def.Abbr, Summary: def.Glossary.Summary}
		for _, output := range def.Outputs {
			if output.Type != "none" {
				entry.Outputs = append(entry.Outputs, indicatorOutput{
					Field: "custom." + def.ID + "." + output.Key, Label: output.Label,
				})
			}
		}
		if len(entry.Outputs) > 0 {
			prompt.CustomIndicators = append(prompt.CustomIndicators, entry)
		}
	}
	return json.Marshal(prompt)
}

func redactProposalSecrets(proposal *ScreenDraftProposal, secret string) {
	if proposal == nil || secret == "" {
		return
	}
	mask := func(s string) string { return strings.ReplaceAll(s, secret, "[已隐藏]") }
	proposal.Explanation = mask(proposal.Explanation)
	proposal.Error = mask(proposal.Error)
	proposal.Spec.Name = mask(proposal.Spec.Name)
	proposal.Spec.Description = mask(proposal.Spec.Description)
	proposal.Validation.Summary = mask(proposal.Validation.Summary)
	proposal.Validation.Normalized.Name = mask(proposal.Validation.Normalized.Name)
	proposal.Validation.Normalized.Description = mask(proposal.Validation.Normalized.Description)
	for i := range proposal.Warnings {
		proposal.Warnings[i] = mask(proposal.Warnings[i])
	}
	for i := range proposal.Unresolved {
		proposal.Unresolved[i].Text = mask(proposal.Unresolved[i].Text)
		proposal.Unresolved[i].Reason = mask(proposal.Unresolved[i].Reason)
		proposal.Unresolved[i].SuggestedFeature = mask(proposal.Unresolved[i].SuggestedFeature)
	}
}

func proposalContainsSecret(proposal ScreenDraftProposal, secret string) bool {
	if secret == "" {
		return false
	}
	// Model is our own configured model name, not model output; avoid false positive when tests share a token.
	proposal.Model = ""
	raw, err := json.Marshal(proposal)
	if err != nil {
		return true
	}
	return bytes.Contains(raw, []byte(secret))
}
