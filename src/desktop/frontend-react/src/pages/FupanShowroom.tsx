import {useEffect, useState} from 'react'
import {app} from '../core/appState'
import {execute} from '../core/commands'
import {startAcpPermissionBridge} from '../core/acpPermission'
import {backend} from '../core/backend'
import {emitMockACPPermission, mockACPPermissionDecisions} from '../core/mockBackend'
import {MOCK_REVIEW_DAY} from '../core/mockWorkflow'
import {pulseSeries} from '../core/intradayPulse'
import type {IntradayPulseRowWire} from '../core/intradayWire'
import {AcpPermissionDialog} from '../shell/AcpPermissionDialog'
import {Segmented} from '../ui/Segmented'
import {IntradayTimelineView, type TimelineItem} from '../views/IntradayTimelineView'
import {FupanPage} from './FupanPage'

// 组件开发台「复盘」批次：ACP 通用会话页、每日报告只读态、盘中实况轴、ACP 权限确认层，
// 全部走离线 mockBackend；URL ?batch=fupan&sample=<session|report|timeline|permission>&w=<1200|310> 直达。

type Sample = 'session' | 'report' | 'timeline' | 'permission'
type Width = '1200' | '310'

const SAMPLES: {value: Sample; label: string}[] = [
  {value: 'session', label: '通用会话'},
  {value: 'report', label: '每日报告'},
  {value: 'timeline', label: '实况轴'},
  {value: 'permission', label: '权限弹层'},
]
const WIDTHS: {value: Width; label: string}[] = [
  {value: '1200', label: '1200×680'},
  {value: '310', label: '310×680'},
]

const params = typeof location !== 'undefined' ? new URLSearchParams(location.search) : null
const initialSample = (SAMPLES.find(s => s.value === params?.get('sample'))?.value ?? 'session') as Sample
const initialWidth: Width = params?.get('w') === '310' ? '310' : '1200'

const PULSE_ROWS: IntradayPulseRowWire[] = Array.from({length: 241}, (_, i) => {
  const t = i <= 120 ? 9 * 60 + 30 + i : 13 * 60 + (i - 120)
  const time = `${String(Math.floor(t / 60)).padStart(2, '0')}:${String(t % 60).padStart(2, '0')}`
  const median = Math.round((Math.sin(i / 28) * 0.9 + i / 240 * 0.6 - 0.2) * 100) / 100
  return {time, up: null, down: null, flat: null, median, amount_total: null, sh_index_pct: null, zt: null, zb: null, dt: null, seal_rate: null, max_board: null, y_rate: null}
})

const ITEMS: TimelineItem[] = [
  {id: 'a', at: `${MOCK_REVIEW_DAY}T09:42:00+08:00`, kind: 'note', text: '@贵州茅台 放量突破前高，白酒跟风', entities: ['贵州茅台']},
  {id: 'b', at: `${MOCK_REVIEW_DAY}T10:15:00+08:00`, kind: 'workflow', text: '半导体板块异动：5 分钟涨幅 2.1%', entities: ['半导体']},
  {id: 'c', at: `${MOCK_REVIEW_DAY}T11:02:00+08:00`, kind: 'alert', text: '高位股炸板 3 家，炸板率升至 24%'},
  {id: 'd', at: `${MOCK_REVIEW_DAY}T13:24:00+08:00`, kind: 'ai', text: 'AI 轨迹：主线仍在半导体，分歧点在 13:20 前后'},
  {id: 'e', at: `${MOCK_REVIEW_DAY}T14:48:00+08:00`, kind: 'note', text: '尾盘情绪回暖，涨停 63 家，连板高度 6 板未断，明天看半导体能否继续晋级', entities: ['半导体', '宁德时代']},
]

function TimelineSample() {
  const [draft, setDraft] = useState('看 @宁德')
  const [items, setItems] = useState(ITEMS)
  const suggestions = draft.endsWith('@宁德') ? [{key: 'sz300750', label: '宁德时代', hint: 'sz300750'}] : []
  return (
    <IntradayTimelineView
      title={`盘中实况 ${MOCK_REVIEW_DAY.slice(5)}`}
      pulse={pulseSeries(PULSE_ROWS, 'median')}
      pulseLabel="中位数涨幅脉搏"
      items={items}
      draft={draft}
      onDraftChange={t => setDraft(t)}
      onSubmit={() => { setItems(x => [...x, {id: `n${x.length}`, at: `${MOCK_REVIEW_DAY}T14:59:00+08:00`, kind: 'note', text: draft}]); setDraft('') }}
      suggestions={suggestions}
      onPickSuggestion={() => setDraft('看 @宁德时代 ')}
      onItemDragStart={(it, e) => e.dataTransfer.setData('text/plain', it.text)}
      onRangeDragStart={(r, e) => e.dataTransfer.setData('text/plain', `${r.from}-${r.to}`)}
      onPickItem={() => {}}
    />
  )
}

function PermissionSample() {
  const [log, setLog] = useState(mockACPPermissionDecisions())
  useEffect(() => {
    const stop = startAcpPermissionBridge(backend())
    emitMockACPPermission()
    const t = setInterval(() => setLog(mockACPPermissionDecisions()), 300)
    return () => { clearInterval(t); stop() }
  }, [])
  return (
    <div className="flex flex-col gap-2 p-3 text-[12px] text-muted">
      <button type="button" className="btn self-start" onClick={() => emitMockACPPermission()}>再来一条权限请求</button>
      <p>离线回传记录（关窗 / Esc / 超时都应是 reject）：</p>
      <pre className="rounded-ctl bg-tile px-2 py-1.5 text-[11.5px] whitespace-pre-wrap break-all text-fg">{JSON.stringify(log, null, 2)}</pre>
    </div>
  )
}

function FupanSample({view}: {view: 'session' | 'report'}) {
  useEffect(() => {
    void (async () => {
      if (view === 'session') {
        app.set(s => ({
          ...s,
          aiEngine: 'acp:codex',
          contextMeter: {used: 4820, limit: 128000, compressing: false},
          messages: [
            {id: 'demo-u1', role: 'user', time: '15:02', text: '汇总今日涨停池结构与主线板块，列出关键工具依据。', refs: []},
            {
              id: 'demo-a1',
              role: 'ai',
              time: '15:02',
              sentAt: `${MOCK_REVIEW_DAY} 15:02:05`,
              status: 'done',
              reasoning: '先拉取当日涨停池快照，再核对连板高度与主线板块分布。',
              steps: ['通知（info）：已连接观澜行情 MCP'],
              fetches: [
                {callId: 'tc-1', name: 'pool_snapshot', status: 'ok', args: '{"date":"2026-11-27"}', result: '{"zt":63,"zb":17,"dt":4,"max_board":6}'},
              ],
              acpEvents: [
                {kind: 'plan', text: '计划：1. 查涨停池（已完成） 2. 归纳主线板块（已完成）', payload: {sessionUpdate: 'plan', entries: [{content: '查涨停池', status: 'completed'}, {content: '归纳主线板块', status: 'completed'}]}},
                {kind: 'config', text: '当前模式：default；配置更新：reasoning_effort=high', payload: {sessionUpdate: 'current_mode_update', currentModeId: 'default'}},
                {kind: 'commands', text: '可用命令：/review, /clear', payload: {sessionUpdate: 'available_commands_update', availableCommands: [{name: 'review', description: '复盘'}]}},
                {kind: 'context', text: '上下文用量：4820 / 128000', payload: {sessionUpdate: 'usage_update', used: 4820, size: 128000}},
              ],
              text: '今日涨停 **63** 家、炸板 **17** 家、跌停 **4** 家，连板高度维持 **6 板**，主线集中在半导体与白酒两条方向。',
              refs: [],
              timing: {startedAt: `${MOCK_REVIEW_DAY} 15:02:01`, firstTokenMs: 420, totalMs: 2850},
            },
          ],
        }))
        await execute('fupan.setView', {view: 'session'}, 'user')
      } else {
        await execute('fupan.selectDay', {day: MOCK_REVIEW_DAY}, 'user')
        await execute('fupan.setView', {view: 'report'}, 'user')
      }
    })()
  }, [view])
  return <FupanPage />
}

export function FupanShowroom() {
  const [sample, setSample] = useState<Sample>(initialSample)
  const [width, setWidth] = useState<Width>(initialWidth)
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <Segmented ariaLabel="复盘样板" value={sample} options={SAMPLES} onChange={setSample} />
        <Segmented ariaLabel="样板尺寸" value={width} options={WIDTHS} onChange={setWidth} />
      </div>
      <div
        data-fupan-sample={sample}
        className="relative overflow-hidden rounded-panel border border-line bg-panel shadow-(--panel-shadow)"
        style={{width: width === '310' ? 310 : 1200, height: 680, maxWidth: '100%'}}
      >
        {sample === 'session' && <FupanSample key="session" view="session" />}
        {sample === 'report' && <FupanSample key="report" view="report" />}
        {sample === 'timeline' && <TimelineSample />}
        {sample === 'permission' && <PermissionSample />}
      </div>
      <AcpPermissionDialog />
    </div>
  )
}
