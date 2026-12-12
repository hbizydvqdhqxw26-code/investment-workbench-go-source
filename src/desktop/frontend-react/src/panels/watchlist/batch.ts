// 批量加入的纯解析（照搬复盘版 `watchlist/columns` 同目录的 normCode / parseTokens，行为逐条对齐）：
// 粘贴来源五花八门：纯代码表、同花顺/东财整行「600000 浦发银行 10.5 +1.2%」、逗号/顿号分隔的名称。
// 解析只认文本，不取数；认名称要查股票字典，放在命令里做（见 commands/watchlist.ts）。
// 代码补前缀的 normCode6 已并到 lib/format.ts（与 normalizeCode 共用 exchangeOf6 这一份号段规则，
// WB-CODE-NORMALIZE-BJ）；本模块保持零运行时依赖，`node --experimental-strip-types` 可直接单测。

/** 一次最多处理 200 个（复盘版同值），防止误贴整页文本卡住界面。 */
export const BATCH_MAX = 200

/** tushare 风格 ts_code（600519.SH / 00700.HK）换内部代码（sh600519 / hk00700）。 */
export function toInternal(tsCode: string): string {
  const m = /^(\w+)\.(SH|SZ|BJ|HK)$/i.exec(String(tsCode ?? ''))
  if (!m) return ''
  return m[2].toLowerCase() + m[1].toLowerCase()
}

/** 把粘贴文本拆成待加入的 token（代码原样保留 6 位，名称保留原文）。 */
export function parseBatchTokens(text: string): string[] {
  const out: string[] = []
  for (const line of String(text ?? '').split(/\r?\n/)) {
    const codes = line.match(/\b\d{6}\b/g) || []
    if (codes.length) { out.push(...codes); continue }
    const name = line.replace(/^[\s\d.、,，;；]+|[\s,，;；、]+$/g, '').trim()
    if (name) out.push(name)
  }
  // 一行里用逗号/顿号/制表符写了多个名称的，再拆开
  const flat: string[] = []
  for (const t of out) {
    if (/^\d{6}$/.test(t)) { flat.push(t); continue }
    for (const p of t.split(/[,，;；、\t]+/).map(x => x.trim()).filter(Boolean)) flat.push(p)
  }
  return [...new Set(flat)].slice(0, BATCH_MAX)
}
