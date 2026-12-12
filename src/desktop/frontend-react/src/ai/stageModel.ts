import type {ChatMessage, ChatStage} from '../core/appState'

// 结构化阶段的纯规则（R-WB-264）：把一条回复按 mark_step 的 at 切成「导语 + 每阶段一段」，
// 以及把整个会话的阶段汇成可跳转的目录。这里不碰 store 与 DOM，node 单测直接 import
// （stageModel.test.mjs）。ChatPane 只按结果画分隔线与目录。

/** 一段正文：stage 为 null 是第一处标记之前的导语；否则是这一阶段标题之后收到的正文。 */
export interface StageSegment {
  stage: ChatStage | null
  text: string
}

/** 目录里的一项：指向某条消息里的第 index 个阶段分隔线。 */
export interface StageAnchor {
  msgId: string
  index: number
  seq: number
  title: string
  summary?: string
}

/** at 的防御：缺失/非法时取上一处切点（这一段正文为空），并夹在 [prev, len] 内保持单调。
 *  流式期间 at 只会随正文增长；读回的旧数据若越界，按正文实际长度截断，不越过本条消息。 */
function clampCut(at: unknown, prev: number, len: number): number {
  const n = typeof at === 'number' && Number.isFinite(at) ? Math.floor(at) : prev
  return Math.min(Math.max(n, prev), len)
}

/** 按阶段切正文：结果第一段是导语（可能为空串），之后每段以该阶段的分隔线开头。 */
export function stageSegments(text: string, stages: readonly ChatStage[] | null | undefined): StageSegment[] {
  const s = String(text ?? '')
  if (!stages?.length) return [{stage: null, text: s}]
  const segments: StageSegment[] = [{stage: null, text: ''}]
  let prev = 0
  for (const stage of stages) {
    const cut = clampCut(stage.at, prev, s.length)
    segments[segments.length - 1].text = s.slice(prev, cut)
    segments.push({stage, text: ''})
    prev = cut
  }
  segments[segments.length - 1].text = s.slice(prev)
  return segments
}

/** 会话目录：按消息顺序收集每条回复上的阶段；条数不足 2 时界面不出现目录（由 ChatPane 判）。 */
export function stageDirectory(messages: readonly ChatMessage[] | null | undefined): StageAnchor[] {
  const out: StageAnchor[] = []
  for (const m of messages ?? []) {
    const stages = m.stages ?? []
    stages.forEach((st, index) => {
      out.push({
        msgId: m.id,
        index,
        seq: st.seq,
        title: st.title,
        ...(st.summary ? {summary: st.summary} : {}),
      })
    })
  }
  return out
}

/** 分隔线的锚点 id：目录点击与渲染共用这一处，换会话后消息 id 不同，锚点不会串。 */
export function stageAnchorId(msgId: string, index: number): string {
  return `stage-${msgId}-${index}`
}
