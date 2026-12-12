import {useMemo, useState} from 'react'
import {Trash2} from 'lucide-react'
import type {
  PatternBlockWire,
  ScreenFieldDefWire,
  ScreenRuleWire,
  ScreenerHistogramWire,
  TermGlossaryWire,
} from '../../../core/screenerWire'
import {RangeSlider} from '../../../ui/RangeSlider'
import {HistogramRangePlot} from '../../../views/HistogramRangePlot'
import {cn} from '../../../lib/cn'
import {IndicatorGlossaryTip} from '../../superchartShowroom/IndicatorGlossaryTip'
import {termGlossaryToTipEntry} from '../../superchartShowroom/customIndicatorStore'
import {
  buildBlockRule,
  extractBlockRulePayload,
  formatRelaxedRuleAction,
  formatValueWithField,
  parseChineseNumber,
  relaxRuleOneStep,
  toEditableNumber,
} from '../model'

export interface RuleEditorFieldsProps {
  rule: ScreenRuleWire
  field?: ScreenFieldDefWire
  block?: PatternBlockWire
  glossary?: TermGlossaryWire
  histogram?: ScreenerHistogramWire
  onApply: (next: ScreenRuleWire) => void
  onDelete: () => void
  onClose: () => void
}

const OP_LABELS: Record<string, string> = {
  '>=': '≥',
  '<=': '≤',
  '>': '>',
  '<': '<',
  '==': '=',
  '!=': '≠',
  between: '区间',
  in: '属于',
  contains: '包含',
  not_contains: '不含',
}

/** 条件改参表单（在条件区原位展开，不浮在结果上）：语义分档 + 直方图双滑块 / 形态参数步进器 / 枚举多选 / 公式编辑。 */
export function RuleEditorFields({
  rule,
  field,
  block,
  glossary,
  histogram,
  onApply,
  onDelete,
  onClose,
}: RuleEditorFieldsProps) {
  const effectiveGlossary = glossary ?? block?.glossary ?? field?.glossary
  const tipEntry = useMemo(
    () =>
      effectiveGlossary
        ? termGlossaryToTipEntry(block?.name ?? field?.label ?? rule.field, effectiveGlossary)
        : null,
    [effectiveGlossary, block?.name, field?.label, rule.field],
  )
  // Block mode
  const initBlock = useMemo(() => extractBlockRulePayload(rule), [rule])
  const [blockParams, setBlockParams] = useState<Record<string, number>>(() => {
    const out: Record<string, number> = {}
    for (const p of block?.params ?? []) {
      out[p.key] = initBlock.params[p.key] ?? p.default
    }
    return out
  })

  // Field / Expr mode
  const [op, setOp] = useState(rule.op || field?.ops?.[0] || '>=')
  const [v1, setV1] = useState(() =>
    field?.kind === 'number' ? toEditableNumber(rule.value, field.scaleHint) : String(rule.value ?? ''),
  )
  const [v2, setV2] = useState(() =>
    field?.kind === 'number' && rule.value2 != null ? toEditableNumber(rule.value2, field.scaleHint) : '',
  )
  const [boolVal, setBoolVal] = useState(() => rule.value === true || rule.value === 'true')
  const [selectedEnums, setSelectedEnums] = useState<string[]>(() => {
    if (Array.isArray(rule.value)) return rule.value.map(String)
    if (typeof rule.value === 'string' && rule.value.trim()) return [rule.value.trim()]
    return []
  })
  const [err, setErr] = useState<string | null>(null)

  const histMin = histogram?.min ?? 0
  const histMax = histogram?.max ?? 100
  const sliderPair = useMemo(() => {
    if (!histogram || field?.kind !== 'number') return [histMin, histMax]
    const n1 = parseChineseNumber(v1, field.scaleHint)
    const n2 = parseChineseNumber(v2, field.scaleHint)
    if (op === 'between') {
      const lo = n1 != null ? Math.max(histMin, Math.min(histMax, n1)) : histMin
      const hi = n2 != null ? Math.max(lo, Math.min(histMax, n2)) : histMax
      return [lo, hi]
    }
    if (op === '>=' || op === '>') {
      return [n1 != null ? Math.max(histMin, Math.min(histMax, n1)) : histMin, histMax]
    }
    if (op === '<=' || op === '<') {
      return [histMin, n1 != null ? Math.max(histMin, Math.min(histMax, n1)) : histMax]
    }
    return [histMin, histMax]
  }, [histogram, field, v1, v2, op, histMin, histMax])

  function commitNumeric() {
    const p1 = parseChineseNumber(v1, field?.scaleHint)
    if (p1 == null) {
      setErr('请输入有效数值（支持 5亿 / 5000万 / 3.5）')
      return
    }
    let p2: number | undefined
    if (op === 'between') {
      const parsed2 = parseChineseNumber(v2, field?.scaleHint)
      if (parsed2 == null) {
        setErr('请输入区间上限')
        return
      }
      p2 = parsed2
    }
    onApply({...rule, op, value: p1, value2: op === 'between' ? p2 : undefined, enabled: true})
    onClose()
  }

  if (rule.field === 'block' && block) {
    return (
      <div className="flex w-full flex-col gap-3">
        <div>
          <div className="flex items-center justify-between gap-2">
            <span className="inline-flex items-center gap-1 text-[13px] font-semibold text-fg">
              <span>{block.name}</span>
              {tipEntry && <IndicatorGlossaryTip entry={tipEntry} compact triggerLabel={`查看 ${block.name} 术语与公式口径`} align="start" />}
            </span>
            <span className="rounded-ctl bg-tile px-1.5 py-0.5 text-[10px] text-muted">{block.category}</span>
          </div>
          <p className="mt-1 text-[11px] leading-relaxed text-faint">{block.description}</p>
        </div>

        {(block.params ?? []).length > 0 ? (
          <div className="grid gap-x-6 gap-y-2 @[640px]:grid-cols-2">
            {block.params!.map(p => {
              const cur = blockParams[p.key] ?? p.default
              const step = p.step ?? (p.integer ? 1 : 0.1)
              return (
                <div key={p.key} className="flex flex-col gap-1">
                  <div className="flex items-center justify-between text-[11.5px]">
                    <span className="text-muted">{p.label}</span>
                    <span className="num font-medium text-fg">
                      {cur}
                      {p.unit ?? ''}
                    </span>
                  </div>
                  <div className="flex items-center gap-2">
                    <RangeSlider
                      min={p.min}
                      max={p.max}
                      step={step}
                      value={[cur]}
                      ariaLabel={p.label}
                      onValueChange={([nv]) =>
                        setBlockParams(prev => ({...prev, [p.key]: p.integer ? Math.round(nv) : Number(nv.toFixed(2))}))
                      }
                    />
                    <input
                      type="number"
                      min={p.min}
                      max={p.max}
                      step={step}
                      value={cur}
                      onChange={e => {
                        const n = Number(e.target.value)
                        if (Number.isFinite(n)) {
                          setBlockParams(prev => ({...prev, [p.key]: n}))
                        }
                      }}
                      className="field num h-6 w-16 px-1.5 text-right text-[11.5px]"
                    />
                  </div>
                </div>
              )
            })}
          </div>
        ) : (
          <div className="rounded-ctl border border-inner bg-tile/40 px-2.5 py-2 font-mono text-[11px] text-muted">
            {block.defaultExpr}
          </div>
        )}

        <div className="flex items-center justify-between border-t border-line pt-2.5">
          <button type="button" onClick={onDelete} className="btn inline-flex h-7 items-center gap-1 whitespace-nowrap px-2 text-[11.5px] text-muted hover:text-fg">
            <Trash2 className="size-3.5 shrink-0" /> <span>删除</span>
          </button>
          <div className="flex items-center gap-1.5">
            <button type="button" onClick={onClose} className="btn h-7 px-2.5 text-[11.5px]">
              取消
            </button>
            <button
              type="button"
              onClick={() => {
                onApply(buildBlockRule(block, blockParams, rule.id))
                onClose()
              }}
              className="btn btn-pri h-7 px-3 text-[11.5px]"
            >
              应用形态
            </button>
          </div>
        </div>
      </div>
    )
  }

  if (rule.field === 'expr') {
    return (
      <div className="flex w-full flex-col gap-2.5">
        <div className="text-[12.5px] font-semibold text-fg">自定义时间序列公式</div>
        <textarea
          rows={3}
          value={v1}
          onChange={e => {
            setV1(e.target.value)
            setErr(null)
          }}
          placeholder="例如：ma(close, 5) > ma(close, 20) and volume >= ma(volume, 5) * 1.8"
          className="field w-full p-2 font-mono text-[11.5px] leading-relaxed"
        />
        {err && <div className="text-[11px] text-warn">{err}</div>}
        <div className="flex items-center justify-between border-t border-line pt-2">
          <button type="button" onClick={onDelete} className="btn inline-flex h-7 items-center gap-1 whitespace-nowrap px-2 text-[11.5px] text-muted hover:text-fg">
            <Trash2 className="size-3.5 shrink-0" /> <span>删除</span>
          </button>
          <div className="flex items-center gap-1.5">
            <button type="button" onClick={onClose} className="btn h-7 px-2.5 text-[11.5px]">
              取消
            </button>
            <button
              type="button"
              onClick={() => {
                if (!v1.trim()) {
                  setErr('请输入公式内容')
                  return
                }
                onApply({...rule, op: 'eval', value: v1.trim(), enabled: true})
                onClose()
              }}
              className="btn btn-pri h-7 px-3 text-[11.5px]"
            >
              应用公式
            </button>
          </div>
        </div>
      </div>
    )
  }

  const hasHist = field?.kind === 'number' && Boolean(histogram && histogram.bins.length > 0)
  const hasGlossary = Boolean(effectiveGlossary?.summary)
  const gridCols = hasHist && hasGlossary
    ? '@[540px]:grid-cols-[minmax(0,1fr)_minmax(0,1.1fr)] @[840px]:grid-cols-[minmax(0,1fr)_minmax(0,1.1fr)_minmax(180px,0.8fr)]'
    : hasHist
      ? '@[540px]:grid-cols-[minmax(0,1fr)_minmax(0,1.15fr)]'
      : hasGlossary
        ? '@[540px]:grid-cols-[minmax(0,1.15fr)_minmax(180px,0.85fr)]'
        : ''

  return (
    <div className={cn('grid w-full gap-x-4 gap-y-2', gridCols)}>
      <div className="flex items-center justify-between gap-2 @[540px]:col-span-full">
        <div className="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-0.5">
          <div className="flex items-center gap-1 text-[12.5px] font-semibold text-fg">
            <span className="truncate">{field?.label ?? rule.field}</span>
            {tipEntry && <IndicatorGlossaryTip entry={tipEntry} compact triggerLabel={`查看 ${field?.label ?? rule.field} 术语解释`} align="start" />}
          </div>
          <span className="text-[11px] text-faint">
            {field?.category ?? '指标'}
            {field?.historyMode === 'snapshot_only' ? ' · 仅实时截面' : ' · 支持历史回放'}
          </span>
        </div>
        {field?.unit && (
          <span className="shrink-0 rounded-ctl bg-tile px-1.5 py-0.5 text-[11px] text-muted">
            {field.scaleHint === 'yi' ? '亿元' : field.unit}
          </span>
        )}
      </div>

      {/* 左列：语义分档 + 运算符 + 数值输入 */}
      <div className="flex min-w-0 flex-col gap-2">
        {field?.presets && field.presets.length > 0 && (
          <div className="flex flex-wrap gap-1">
            {field.presets.map(preset => {
              const activePreset =
                op === preset.op &&
                toEditableNumber(preset.value, field.scaleHint) === v1 &&
                (preset.op !== 'between' || toEditableNumber(preset.value2, field.scaleHint) === v2)
              return (
                <button
                  key={preset.label}
                  type="button"
                  onClick={() => {
                    setOp(preset.op)
                    setV1(toEditableNumber(preset.value, field.scaleHint))
                    setV2(toEditableNumber(preset.value2, field.scaleHint))
                    setErr(null)
                    onApply({
                      ...rule,
                      op: preset.op,
                      value: preset.value,
                      value2: preset.value2,
                      enabled: true,
                    })
                  }}
                  className={cn(
                    'rounded-ctl border px-2 py-0.5 text-[11px] transition-colors',
                    activePreset
                      ? 'border-accent bg-accent/12 font-medium text-accent'
                      : 'border-line bg-tile/60 text-fg hover:border-accent hover:bg-row-on',
                  )}
                >
                  {preset.label}
                </button>
              )
            })}
          </div>
        )}

        {field?.kind !== 'bool' && (field?.ops?.length ?? 0) > 1 && (
          <div className="flex flex-wrap gap-1">
            {field!.ops.map(o => (
              <button
                key={o}
                type="button"
                onClick={() => setOp(o)}
                className={cn(
                  'rounded-ctl border px-2 py-0.5 text-[11px] transition-colors',
                  op === o
                    ? 'border-accent bg-accent/12 font-medium text-accent'
                    : 'border-line bg-panel text-muted hover:bg-hover hover:text-fg',
                )}
              >
                {OP_LABELS[o] ?? o}
              </button>
            ))}
          </div>
        )}

        {field?.kind === 'bool' ? (
          <div className="flex gap-2">
            {[true, false].map(flag => (
              <button
                key={String(flag)}
                type="button"
                onClick={() => setBoolVal(flag)}
                className={cn(
                  'flex-1 rounded-ctl border py-1 text-[12px] font-medium transition-colors',
                  boolVal === flag
                    ? 'border-accent bg-accent/12 text-accent'
                    : 'border-line bg-panel text-muted hover:bg-hover',
                )}
              >
                {flag ? `是（满足${field.label}）` : `否（排除${field.label}）`}
              </button>
            ))}
          </div>
        ) : field?.kind === 'enum' && field.enumOptions?.length ? (
          <div className="flex flex-wrap gap-1.5">
            {field.enumOptions.map(opt => {
              const active = selectedEnums.includes(opt)
              return (
                <button
                  key={opt}
                  type="button"
                  onClick={() => {
                    if (op === 'in') {
                      setSelectedEnums(prev => (prev.includes(opt) ? prev.filter(x => x !== opt) : [...prev, opt]))
                    } else {
                      setSelectedEnums([opt])
                    }
                  }}
                  className={cn(
                    'rounded-ctl border px-2 py-0.5 text-[11.5px] transition-colors',
                    active
                      ? 'border-accent bg-accent/12 font-medium text-accent'
                      : 'border-line bg-panel text-muted hover:bg-hover hover:text-fg',
                  )}
                >
                  {opt}
                </button>
              )
            })}
          </div>
        ) : field?.kind === 'number' ? (
          <div className="flex items-center gap-1.5">
            <input
              type="text"
              value={v1}
              onChange={e => {
                setV1(e.target.value)
                setErr(null)
              }}
              onKeyDown={e => {
                if (e.key === 'Enter') commitNumeric()
              }}
              placeholder={field.scaleHint === 'yi' ? '如 5（亿元）' : '输入数值'}
              className="field num h-7 min-w-0 flex-1 px-2 text-[12px]"
            />
            {op === 'between' && (
              <>
                <span className="text-[11px] text-faint">至</span>
                <input
                  type="text"
                  value={v2}
                  onChange={e => {
                    setV2(e.target.value)
                    setErr(null)
                  }}
                  onKeyDown={e => {
                    if (e.key === 'Enter') commitNumeric()
                  }}
                  placeholder="上限"
                  className="field num h-7 min-w-0 flex-1 px-2 text-[12px]"
                />
              </>
            )}
          </div>
        ) : (
          <input
            type="text"
            value={v1}
            onChange={e => {
              setV1(e.target.value)
              setErr(null)
            }}
            placeholder="输入关键词，如 半导体 / AI算力"
            className="field h-7 w-full px-2 text-[12px]"
          />
        )}

        {err && <div className="text-[11px] text-warn">{err}</div>}
      </div>

      {/* 中列：分布直方图 + 双滑块 */}
      {hasHist && histogram && field && (
        <div className="flex min-w-0 flex-col justify-center gap-1">
          <HistogramRangePlot
            bins={histogram.bins}
            activeMin={sliderPair[0]}
            activeMax={sliderPair[1]}
            formatValue={v => formatValueWithField(v, field)}
            onPickBin={(bMin, bMax) => {
              setOp('between')
              setV1(toEditableNumber(bMin, field.scaleHint))
              setV2(toEditableNumber(bMax, field.scaleHint))
              setErr(null)
            }}
          />
          <RangeSlider
            min={histMin}
            max={histMax}
            step={Math.max((histMax - histMin) / 100, field.scaleHint === 'yi' ? 1e7 : 0.1)}
            value={sliderPair}
            ariaLabel={field.label}
            onValueChange={([lo, hi]) => {
              setOp('between')
              setV1(toEditableNumber(lo, field.scaleHint))
              setV2(toEditableNumber(hi, field.scaleHint))
              setErr(null)
            }}
          />
        </div>
      )}

      {/* 右列：口径与术语（宽容器下并排展示，收窄时自动隐藏避免拉高） */}
      {hasGlossary && (
        <div className={cn('min-w-0 rounded-[7px] bg-tile/70 px-2.5 py-2 text-[11px] leading-relaxed text-muted', hasHist && 'hidden @[840px]:block')}>
          <div className="mb-0.5 font-medium text-fg">口径说明</div>
          <p className="m-0 line-clamp-3">{effectiveGlossary?.summary}</p>
          {effectiveGlossary?.caveat && <p className="m-0 mt-1 line-clamp-2 text-faint">{effectiveGlossary.caveat}</p>}
        </div>
      )}

      <div className="flex items-center justify-between gap-2 border-t border-line pt-2 @[540px]:col-span-full">
        <div className="flex items-center gap-1.5">
          <button type="button" onClick={onDelete} className="btn inline-flex h-7 items-center gap-1 whitespace-nowrap px-2 text-[11.5px] text-muted hover:text-fg">
            <Trash2 className="size-3.5 shrink-0" /> <span>删除</span>
          </button>
          {(() => {
            const relaxed = relaxRuleOneStep(rule, field)
            if (!relaxed) return null
            return (
              <button
                type="button"
                onClick={() => {
                  setOp(relaxed.op)
                  setV1(toEditableNumber(relaxed.value, field?.scaleHint))
                  setV2(toEditableNumber(relaxed.value2, field?.scaleHint))
                  setErr(null)
                  onApply(relaxed)
                }}
                className="btn h-7 whitespace-nowrap px-2 text-[11.5px] text-fg"
              >
                {formatRelaxedRuleAction(relaxed, field)}
              </button>
            )
          })()}
        </div>
        <div className="flex items-center gap-1.5">
          <button type="button" onClick={onClose} className="btn h-7 px-2.5 text-[11.5px]">
            完成
          </button>
          <button
            type="button"
            onClick={() => {
              if (field?.kind === 'bool') {
                onApply({...rule, op: '==', value: boolVal, enabled: true})
                onClose()
              } else if (field?.kind === 'enum') {
                if (!selectedEnums.length) {
                  setErr('请至少选择一项')
                  return
                }
                onApply({
                  ...rule,
                  op,
                  value: op === 'in' ? selectedEnums : selectedEnums[0],
                  enabled: true,
                })
                onClose()
              } else if (field?.kind === 'number') {
                commitNumeric()
              } else {
                if (!v1.trim()) {
                  setErr('请输入匹配关键词')
                  return
                }
                onApply({...rule, op, value: v1.trim(), enabled: true})
                onClose()
              }
            }}
            className="btn btn-pri h-7 px-3 text-[11.5px]"
          >
            应用条件
          </button>
        </div>
      </div>
    </div>
  )
}
