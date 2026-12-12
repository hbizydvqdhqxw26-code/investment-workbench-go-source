import {z} from 'zod'
import {defineCommand} from '../core/commands'
import {collectFeedback, saveFeedback} from '../core/diag'
import {showToast} from '../core/toast'

// 一键报问题（工具收拢 T7）：快捷键 Ctrl+Alt+R、命令面板、模型/脚本都走这一条。
// 取证内容在 core/diag.ts 里打包（界面状态、操作记录、控制台错误、光标下的容器与文案）；
// 写盘交给 Go 的 ReportUiIssue（数据目录 agent-feedback/，只追加）。没有这条绑定的旧 exe
// 不假装成功：记录留在页面里，并说清怎么取走。

defineCommand({
  id: 'ui.reportIssue',
  title: '一键报问题：打包界面状态、最近操作、控制台错误与光标下的容器，写进数据目录 agent-feedback/（Ctrl+Alt+R）',
  params: z.object({
    title: z.string().max(200).optional().describe('一句话说清哪里不对，如「盘口页脚来源和自选不一致」'),
    detail: z.string().max(1000).optional().describe('实际看到什么、期望是什么；光标下的容器与最近操作会自动带上'),
  }),
  risk: 'edit',
  async run({title, detail}) {
    const bundle = await collectFeedback({title, detail})
    let file: string | null = null
    try {
      file = await saveFeedback(bundle)
    } catch (e) {
      // 绑定了但写失败（目录不可写、整包过大被拒…）：记录仍在页面里，别让用户以为报上去了
      showToast(`上报没写成：${e instanceof Error ? e.message : String(e)}；记录还在页面里（window.__wbReport.last()）`, {
        tone: 'error',
        ms: 8000,
      })
      return {saved: false, file: null}
    }
    if (file) {
      showToast(`已记录这个问题：${file}（含截图与界面状态，开发者可直接定位）`, {tone: 'info', ms: 6000})
      return {saved: true, file}
    }
    showToast('记录已在页面里，但当前后端没有写入通道（缺 ReportUiIssue 绑定），本次未写盘', {
      tone: 'warn',
      ms: 8000,
    })
    return {saved: false, file: null}
  },
})
