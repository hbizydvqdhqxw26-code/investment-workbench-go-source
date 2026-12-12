import {useEffect, useMemo, useRef, useState} from 'react'
import {AlertTriangle, Check, Code2, Cpu, Plus, Sparkles, X} from 'lucide-react'
import {backend, type AiConfigView} from '../../../core/backend'
import type {
  ScreenDraftProposalWire,
  ScreenRuleNodeWire,
  ScreenSpecDraftValidationWire,
  ScreenSpecWire,
  ScreenerCatalogWire,
  UnresolvedDraftItemWire,
} from '../../../core/screenerWire'
import {SelectMenu} from '../../../ui/SelectMenu'
import {cn} from '../../../lib/cn'
import {defaultRuleForEntry, buildBlockLibrary} from '../catalogModel'
import {extractBlockRulePayload, formatRuleChip, parseNaturalQueryToDraft} from '../model'
import {effectiveRuleTree, upsertRuleInTree} from '../ruleTree'
import {proposeScreenDraft, validateScreenSpecDraft} from '../store'

export interface AiDraftPanelProps {
  initialQuery: string
  baseSpec: ScreenSpecWire
  catalog: ScreenerCatalogWire | null
  onReplace: (draft: ScreenSpecWire) => void
  onAppend: (draft: ScreenSpecWire) => void
  onSwitchToLibrary?: () => void
  onClose: () => void
}

const AI_DRAFT_EXAMPLES: readonly string[] = [
  '昨首板、今红盘、成交额至少 5 亿',
  '(加权ROE >= 15% 且 净利增速 >= 20%) 或 (今日涨停 且 封单额 >= 1亿)',
  '近5日放量上涨、半导体、早盘承接好',
]

interface BoundProposal {
  inputSnapshot: string
  mode: 'llm' | 'offline_fallback' | 'json'
  model?: string
  explanation?: string
  spec: ScreenSpecWire
  validation: ScreenSpecDraftValidationWire
  unresolved: UnresolvedDraftItemWire[]
  warnings: string[]
  fallbackNote?: string
}

export function AiDraftPanel({
  initialQuery,
  baseSpec,
  catalog,
  onReplace,
  onAppend,
  onSwitchToLibrary,
  onClose,
}: AiDraftPanelProps) {
  const [inputText, setInputText] = useState(initialQuery)
  const [aiConfigs, setAiConfigs] = useState<AiConfigView[]>([])
  const [selectedConfigId, setSelectedConfigId] = useState<number>(0)
  const [bound, setBound] = useState<BoundProposal | null>(null)
  const [checking, setChecking] = useState(false)
  const [checkErr, setCheckErr] = useState<string | null>(null)
  const [dismissedUnresolved, setDismissedUnresolved] = useState<Set<number>>(() => new Set())
  const reqSeqRef = useRef(0)
  const inputRef = useRef<HTMLTextAreaElement>(null)
  const configsPromiseRef = useRef<Promise<AiConfigView[]> | null>(null)
  const selectedConfigIdRef = useRef<number>(0)

  useEffect(() => {
    selectedConfigIdRef.current = selectedConfigId
  }, [selectedConfigId])

  useEffect(() => {
    let alive = true
    const p = backend()
      .GetAiConfigsMasked()
      .then(list => list ?? [])
      .catch(() => [] as AiConfigView[])
    configsPromiseRef.current = p
    void p.then(chatOnly => {
      if (!alive) return
      setAiConfigs(chatOnly)
      if (chatOnly.length > 0) {
        setSelectedConfigId(prev => {
          const next = prev > 0 ? prev : chatOnly[0].id
          selectedConfigIdRef.current = next
          return next
        })
      }
    })
    return () => {
      alive = false
    }
  }, [])

  useEffect(() => {
    setInputText(initialQuery)
    setBound(null)
    setCheckErr(null)
    setDismissedUnresolved(new Set())
    if (initialQuery.trim()) void runProposal(initialQuery)
    else inputRef.current?.focus()
  }, [initialQuery]) // eslint-disable-line react-hooks/exhaustive-deps

  const lib = useMemo(() => buildBlockLibrary(catalog), [catalog])
  const fieldMap = useMemo(() => new Map((catalog?.fields ?? []).map(f => [f.id, f])), [catalog])
  const blockMap = useMemo(() => new Map((catalog?.blocks ?? []).map(b => [b.id, b])), [catalog])

  async function runOfflineFallback(trimmed: string, seq: number, fallbackNote?: string) {
    const parsed = parseNaturalQueryToDraft(trimmed, baseSpec, catalog)
    if (seq !== reqSeqRef.current) return
    const res = await validateScreenSpecDraft(parsed.spec)
    if (seq !== reqSeqRef.current) return
    const validation: ScreenSpecDraftValidationWire = res ?? {
      valid: parsed.unparsed.length === 0,
      errors: parsed.unparsed.length ? parsed.unparsed : undefined,
      normalized: parsed.spec,
      summary: parsed.spec.name,
      requiredBars: 1,
      historyCompatible: true,
    }
    const unresolved: UnresolvedDraftItemWire[] = parsed.unparsed.map(u => ({
      text: u,
      reason: '离线关键词解析未能识别该短语',
    }))
    setBound({
      inputSnapshot: trimmed,
      mode: trimmed.startsWith('{') ? 'json' : 'offline_fallback',
      explanation: parsed.notes.join(' · ') || undefined,
      spec: validation.normalized,
      validation,
      unresolved,
      warnings: validation.warnings ?? [],
      fallbackNote,
    })
  }

  async function runProposal(raw: string) {
    const trimmed = raw.trim()
    const seq = ++reqSeqRef.current
    setBound(null)
    setCheckErr(null)
    setDismissedUnresolved(new Set())
    if (!trimmed) {
      setChecking(false)
      return
    }
    setChecking(true)
    try {
      if (trimmed.startsWith('{')) {
        await runOfflineFallback(trimmed, seq)
        return
      }
      const loadedConfigs = configsPromiseRef.current ? await configsPromiseRef.current : aiConfigs
      if (seq !== reqSeqRef.current) return
      const effectiveConfigId =
        selectedConfigIdRef.current > 0
          ? selectedConfigIdRef.current
          : loadedConfigs[0]?.id ?? 0
      if (effectiveConfigId <= 0) {
        await runOfflineFallback(trimmed, seq, '未配置可用对话模型，当前使用离线关键词解析')
        return
      }
      const proposal: ScreenDraftProposalWire | null = await proposeScreenDraft(effectiveConfigId, trimmed, baseSpec)
      if (seq !== reqSeqRef.current) return
      if (!proposal) {
        await runOfflineFallback(trimmed, seq, '当前后端未提供大模型草案接口，已自动切换离线关键词解析')
        return
      }
      if (proposal.mode === 'offline_fallback') {
        const hasRules = Boolean(
          proposal.spec?.where?.children?.length ||
            proposal.spec?.rules?.length ||
            proposal.spec?.ruleGroups?.length,
        )
        if (!hasRules) {
          await runOfflineFallback(trimmed, seq, proposal.error || '未配置可用对话模型，已切换离线关键词兜底')
          return
        }
      }
      const val = proposal.validation ?? (await validateScreenSpecDraft(proposal.spec)) ?? {
        valid: true,
        normalized: proposal.spec,
        summary: proposal.spec.name,
        requiredBars: 1,
        historyCompatible: true,
      }
      if (seq !== reqSeqRef.current) return
      setBound({
        inputSnapshot: trimmed,
        mode: proposal.mode === 'llm' ? 'llm' : 'offline_fallback',
        model: proposal.model,
        explanation: proposal.explanation,
        spec: val.normalized ?? proposal.spec,
        validation: val,
        unresolved: proposal.unresolved ?? [],
        warnings: [...(proposal.warnings ?? []), ...(val.warnings ?? [])],
        fallbackNote: proposal.mode === 'offline_fallback' ? proposal.error || '当前使用离线关键词兜底' : undefined,
      })
    } catch (err) {
      if (seq !== reqSeqRef.current) return
      setCheckErr(String(err instanceof Error ? err.message : err))
      setBound(null)
    } finally {
      if (seq === reqSeqRef.current) setChecking(false)
    }
  }

  async function adoptUnresolved(idx: number, item: UnresolvedDraftItemWire) {
    if (!bound) return
    const entry =
      (item.suggestedBlockId ? lib.byId.get(`blk:${item.suggestedBlockId}`) : undefined) ??
      (item.suggestedFieldId ? lib.byId.get(`fld:${item.suggestedFieldId}`) : undefined)
    if (!entry) return
    const rule = defaultRuleForEntry(entry, catalog)
    if (!rule) return
    const nextSpec = upsertRuleInTree(bound.spec, rule)
    const val = (await validateScreenSpecDraft(nextSpec)) ?? {
      ...bound.validation,
      normalized: nextSpec,
    }
    setDismissedUnresolved(prev => new Set(prev).add(idx))
    setBound(prev => (prev ? {...prev, spec: val.normalized ?? nextSpec, validation: val} : prev))
  }

  const isFresh = Boolean(bound && bound.inputSnapshot === inputText.trim())
  const activeBound = isFresh ? bound : null
  const remainingUnresolved = activeBound
    ? activeBound.unresolved
        .map((u, idx) => ({u, idx}))
        .filter(({idx}) => !dismissedUnresolved.has(idx))
    : []
  const canApply = Boolean(activeBound && !checking && activeBound.validation.valid)
  const draft: ScreenSpecWire | null = activeBound
    ? {...activeBound.spec, id: '', builtIn: false}
    : null
  const previewTree = draft ? effectiveRuleTree(draft) : null

  function renderPreviewNode(node: ScreenRuleNodeWire, isRoot = false): React.ReactNode {
    if (!node.enabled) return null
    if (node.kind === 'rule' && node.rule) {
      const r = node.rule
      const label = formatRuleChip(
        r,
        fieldMap.get(r.field),
        r.field === 'block' ? blockMap.get(extractBlockRulePayload(r).blockId) : undefined,
      )
      return (
        <span key={node.id} className="rounded-[6px] border border-line bg-panel px-1.5 py-0.5 text-[11.5px] text-fg">
          {label}
        </span>
      )
    }
    const kids = (node.children ?? []).filter(c => c.enabled)
    if (!kids.length) return null
    const joiner = node.kind === 'any' ? '或' : '且'
    const inner = (
      <div className="flex flex-wrap items-center gap-1">
        {kids.map((c, ci) => (
          <span key={c.id} className="flex flex-wrap items-center gap-1">
            {ci > 0 && (
              <span className={cn('text-[11px] font-medium', node.kind === 'any' ? 'text-accent' : 'text-muted')}>
                {joiner}
              </span>
            )}
            {renderPreviewNode(c, false)}
          </span>
        ))}
      </div>
    )
    if (isRoot && kids.every(c => c.kind === 'rule')) {
      return <div className="rounded-[9px] border border-inner bg-tile px-2 py-1.5">{inner}</div>
    }
    return (
      <div key={node.id} className="rounded-[9px] border border-inner bg-tile px-2 py-1.5">
        <div className="mb-1 text-[11px] text-muted">
          {node.name || (isRoot ? '条件组合' : '括号组')} · {node.kind === 'any' ? '任一满足 (或)' : '全部满足 (且)'}
        </div>
        {inner}
      </div>
    )
  }

  return (
    <section aria-label="AI 草案" className="flex min-h-0 flex-1 flex-col overflow-hidden rounded-panel border border-line bg-panel shadow-[var(--panel-shadow)]">
      <div className="flex min-h-[44px] flex-wrap items-center gap-2 border-b border-inner px-2.5 py-1.5">
        <Sparkles className="size-4 shrink-0 text-muted" />
        <span className="whitespace-nowrap text-[13px] font-semibold text-fg">AI 选股草案</span>
        {aiConfigs.length > 0 ? (
          <div className="w-[170px] shrink-0">
            <SelectMenu
              ariaLabel="选择对话模型"
              value={String(selectedConfigId)}
              onChange={v => setSelectedConfigId(Number(v))}
              options={aiConfigs.map(c => ({value: String(c.id), label: `${c.name || c.modelName}`}))}
              className="h-7 text-[11.5px]"
            />
          </div>
        ) : (
          <span className="inline-flex items-center gap-1 rounded-ctl bg-tile px-1.5 py-0.5 text-[11px] text-muted">
            <Cpu className="size-3" />离线关键词兜底
          </span>
        )}
        <span className="flex-1" />
        {onSwitchToLibrary && (
          <button type="button" onClick={onSwitchToLibrary} className="btn h-7 whitespace-nowrap px-2.5 text-[11.5px]">
            切回全部指标
          </button>
        )}
        <button type="button" onClick={onClose} aria-label="收起 AI 草案" title="收起（Esc）" className="ib size-7 rounded-ctl text-muted hover:bg-hover hover:text-fg">
          <X className="size-4" />
        </button>
      </div>

      <div
        className="grid min-h-0 flex-1 grid-cols-[minmax(0,1fr)_minmax(0,1.25fr)] overflow-hidden @max-[720px]:flex @max-[720px]:flex-col @max-[720px]:overflow-y-auto"
        onKeyDown={e => {
          if (e.key === 'Escape') {
            e.preventDefault()
            onClose()
          }
        }}
      >
        <div className="flex min-h-0 flex-col gap-2 overflow-y-auto border-r border-inner p-2.5 @max-[720px]:border-r-0">
          <textarea
            ref={inputRef}
            rows={3}
            value={inputText}
            onChange={e => {
              reqSeqRef.current += 1
              setChecking(false)
              setInputText(e.target.value)
            }}
            onKeyDown={e => {
              if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
                e.preventDefault()
                void runProposal(inputText)
              }
            }}
            placeholder="用中文描述选股意图（支持 且/或 复杂组合，模糊描述会给出澄清建议），或直接粘贴 JSON"
            aria-label="AI 选股意图或 JSON"
            className="field w-full shrink-0 p-2 text-[12px] leading-relaxed"
          />
          <div className="flex flex-wrap items-center gap-1.5">
            <button
              type="button"
              disabled={checking || !inputText.trim()}
              onClick={() => void runProposal(inputText)}
              className="btn btn-pri inline-flex h-7 items-center px-3 text-[12px] disabled:opacity-45"
            >
              {checking ? '大模型解析中…' : '生成并校验草案'}
            </button>
            <span className="text-[11px] text-faint">Ctrl + Enter</span>
          </div>

          <div className="flex flex-wrap items-center gap-1">
            <span className="text-[11px] text-faint">示例：</span>
            {AI_DRAFT_EXAMPLES.map(ex => (
              <button
                key={ex}
                type="button"
                onClick={() => {
                  setInputText(ex)
                  void runProposal(ex)
                }}
                className="max-w-full truncate rounded-ctl border border-line bg-tile/60 px-2 py-0.5 text-[11px] text-muted hover:border-sel-line hover:bg-hover hover:text-fg"
              >
                {ex}
              </button>
            ))}
          </div>

          {bound && !isFresh && (
            <div className="text-[11.5px] text-warn">文本已修改，旧的校验结果已作废，请重新生成。</div>
          )}
          {activeBound?.fallbackNote && (
            <div className="rounded-ctl border border-warn/40 bg-warn-bg/50 px-2 py-1.5 text-[11.5px] text-warn">
              {activeBound.fallbackNote}
            </div>
          )}
          {checkErr && (
            <div className="rounded-ctl border border-warn/40 bg-warn-bg/60 px-2.5 py-2 text-[11.5px] text-warn">
              草案请求失败：{checkErr}
            </div>
          )}
        </div>

        <div className="flex min-h-0 flex-col gap-2 overflow-y-auto p-2.5">
          {!activeBound ? (
            <div className="flex flex-1 items-center justify-center text-center text-[11.5px] text-muted">
              {checking ? '正在调用模型生成结构化选股草案并执行白名单校验…' : '输入选股意图后点击「生成并校验草案」，右侧实时预览条件树与澄清建议'}
            </div>
          ) : (
            <>
              <div className="flex flex-wrap items-center gap-1.5 text-[12px]">
                {activeBound.validation.valid ? (
                  <span className="inline-flex items-center gap-1 font-medium text-fg">
                    <Check className="size-3.5 text-accent" />
                    {activeBound.mode === 'llm' ? `大模型校验通过（${activeBound.model || 'LLM'}）` : '校验通过'}
                  </span>
                ) : (
                  <span className="inline-flex items-center gap-1 font-medium text-warn">
                    <AlertTriangle className="size-3.5" />草案有错误，修正后再载入
                  </span>
                )}
                <span className="ml-auto rounded-ctl bg-tile px-1.5 py-0.5 text-[11px] text-muted">
                  最少历史 {activeBound.validation.requiredBars} 根
                </span>
                <span className={cn('rounded-ctl px-1.5 py-0.5 text-[11px]', activeBound.validation.historyCompatible ? 'bg-tile text-muted' : 'bg-warn-bg text-warn')}>
                  {activeBound.validation.historyCompatible ? '支持历史研究' : '仅实时截面'}
                </span>
              </div>

              {activeBound.explanation && (
                <div className="rounded-ctl bg-tile/70 px-2 py-1 text-[11.5px] text-muted">
                  {activeBound.explanation}
                </div>
              )}

              {previewTree && renderPreviewNode(previewTree, true)}

              {remainingUnresolved.length > 0 && (
                <div className="flex flex-col gap-1.5 rounded-[9px] border border-warn/40 bg-warn-bg/40 p-2">
                  <div className="text-[11.5px] font-medium text-warn">
                    需确认的模糊描述（{remainingUnresolved.length} 项未静默丢弃）：
                  </div>
                  {remainingUnresolved.map(({u, idx}) => {
                    const canAdopt = Boolean(
                      (u.suggestedBlockId && lib.byId.has(`blk:${u.suggestedBlockId}`)) ||
                        (u.suggestedFieldId && lib.byId.has(`fld:${u.suggestedFieldId}`)),
                    )
                    return (
                      <div key={idx} className="flex flex-col gap-1 rounded-ctl border border-inner bg-panel px-2 py-1.5 text-[11.5px]">
                        <div className="flex items-center justify-between gap-2">
                          <span className="font-medium text-fg">「{u.text}」</span>
                          <div className="flex shrink-0 items-center gap-1">
                            {canAdopt && (
                              <button
                                type="button"
                                onClick={() => void adoptUnresolved(idx, u)}
                                className="btn inline-flex h-6 items-center gap-0.5 px-2 text-[11px] text-accent"
                              >
                                <Plus className="size-3" />采纳建议
                              </button>
                            )}
                            <button
                              type="button"
                              onClick={() => setDismissedUnresolved(prev => new Set(prev).add(idx))}
                              className="rounded-ctl px-1.5 py-0.5 text-[11px] text-muted hover:bg-hover hover:text-fg"
                            >
                              忽略
                            </button>
                          </div>
                        </div>
                        <div className="text-[11px] text-muted">{u.reason}</div>
                        {u.suggestedFeature && (
                          <div className="text-[11px] text-fg">建议替代：{u.suggestedFeature}</div>
                        )}
                      </div>
                    )
                  })}
                </div>
              )}

              {activeBound.validation.errors && activeBound.validation.errors.length > 0 && (
                <ul className="list-disc space-y-0.5 pl-4 text-[11.5px] text-warn">
                  {activeBound.validation.errors.map((e, i) => <li key={i}>{e}</li>)}
                </ul>
              )}
              {activeBound.warnings.length > 0 && (
                <ul className="list-disc space-y-0.5 pl-4 text-[11.5px] text-muted">
                  {activeBound.warnings.map((w, i) => <li key={i}>{w}</li>)}
                </ul>
              )}
              {activeBound.validation.compiledBlocks && activeBound.validation.compiledBlocks.length > 0 && (
                <details className="text-[11.5px]">
                  <summary className="cursor-pointer text-muted">
                    <Code2 className="mr-1 inline size-3.5" />编译后的形态公式（{activeBound.validation.compiledBlocks.length}）
                  </summary>
                  {activeBound.validation.compiledBlocks.map(cb => (
                    <div key={cb.ruleId} className="mt-1 rounded-ctl bg-tile px-2 py-1">
                      <span className="font-medium text-fg">{cb.summary}</span>
                      <div className="mt-0.5 break-all font-mono text-[11px] text-muted">{cb.expr}</div>
                    </div>
                  ))}
                </details>
              )}
            </>
          )}
        </div>
      </div>

      {activeBound && (
        <div className="flex shrink-0 flex-wrap items-center gap-1.5 border-t border-inner px-2.5 py-2">
          <button
            type="button"
            disabled={!canApply}
            onClick={() => draft && onReplace(draft)}
            className="btn btn-pri inline-flex h-8 items-center px-3 text-[12px] disabled:opacity-50"
          >
            替换当前草案
          </button>
          <button
            type="button"
            disabled={!canApply}
            onClick={() => draft && onAppend(draft)}
            className="btn inline-flex h-8 items-center px-3 text-[12px] disabled:opacity-50"
          >
            追加到当前条件
          </button>
          <span className="min-w-0 truncate text-[11px] text-faint">
            {remainingUnresolved.length > 0
              ? `还有 ${remainingUnresolved.length} 条模糊描述待确认（可先采纳建议或直接载入已校验部分）`
              : '载入草案不会覆盖任何已保存动态板块'}
          </span>
        </div>
      )}
    </section>
  )
}
