// 事务级批量加自选 + 统一选股筛选器 + 动态板块线缆协议类型
// 直接派生自 Wails v2.15.0 官方生成产物 `wailsjs/go/models.ts`（单一真源，由 CI Drift Check 守住零漂移）
import type {data as WailsData, screener as WailsScreener} from '../../wailsjs/go/models'

/** 递归剥离 Wails v2 生成类上的 convertValues 方法（支持可选联合类型）。 */
type WailsPlain<T> = T extends (infer U)[]
  ? WailsPlain<U>[]
  : T extends (...args: never[]) => unknown
    ? never
    : T extends object
      ? {
          [K in keyof T as T[K] extends (...args: never[]) => unknown ? never : K]: WailsPlain<T[K]>
        }
      : T

/** 对 Go 指针/omitempty 输出 DTO 的可选数值与布尔字段放宽允许 null（保留精确字段名与类型检查）。 */
type NullableOptScalars<T> = {
  [K in keyof T]: undefined extends T[K]
    ? Exclude<T[K], undefined> extends number | boolean
      ? T[K] | null
      : T[K]
    : T[K]
}

type WailsOutput<T> = NullableOptScalars<WailsPlain<T>>

export type BatchWatchlistItemWire = WailsPlain<WailsData.BatchWatchlistItem>
export type BatchWatchlistRequestWire = WailsPlain<WailsData.BatchWatchlistRequest>
export type BatchWatchlistFailureWire = WailsPlain<WailsData.BatchWatchlistFailure>
export type BatchWatchlistResultWire = WailsPlain<WailsData.BatchWatchlistResult>
export type BatchWatchlistUndoRequestWire = WailsPlain<WailsData.BatchWatchlistUndoRequest>

export type ScreenScopeKind = 'all' | 'market' | 'board' | 'pool' | 'group' | 'codes'
export type ScreenScopeWire = Omit<WailsPlain<WailsScreener.ScreenScope>, 'kind'> & {
  kind: ScreenScopeKind | string
}

export type ScreenOp = '>=' | '<=' | '>' | '<' | '==' | '!=' | 'between' | 'in' | 'contains' | 'not_contains' | 'eval'
export type ScreenRuleWire = Omit<WailsPlain<WailsScreener.ScreenRule>, 'op' | 'value' | 'value2'> & {
  op: ScreenOp | string
  value?: unknown
  value2?: unknown
}

export type ScreenRuleGroupWire = Omit<WailsPlain<WailsScreener.ScreenRuleGroup>, 'logic' | 'rules'> & {
  logic: 'and' | 'or' | string
  rules: ScreenRuleWire[]
}

export interface ScreenRuleNodeWire {
  id: string
  kind: 'all' | 'any' | 'rule' | string
  name?: string
  enabled: boolean
  rule?: ScreenRuleWire
  children?: ScreenRuleNodeWire[]
}

export type ScreenExclusionsWire = WailsPlain<WailsScreener.ScreenExclusions>

export type ScreenSpecWire = Omit<
  WailsPlain<WailsScreener.ScreenSpec>,
  'scope' | 'mode' | 'exclude' | 'rules' | 'ruleGroups' | 'sortDir'
> & {
  scope: ScreenScopeWire
  mode?: 'live' | 'close' | string
  exclude?: ScreenExclusionsWire
  rules: ScreenRuleWire[]
  ruleGroups?: ScreenRuleGroupWire[]
  where?: ScreenRuleNodeWire
  sortDir?: 'desc' | 'asc' | string
}

export type FieldBucketWire = Omit<WailsPlain<WailsScreener.FieldBucket>, 'value' | 'value2'> & {
  value?: unknown
  value2?: unknown
}

export type LegendNoteWire = WailsPlain<WailsScreener.LegendNote>
export type TermGlossaryWire = Omit<WailsPlain<WailsScreener.TermGlossary>, 'legendGuide'> & {
  legendGuide?: LegendNoteWire[]
}
export type IndicatorGlossaryEntryWire = Omit<
  WailsPlain<WailsScreener.IndicatorGlossaryEntry>,
  'glossary' | 'subTerms'
> & {
  glossary: TermGlossaryWire
  subTerms?: Record<string, TermGlossaryWire>
}

export type CustomIndicatorVarWire = WailsPlain<WailsScreener.CustomIndicatorVar>
export type CondColorRuleWire = WailsPlain<WailsScreener.CondColorRule>
export type CustomIndicatorOutputWire = Omit<WailsPlain<WailsScreener.CustomIndicatorOutput>, 'rules'> & {
  rules?: CondColorRuleWire[]
}
export type CustomIndicatorSpecWire = Omit<
  WailsPlain<WailsScreener.CustomIndicatorSpec>,
  'vars' | 'outputs' | 'glossary'
> & {
  vars?: CustomIndicatorVarWire[]
  outputs: CustomIndicatorOutputWire[]
  glossary: TermGlossaryWire
}
export type CustomIndicatorValidationWire = WailsPlain<WailsScreener.CustomIndicatorValidation>
export type CustomIndicatorDraftResultWire = Omit<
  WailsPlain<WailsData.CustomIndicatorDraftResult>,
  'spec' | 'validation'
> & {
  spec: CustomIndicatorSpecWire
  validation: CustomIndicatorValidationWire
}
export type CustomIndicatorSeriesResultWire = Omit<
  WailsPlain<WailsScreener.CustomIndicatorSeriesResult>,
  'values'
> & {
  values: (number | null)[]
}
export type EvalCustomIndicatorResultWire = Omit<
  WailsPlain<WailsScreener.EvalCustomIndicatorResult>,
  'series'
> & {
  series: CustomIndicatorSeriesResultWire[]
}
export type EvalCustomIndicatorsRequestWire = Omit<
  WailsPlain<WailsData.EvalCustomIndicatorsRequest>,
  'bars' | 'drafts'
> & {
  bars?: WailsPlain<WailsData.KLineData>[]
  drafts?: CustomIndicatorSpecWire[]
}

export type ScreenFieldDefWire = Omit<
  WailsPlain<WailsScreener.FieldDef>,
  'kind' | 'scaleHint' | 'presets' | 'historyMode' | 'status' | 'glossary'
> & {
  kind: 'number' | 'enum' | 'bool' | 'text' | 'time' | 'expr' | string
  scaleHint?: 'raw' | 'pct' | 'yi' | 'wan' | 'time' | string
  presets?: FieldBucketWire[]
  historyMode?: 'point_in_time' | 'snapshot_only' | string
  status?: 'ready' | 'planned' | string
  glossary?: TermGlossaryWire
}

export type BlockParamDefWire = WailsPlain<WailsScreener.BlockParamDef>
export type PatternBlockWire = Omit<WailsPlain<WailsScreener.PatternBlock>, 'historyMode' | 'params' | 'glossary'> & {
  params?: BlockParamDefWire[]
  historyMode: 'point_in_time' | 'snapshot_only' | string
  glossary?: TermGlossaryWire
}

export type ScreenerCatalogWire = Omit<
  WailsPlain<WailsData.ScreenerCatalog>,
  'fields' | 'blocks' | 'indicatorGlossary' | 'customIndicators'
> & {
  fields: ScreenFieldDefWire[]
  blocks?: PatternBlockWire[]
  indicatorGlossary?: IndicatorGlossaryEntryWire[]
  customIndicators?: CustomIndicatorSpecWire[]
}

export type KeyBarRefWire = WailsPlain<WailsScreener.KeyBarRef>
export type HitEvidenceWire = WailsPlain<WailsScreener.HitEvidence>
export type ScreenerRowWire = WailsOutput<WailsData.ScreenerRow>

export type ScreenerHistogramBinWire = WailsPlain<WailsData.ScreenerHistogramBin>
export type ScreenerHistogramWire = WailsPlain<WailsData.ScreenerHistogram>
export type ScreenerAggregateWire = WailsOutput<WailsData.ScreenerAggregate>

export interface ScreenerUnknownItemWire {
  code: string
  name: string
  stage: 'prefilter' | 'rule' | string
  field?: string
  fieldLabel?: string
  reason: string
}

export type RuleFunnelStatWire = Omit<
  WailsPlain<WailsScreener.RuleFunnelStat>,
  'groupLogic' | 'kind' | 'parentId' | 'depth' | 'nodeKind'
> & {
  groupLogic?: 'scope' | 'exclude' | 'and' | 'or' | string
  kind: 'scope' | 'exclude' | 'rule' | 'group' | string
  parentId?: string
  depth?: number
  nodeKind?: 'all' | 'any' | 'rule' | string
  unknownSamples?: ScreenerUnknownItemWire[]
}

export type ScreenerGroupAggregateWire = WailsOutput<WailsScreener.ScreenerGroupAggregate>
export type CompiledBlockPreviewWire = WailsPlain<WailsScreener.CompiledBlockPreview>

export type ScreenSpecDraftValidationWire = Omit<
  WailsPlain<WailsScreener.ScreenSpecDraftValidation>,
  'normalized'
> & {
  normalized: ScreenSpecWire
}

export interface UnresolvedDraftItemWire {
  text: string
  reason: string
  suggestedFeature?: string
  suggestedFieldId?: string
  suggestedBlockId?: string
}

export interface ScreenDraftProposalWire {
  mode: 'llm' | 'offline_fallback' | string
  model?: string
  explanation?: string
  spec: ScreenSpecWire
  validation: ScreenSpecDraftValidationWire
  unresolved?: UnresolvedDraftItemWire[]
  warnings?: string[]
  error?: string
}

export type ScreenerResultWire = Omit<
  WailsPlain<WailsData.ScreenerResult>,
  'ruleFunnel' | 'groups' | 'spec' | 'rows' | 'summary' | 'dataStatus'
> & {
  ruleFunnel?: RuleFunnelStatWire[]
  groups?: ScreenerGroupAggregateWire[]
  unknownItems?: ScreenerUnknownItemWire[]
  spec: ScreenSpecWire
  rows: ScreenerRowWire[]
  summary: ScreenerAggregateWire
  dataStatus?: 'ok' | 'partial' | 'stale' | 'unavailable' | 'empty' | string
}

export type DynamicBoardSummaryWire = Omit<WailsOutput<WailsData.DynamicBoardSummary>, 'dataStatus'> & {
  dataStatus?: 'ok' | 'partial' | 'stale' | 'unavailable' | 'empty' | string
}

export type DynamicBoardMemberWire = WailsOutput<WailsScreener.DynamicBoardMember>
export type DynamicBoardEventWire = Omit<WailsOutput<WailsScreener.DynamicBoardEvent>, 'kind'> & {
  kind: 'enter' | 'exit' | string
}

export type DynamicBoardStateWire = Omit<WailsPlain<WailsScreener.DynamicBoardState>, 'members' | 'recentEvents'> & {
  members: Record<string, DynamicBoardMemberWire>
  recentEvents?: DynamicBoardEventWire[]
}

export type DynamicBoardTickBoardReportWire = WailsPlain<WailsData.DynamicBoardTickBoardReport>
export type DynamicBoardTickReportWire = Omit<
  WailsPlain<WailsData.DynamicBoardTickReport>,
  'events' | 'summaries'
> & {
  events?: DynamicBoardEventWire[]
  summaries?: DynamicBoardSummaryWire[]
}

export type ScreenerStudyRequestWire = Omit<WailsPlain<WailsData.ScreenerStudyRequest>, 'spec'> & {
  spec: ScreenSpecWire
}

export type StudyHorizonStatWire = WailsPlain<WailsScreener.StudyHorizonStat>
export type StudyGroupStatWire = WailsPlain<WailsScreener.StudyGroupStat>
export type StudyHitWire = Omit<WailsOutput<WailsScreener.StudyHit>, 'returns'> & {
  returns?: Record<string, number>
}
export type StudyResultWire = Omit<
  WailsPlain<WailsScreener.StudyResult>,
  'byYear' | 'bySignalDate' | 'hits'
> & {
  byYear?: StudyGroupStatWire[]
  bySignalDate?: StudyGroupStatWire[]
  hits: StudyHitWire[]
}

/** 运行时 Wails EventsOn('dynamicBoard:update') 广播负载（非 RPC 绑定）。 */
export interface DynamicBoardUpdateEventWire {
  boardId?: string
  boardName?: string
  tradeDate?: string
  confirmedCount?: number
  settled?: boolean
  dataStatus?: string
  at?: string
  targetDate?: string
  phase?: string
  skipped?: boolean
  boards?: DynamicBoardTickBoardReportWire[]
  events?: DynamicBoardEventWire[]
  summaries?: DynamicBoardSummaryWire[]
}
