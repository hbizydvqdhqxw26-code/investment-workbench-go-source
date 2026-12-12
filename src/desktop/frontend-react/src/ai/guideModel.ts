// 对话空态的引导（R-WB-194 现象 3）：按连接的真实状态分三档，三步都写成能照着做的动作。
// 纯函数、不读 store：单测直接拿三档输入断言文案与「卡在哪一步」。
// 会话是侧栏里的次级列表，不是入口——文案里不出现「点会话开始」这类说法。

export type GuideState = 'none' | 'untested' | 'ready'

export interface GuideStep {
  /** 这一步做什么 */
  text: string
  /** 补充一句（地址 / Key / 模型名这类要点）；没有就不显示 */
  hint?: string
  /** 这一步要去别的页面做（'ai' = AI 接入页） */
  jump?: 'ai'
}

export interface GuideView {
  state: GuideState
  title: string
  steps: GuideStep[]
  /** 当前卡住的那一步（0 起）；ready 时为 null，三步都能走 */
  primary: number | null
}

export interface GuideInput {
  /** 已保存的模型连接数 */
  configs: number
  /** 侧栏实际在用的连接；null = 一条都没有 */
  activeId: number | null
  /** 本次运行里每条连接最近一轮的结果（做了就记，没做过就没有这个键） */
  health: Record<number, 'ok' | 'fail'>
  /** 在用的这条连接填的模型名（空串＝还没填） */
  activeModel: string
}

/** 三档状态：没有连接 / 有连接但这一轮还没跑通 / 跑通过一轮。 */
export function guideStateOf(input: GuideInput): GuideState {
  if (input.configs === 0 || input.activeId == null) return 'none'
  if (input.health[input.activeId] === 'ok') return 'ready'
  return 'untested'
}

export function guideOf(input: GuideInput): GuideView {
  const state = guideStateOf(input)
  if (state === 'none') {
    return {
      state,
      title: '还差一条模型连接',
      primary: 0,
      steps: [
        {text: '到「AI 接入」配一条连接', hint: '接口地址 + 模型名 + API Key；保存前可以先点「测试连接」', jump: 'ai'},
        {text: '回来说一句话', hint: '对话上方会显示会话 ID 和保存状态'},
        {text: '用 @ 添加关注项', hint: '可以选复盘主题或要看的标的'},
      ],
    }
  }
  if (state === 'untested') {
    const noModel = !input.activeModel.trim()
    return {
      state,
      title: noModel ? '连接还缺模型名' : '连接已存好，还没跑通一轮',
      primary: 0,
      steps: [
        noModel
          ? {text: '到「AI 接入」把模型名填上', hint: '先点「测试连接」，接口返回的模型名在结果里可以直接点选', jump: 'ai'}
          : {text: '到「AI 接入」点「测试连接」', hint: '可先获取接口提供的模型名单', jump: 'ai'},
        {text: '在这里问一句', hint: '实际完成一轮对话后确认连接可用'},
        {text: '用 @ 添加关注项', hint: '可以选复盘主题或要看的标的'},
      ],
    }
  }
  return {
    state,
    title: '想让助手做什么？',
    primary: null,
    steps: [
      {text: '直接问一句', hint: '可以复盘市场表现或查询行情数据'},
      {text: '用 @ 添加关注项', hint: '可以选复盘主题或要看的标的'},
      {text: '侧栏里点「会话」挑回以前那段对话', hint: '可以在对话上方复制会话 ID'},
    ],
  }
}
