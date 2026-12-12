import assert from 'node:assert/strict'
import {dateParam, localDate} from '../../lib/format.ts'
import {
  appendChunk,
  canSave,
  deleteOk,
  displayStatus,
  draftBody,
  draftFilename,
  draftText,
  emptyNote,
  eventMatches,
  failureReason,
  durationText,
  triggerText,
  hasDraft,
  HISTORY_COLS,
  HISTORY_PLAN,
  isGenerating,
  isEmptySuccess,
  isErrorDump,
  KIND_LABEL,
  kindParam,
  mdFilename,
  mdText,
  noReportSuccess,
  pageFrom,
  recordFrom,
  recordPacket,
  sortHistory,
  statusMeta,
} from './model.ts'

// 运行：node --experimental-strip-types src/panels/review/review.test.mjs
let n = 0
const ok = (cond, msg) => { assert.ok(cond, msg); n += 1 }
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }

// ---------------- 1. 日期切换 ----------------
const now = new Date(2026, 10, 9, 10, 30) // 2026-11-09
eq(dateParam('2026-11-06', now), '2026-11-06', '合法日期原样用')
eq(dateParam(undefined, now), '2026-11-09', '没参数回今天')
eq(dateParam('', now), '2026-11-09', '空串回今天（不把 "" 当日期）')
eq(dateParam('2026/11/06', now), '2026-11-09', '坏格式不猜，回今天')
eq(dateParam('2026-11-6', now), '2026-11-09', '不补零也当坏格式')
eq(localDate(new Date(2026, 0, 5)), '2026-01-05', '日期补零')
eq(kindParam('strategy'), 'strategy')
eq(kindParam('daily'), 'daily')
eq(kindParam('什么'), 'daily', '认不出的页签回默认「每日复盘」')
eq(kindParam(undefined), 'daily')
eq(KIND_LABEL.strategy, '盘前策略')

// ---------------- 2. 状态映射 ----------------
eq(statusMeta('success'), {label: '已生成', tone: 'green'})
eq(statusMeta('failed'), {label: '生成失败', tone: 'red'})
eq(statusMeta('generating'), {label: '生成中', tone: 'accent'})
eq(statusMeta('pending'), {label: '待生成', tone: 'muted'})
ok(statusMeta('partial').label.includes('未知状态'), '不认识的状态原样报「未知」，不当成功')
eq(statusMeta(null).label, '未知状态', '没有状态＝未知，不是已生成')
ok(statusMeta(undefined).tone === 'muted')
eq(isGenerating('generating'), true)
eq(isGenerating('pending'), true, '排队中也锁按钮')
eq(isGenerating('success'), false)
eq(isGenerating(null), false)

// ---------------- 3. 记录归一（成功 / 失败 / 空日） ----------------
const dailyRaw = {
  id: 7, reviewDate: '2026-11-06', status: 'success',
  summary: '沪指收 3968.52', content: '## 一、市场概况\n正文\n', aiConfigId: 1, sysPromptId: 0,
  triggerType: 'manual', errorMessage: '', generatedAt: '2026-11-06T15:32:11+08:00', durationMs: 82400,
}
const rec = recordFrom(dailyRaw, 'daily')
eq(rec.date, '2026-11-06')
eq(rec.status, 'success')
eq(rec.summary, '沪指收 3968.52')
eq(rec.content, '## 一、市场概况\n正文\n', '正文原样（结尾换行也不丢）')
eq(rec.generatedAt, '2026-11-06T15:32:11+08:00')
eq(rec.durationMs, 82400)
eq(rec.kind, 'daily')

// 盘前策略读 strategyDate，同一份归一
eq(recordFrom({...dailyRaw, strategyDate: '2026-11-07', reviewDate: undefined}, 'strategy').date, '2026-11-07', '盘前策略取 strategyDate')
eq(recordFrom({...dailyRaw, strategyDate: '2026-11-07', reviewDate: undefined}, 'strategy').kind, 'strategy')

// 失败日：errorMessage 留着，正文是 null（不造一份空正文当成功）
const failed = recordFrom({id: 3, reviewDate: '2026-11-04', status: 'failed', errorMessage: 'AI 返回内容为空', content: '', durationMs: 41230}, 'daily')
eq(failed.status, 'failed')
eq(failed.errorMessage, 'AI 返回内容为空')
eq(failed.content, null, '空正文＝null，不是 ""')
eq(failed.summary, null, '空摘要＝null')
eq(failed.generatedAt, null)

// 零值耗时：Go 没算过写 0，按未知（不是「0 毫秒」）
eq(recordFrom({reviewDate: '2026-11-04', status: 'failed', durationMs: 0}, 'daily').durationMs, null)
eq(recordFrom({reviewDate: '2026-11-04', status: 'success', durationMs: 0}, 'daily').durationMs, null)

// 换行规范化：CRLF → LF（导出与显示都用这一份；其余逐字不动）
eq(recordFrom({reviewDate: '2026-11-06', content: 'a\r\nb\r\n'}, 'daily').content, 'a\nb\n', 'CRLF 统一成 LF')

// 空日：Go 按日取回 null；坏形状也按「没有」处理
eq(recordFrom(null, 'daily'), null, '没有这天的记录')
eq(recordFrom(undefined, 'daily'), null)
eq(recordFrom('x', 'daily'), null)
eq(recordFrom({}, 'daily'), null, '既无日期也无 id：不是一条记录')
eq(recordFrom({status: 'success'}, 'daily'), null, '只有状态没有日期：也不当成一条')

// ---------------- 4. 历史页 ----------------
const page = pageFrom({
  list: [
    {id: 1, reviewDate: '2026-11-05', status: 'success', summary: 'b', durationMs: 1000},
    {id: 2, reviewDate: '2026-11-06', status: 'success', summary: 'a', durationMs: 2000},
    null,
  ],
  total: 2, page: 1, pageSize: 10, totalPages: 1,
}, 'daily')
eq(page.list.map(r => r.date), ['2026-11-06', '2026-11-05'], '历史按日期倒序')
eq(page.total, 2)
eq(pageFrom(null, 'daily'), null, '取数失败：null（与「历史为空」分开）')
eq(pageFrom({list: []}, 'daily').list, [], '真的没有记录：空数组')
eq(pageFrom({list: []}, 'daily').total, 0)
eq(pageFrom({list: []}, 'daily').totalPages, 1)
eq(sortHistory([]).length, 0)

// ---------------- 5. 耗时 / 触发方式 ----------------
eq(durationText(null), '—', '没算过写 —')
eq(durationText(500), '500ms')
eq(durationText(1000), '1.0s')
eq(durationText(82400), '82.4s')
eq(triggerText('cron'), '定时')
eq(triggerText('manual'), '手动')
eq(triggerText(null), '—')

// ---------------- 6. Markdown 保存 ----------------
eq(mdFilename('daily', '2026-11-06'), '每日复盘_2026-11-06.md')
eq(mdFilename('strategy', '2026-11-07'), '盘前策略_2026-11-07.md')
const md = '## 一、市场概况\n\n- 涨停 65 家\n- 跌停 4 家\n\n| a | b |\n|---|---|\n| 1 | 2 |\n'
eq(mdText(recordFrom({reviewDate: '2026-11-06', content: md}, 'daily')), md, '导出内容与接口 content 逐字一致')
eq(mdText(recordFrom({reviewDate: '2026-11-06', content: ''}, 'daily')), null, '没有正文＝null（不导出空文件）')
eq(mdText(null), null)
eq(canSave(recordFrom({reviewDate: '2026-11-06', status: 'success', content: md}, 'daily')), true)
eq(canSave(recordFrom({reviewDate: '2026-11-06', status: 'success', content: ''}, 'daily')), false)
eq(canSave(recordFrom({reviewDate: '2026-11-06', status: 'failed', content: md}, 'daily')), false, '失败日即使有残留正文也不给保存')
eq(canSave(null), false)

// ---------------- 7. 删除 / 空日文案 / 流式事件 ----------------
eq(deleteOk('删除成功'), true)
eq(deleteOk('删除失败：数据库忙'), false)
eq(deleteOk(''), false)
eq(deleteOk(null), false)
eq(emptyNote('daily'), '该日未生成每日复盘')
eq(emptyNote('strategy'), '该日未生成盘前策略')
eq(eventMatches('2026-11-06', '2026-11-06'), true)
eq(eventMatches('2026-11-05', '2026-11-06'), false, '别的日期的进度不串进来')
eq(eventMatches(undefined, '2026-11-06'), false)
eq(appendChunk('## 一', '\n正文'), '## 一\n正文')
eq(appendChunk('a', undefined), 'a', '坏 chunk 不抛')
eq(appendChunk('a', 123), 'a')

// ---------------- 8. 窄格列规则（卡面第 4 条） ----------------
eq(HISTORY_COLS.map(c => c.key), ['date', 'status', 'summary', 'duration'], '列序照卡面：日期/状态/摘要/耗时')
ok(!HISTORY_COLS.some(c => c.cls.includes('hidden')), '列显隐不再写在类名里，交给 HISTORY_PLAN')
ok(HISTORY_COLS[0].cls.includes('whitespace-nowrap'), '日期不折行')
// 列预算：日期 92 / 状态 76 / 操作 52 常驻，耗时 300 出现，摘要吃剩余宽度（底线 16）
eq(HISTORY_PLAN.threshold('date'), null, '日期永远在')
eq(HISTORY_PLAN.threshold('status'), null, '状态永远在')
eq(HISTORY_PLAN.threshold('ops'), null, '操作列永远在')
eq(HISTORY_PLAN.threshold('summary'), null, '摘要是主列，从最窄一档就在（截断显示）')
eq(HISTORY_PLAN.threshold('duration'), 300, '耗时仍在 300 出现（与旧手写断点一致）')
eq(HISTORY_PLAN.visibleAt(299).has('duration'), false, '299 宽：耗时还没进来')
eq(HISTORY_PLAN.mainWidthAt(420), 420 - 92 - 76 - 52 - 64, '420 宽：摘要拿到 136')

// ---------------- 9. success 但没有报告 不能显示成「已生成」（WB-DAILY-REVIEW-EMPTY-SUCCESS-FE） ----------------
// 真实库那一行（只读核对 data/stock.db：id=5 / 2026-11-05）的逐字形状：
const REAL_ERR = '❌ React Agent 调用失败：[NodeRunError] error, status code: 401, status: 401 Unauthorized, message: Invalid Authentication'
const realDump = recordFrom({
  id: 5, reviewDate: '2026-11-05', status: 'success', summary: REAL_ERR,
  content: `${REAL_ERR}\n------------------------\nnode path: [chat]`,
  errorMessage: '', triggerType: 'cron', durationMs: 1888,
}, 'daily')
eq(canSave(realDump), false, '真实坏记录：正文只有报错，不给保存')
eq(mdText(realDump), null, '也不导出成 .md（那不是报告）')
eq(isErrorDump(realDump), true, '认出「成功但正文只有错误话术」')
eq(isEmptySuccess(realDump), false, '它正文不空，是另一类坏形状')
eq(noReportSuccess(realDump), true)
const dsReal = displayStatus(realDump)
eq(dsReal.label, '生成失败（无内容）', '真实记录的状态列不再写「已生成」')
eq(dsReal.tone, 'red')
eq(dsReal.errorDump, true)
eq(dsReal.reason, 'React Agent 调用失败：[NodeRunError] error, status code: 401, status: 401 Unauthorized, message: Invalid Authentication', '原因去掉「❌」，其余逐字')

// 同一类的另一种样子：正文干脆是空串
const emptyOk = recordFrom({id: 7, reviewDate: '2026-11-02', status: 'success', summary: '❌ Agent 初始化失败', content: '', errorMessage: ''}, 'daily')
eq(isEmptySuccess(emptyOk), true)
eq(isErrorDump(emptyOk), false, '空正文不是错误话术')
eq(noReportSuccess(emptyOk), true)
eq(canSave(emptyOk), false, '与 canSave 同源：不能保存＝没有报告正文')
const dsEmpty = displayStatus(emptyOk)
eq(dsEmpty.label, '生成失败（无内容）')
eq(dsEmpty.tone, 'red', '警示色，不用绿色')
eq(dsEmpty.emptySuccess, true)
eq(dsEmpty.reason, 'Agent 初始化失败', '原因去掉「❌」装饰，原文保留')

// 有正文的 success 照旧
const okRec = recordFrom({id: 8, reviewDate: '2026-11-06', status: 'success', summary: '摘要', content: '## 一\n正文'}, 'daily')
eq(isEmptySuccess(okRec), false)
eq(isErrorDump(okRec), false)
eq(noReportSuccess(okRec), false)
eq(displayStatus(okRec).label, '已生成')
eq(displayStatus(okRec).tone, 'green')
eq(displayStatus(okRec).reason, null)
eq(mdText(okRec), '## 一\n正文', '正常报告照旧导出')

// 判断不能误伤：正文与摘要同一句但带 Markdown 标题/多行内容的，是报告
const headed = recordFrom({reviewDate: '2026-11-01', status: 'success', summary: '沪指收 3968.52', content: '# 复盘\n沪指收 3968.52'}, 'daily')
eq(isErrorDump(headed), false, '带标题的不当错误话术')
const multi = recordFrom({reviewDate: '2026-11-01', status: 'success', summary: '沪指收 3968.52', content: '沪指收 3968.52\n涨停 65 家'}, 'daily')
eq(isErrorDump(multi), false, '多行正文是报告，不是只剩一句')
eq(canSave(multi), true)

// 两者都没有：reason 给 null，界面据此写「后端没有给出失败原因」
const bare = recordFrom({id: 9, reviewDate: '2026-10-31', status: 'success', content: ''}, 'daily')
eq(displayStatus(bare).label, '生成失败（无内容）')
eq(displayStatus(bare).reason, null, '没有原因：界面写「后端没有给出失败原因」，不写空')
eq(failureReason(recordFrom({reviewDate: '2026-10-31', status: 'failed', errorMessage: '⚠️ 超时'}, 'daily')), '超时', 'errorMessage 优先，装饰去掉')
eq(failureReason(recordFrom({reviewDate: '2026-10-31', status: 'failed', summary: '✅ 不该成功'}, 'daily')), '不该成功', '没有 errorMessage 用 summary')

// failed / pending / generating / 未知：现有映射不变
const failedDs = displayStatus(recordFrom({id: 10, reviewDate: '2026-11-04', status: 'failed', errorMessage: 'AI 返回内容为空'}, 'daily'))
eq(failedDs.label, '生成失败')
eq(failedDs.tone, 'red')
eq(failedDs.reason, 'AI 返回内容为空')
eq(failedDs.emptySuccess, false)
eq(failedDs.errorDump, false)
eq(displayStatus(recordFrom({reviewDate: '2026-11-04', status: 'failed'}, 'daily')).reason, null)
eq(displayStatus(recordFrom({reviewDate: '2026-11-04', status: 'pending'}, 'daily')).label, '待生成')
eq(displayStatus(recordFrom({reviewDate: '2026-11-04', status: 'generating'}, 'daily')).label, '生成中')
ok(displayStatus(recordFrom({reviewDate: '2026-11-04', status: 'partial'}, 'daily')).label.includes('未知状态'), '未知状态原样报')
eq(displayStatus(null).emptySuccess, false, '没有记录不是空成功')
eq(displayStatus(null).errorDump, false)
eq(isEmptySuccess(null), false)
eq(isErrorDump(null), false)
eq(noReportSuccess(null), false, '没有记录不算「成功但没报告」')

// ---------------- 10. 历史列表行没有正文：不能因为 content 空就把好记录判失败 ----------------
const p2 = pageFrom({
  list: [
    {id: 1, reviewDate: '2026-11-06', status: 'success', summary: '沪指收 3968.52（+0.42%），涨停 65 家', durationMs: 82400},
    {id: 5, reviewDate: '2026-11-05', status: 'success', summary: REAL_ERR, durationMs: 1888},
    {id: 3, reviewDate: '2026-11-04', status: 'failed', summary: '', errorMessage: 'AI 返回内容为空', durationMs: 41230},
  ],
  total: 3, page: 1, pageSize: 10, totalPages: 1,
}, 'daily')
eq(p2.list.every(r => r.contentKnown === false), true, '列表行标记「不带正文」')
eq(p2.list.every(r => r.content === null), true, '列表行没有正文')
const goodRow = p2.list.find(r => r.date === '2026-11-06')
eq(noReportSuccess(goodRow), false, '好记录（列表行）不因为没有正文被判失败')
eq(displayStatus(goodRow).label, '已生成', '好记录状态列照旧')
eq(displayStatus(goodRow).noReport, false)
const badRow = p2.list.find(r => r.date === '2026-11-05')
eq(noReportSuccess(badRow), true, '列表行靠摘要开头的「❌」认出坏记录')
eq(displayStatus(badRow).label, '生成失败（无内容）')
eq(displayStatus(badRow).noReport, true)
eq(displayStatus(badRow).reason.startsWith('React Agent 调用失败'), true, '原因去掉装饰后是原文')
eq(displayStatus(p2.list.find(r => r.date === '2026-11-04')).label, '生成失败', 'failed 行照旧')
// 按日取回的完整记录仍按正文判（同一份摘要，正文健康就不算失败）
const goodFull = recordFrom({id: 1, reviewDate: '2026-11-06', status: 'success', summary: '沪指收 3968.52（+0.42%），涨停 65 家', content: '## 一、市场概况\n正文\n'}, 'daily')
eq(noReportSuccess(goodFull), false)
eq(displayStatus(goodFull).label, '已生成')

// ---------------- 11. 生成中断：半成品照常显示，失败提示不替代内容（R-WB-255） ----------------
const DRAFT = '<!--daily-report-->\n## 一、市场概况\n上涨 3200 家，涨停 65 家'
const cut = recordFrom({
  id: 12, reviewDate: '2026-11-10', status: 'failed',
  errorMessage: '生成中断：距最后一次进度（2026-11-10 03:20:00）已超过 10 分钟；已保留 27 字草稿，可从断点续写',
  draft: DRAFT, draftChars: 27, lastProgressAt: '2026-11-10T03:20:00+08:00', content: '',
}, 'daily')
eq(cut.draft, DRAFT, '草稿原样读回')
eq(cut.draftChars, 27, '列表/按日都以 Go 下发的字数为准')
eq(cut.lastProgressAt, '2026-11-10T03:20:00+08:00', '最后进度时刻单独一列，不从开始时间推')
eq(hasDraft(cut), true)
eq(draftText(cut), '## 一、市场概况\n上涨 3200 家，涨停 65 家', '草稿去掉起点标记，可读正文从报告开头起')
const cutDs = displayStatus(cut)
eq(cutDs.label, '生成中断', '有草稿的中断写「生成中断」，不是笼统的「生成失败」')
eq(cutDs.tone, 'red')
eq(cutDs.interrupted, true)
eq(cutDs.reason.startsWith('生成中断：距最后一次进度'), true, '原因原样给出，带最后进度时刻与草稿字数')
eq(canSave(cut), false, '中断草稿不走「保存 Markdown」（那条只给成功报告）')
eq(mdText(cut), null)

// 列表行只有字数、没有全文：仍知道有草稿，但没有正文可渲染
const listCut = recordFrom({id: 12, reviewDate: '2026-11-10', status: 'failed', errorMessage: '生成中断：…', draftChars: 27}, 'daily', false)
eq(hasDraft(listCut), true, '只有字数也算留下过草稿')
eq(draftText(listCut), null, '列表行没有全文，渲染处退回「重新打开后显示」')
eq(displayStatus(listCut).interrupted, true)

// 没有草稿的失败照旧：「生成失败」不等于有内容
const plainFail = recordFrom({id: 13, reviewDate: '2026-11-09', status: 'failed', errorMessage: 'AI 返回内容为空'}, 'daily')
eq(hasDraft(plainFail), false)
eq(displayStatus(plainFail).label, '生成失败')
eq(displayStatus(plainFail).interrupted, false)
eq(displayStatus(null).interrupted, false)

// 成功记录的残留草稿不当成中断（正常路径会清空 draft）
const okWithDraft = recordFrom({reviewDate: '2026-11-08', status: 'success', content: '## 一\n正文', draft: DRAFT, draftChars: 27}, 'daily')
eq(displayStatus(okWithDraft).label, '已生成')
eq(displayStatus(okWithDraft).interrupted, false)

// 缺 markdown 起点标记时退回「## 一、」，两样都没有就原样
eq(draftBody('前言…\n## 一、市场概况\n正文'), '## 一、市场概况\n正文', '没有标记就从第一章起')
eq(draftBody('只有一段话'), '只有一段话', '都认不出时原样给出，不丢内容')
eq(draftBody(''), null)
eq(draftBody(null), null)
eq(draftBody('<!--daily-report-->'), null, '只有标记＝没有正文')
eq(draftFilename('daily', '2026-11-10'), '每日复盘_2026-11-10_中断草稿.md')
eq(draftFilename('strategy', '2026-11-11'), '盘前策略_2026-11-11_中断草稿.md')

// ---------------- 12. 记录包：版本、输入依据与来源标签（R-WB-269） ----------------
const versioned = recordFrom({
  id: 21, reviewDate: '2026-11-11', status: 'success', summary: '沪指收 4012.33',
  content: '## 一、市场概况\n正文', version: 3,
  inputAsOf: '2026-11-11 15:00:00', inputDigest: 'abc123def456',
  inputAsOfNote: '', generatedAt: '2026-11-11T15:31:00+08:00', durationMs: 88000,
}, 'daily')
eq(versioned.version, 3, '版本号原样归一')
eq(versioned.inputAsOf, '2026-11-11 15:00:00', '输入时点按 C01 形态原样给出')
eq(versioned.inputDigest, 'abc123def456')
eq(versioned.inputAsOfNote, null, '空 note 写 null，不拿空串冒充说明')
const packet = recordPacket(versioned)
eq(packet.content_kind, 'ai_judgment', '来源标签写明是 AI 判断')
eq(packet.version, 3)
eq(packet.input_as_of, '2026-11-11 15:00:00')
eq(packet.input_digest, 'abc123def456')
eq(packet.input_note, null)
eq(packet.status, 'success', '现有字段语义不变')
eq(packet.summary, '沪指收 4012.33')
eq(packet.content, '## 一、市场概况\n正文')
eq(packet.display_status, '已生成')

// 迁移前的老记录 / 未成功生成：version 0 是「没有版本」，不是第 0 版
const legacy = recordFrom({id: 22, reviewDate: '2026-11-07', status: 'success', content: '## 一\n旧正文', version: 0}, 'daily')
eq(legacy.version, null, 'Go 零值 0 按未知写 null')
eq(recordPacket(legacy).version, null)
eq(recordPacket(legacy).input_as_of, null, '没有依据时给 null，不编时点')
const noMeta = recordPacket(recordFrom({id: 23, reviewDate: '2026-11-11', status: 'pending'}, 'daily'))
eq(noMeta.version, null)
eq(noMeta.input_as_of, null)
eq(noMeta.content_kind, 'ai_judgment', '来源标签只描述记录种类，不按状态变成别的')

// 时点认不出：null + note 说明（C01）
const unknownAsOf = recordFrom({id: 24, reviewDate: '2026-11-08', status: 'success', content: 'x', version: 1, inputAsOfNote: '素材里没有行情日期，输入时点未知'}, 'daily')
eq(unknownAsOf.inputAsOf, null)
eq(recordPacket(unknownAsOf).input_note, '素材里没有行情日期，输入时点未知')

// ---------------- 12.1 中断草稿同源：recordPacket 带出 draft / draftChars（WB-AI-DIRECT-READ-5GAPS-20261111-01） ----------------
// 与 Go 直读工具 wb_review_records 同一条事实：status=failed、180 字草稿，两边都要完整带出。
const draft180 = '草'.repeat(180)
const failedWithDraft = recordFrom({
  id: 25, reviewDate: '2026-11-11', status: 'failed', content: '',
  draft: draft180, draftChars: 180, version: 2,
  lastProgressAt: '2026-11-11T15:31:00+08:00', errorMessage: '模型输出中断',
}, 'daily')
eq(failedWithDraft.draft?.length, 180, '草稿全文按 rune 读入')
const draftPacket = recordPacket(failedWithDraft)
eq(draftPacket.draft, draft180, 'recordPacket 完整带出 draft')
eq(draftPacket.draft_chars, 180, 'recordPacket 带出 draftChars=180')
eq(draftPacket.last_progress_at, '2026-11-11T15:31:00+08:00', '带出判中断用的最后进展时刻')
eq(draftPacket.status, 'failed', '状态原样保留')
eq(draftPacket.version, 2, '草稿所属版本一起带出')
eq(draftPacket.content_kind, 'ai_judgment', '来源标签不因失败而改变')
// 成功记录 draft 已清空：如实给 null 与 0，不编造半篇
const successNoDraft = recordFrom({id: 26, reviewDate: '2026-11-11', status: 'success', content: '## 一\n正文', draft: '', draftChars: 0}, 'daily')
eq(recordPacket(successNoDraft).draft, null, '没有草稿写 null')
eq(recordPacket(successNoDraft).draft_chars, 0, '没有草稿写 0，不拿正文长度冒充')

console.log(`PASS reviewModel: ${n} 条断言全部通过`)
