import {ColorPair} from './ColorPair'

const COLOR_ROLES = [
  {name: '画布正文', background: 'bg', foreground: 'fg', note: '工作台底面主文字'},
  {name: '面板正文', background: 'panel', foreground: 'fg', note: '卡片与表格主文字'},
  {name: '面板次级文字', background: 'panel', foreground: 'muted', note: '次级说明与单位'},
  {name: '面板弱标注', background: 'panel', foreground: 'faint', note: '表头、轴签与时间戳'},
  {name: '摘要块正文', background: 'tile', foreground: 'fg', note: '内嵌摘要与状态条'},
  {name: '选中行正文', background: 'row-on', foreground: 'fg', note: '纯中性明度抬升 + 1px 柔和细边'},
  {name: '上涨语义', background: 'up-bg', foreground: 'up', note: '随红涨绿跌切换'},
  {name: '下跌语义', background: 'down-bg', foreground: 'down', note: '随红涨绿跌切换'},
  {name: '异常警示', background: 'warn-bg', foreground: 'warn', note: '缺数、背离与异动提醒'},
  {name: '交互强调与引用', background: 'link-bg', foreground: 'link-fg', note: '引用胶囊、激活筛选与期现对照'},
] as const

const TYPE_TOKENS = [
  {
    token: '--fs-count',
    spec: '20px / 1.0 / 600 / tabular-nums',
    use: '核心主读数（现价、涨停数）',
    sample: '295.20  +1.83%  1,238 家',
    cls: 'num text-[20px] leading-none font-semibold tracking-tight text-fg',
  },
  {
    token: '--fs-count-sm',
    spec: '16px / 1.1 / 600 / tabular-nums',
    use: '窄格缩小主读数（不同屏混用）',
    sample: '453.60  +4.26%  86 家',
    cls: 'num text-[16px] leading-tight font-semibold text-fg',
  },
  {
    token: 'panel-title',
    spec: '13.5–14px / 1.35 / 600',
    use: '面板标题与区块名',
    sample: '板块成分股 · 电池 BK1042',
    cls: 'text-[14px] leading-snug font-semibold text-fg',
  },
  {
    token: 'table-body',
    spec: '12.5–13px / 1.4 / 400–500',
    use: '高频表格与列表行正文',
    sample: '宁德时代 300750 · 成交 128.4 亿 · 换手 2.41%',
    cls: 'num text-[13px] leading-snug text-fg',
  },
  {
    token: 'control-label',
    spec: '11.5–12px / 1.3 / 500',
    use: '工具条按钮、分段与浮层选项',
    sample: '按涨幅降序 · 首板 25 · 跨日复盘',
    cls: 'text-[12px] leading-snug font-medium text-muted',
  },
  {
    token: 'caption-floor',
    spec: '11px / 1.35 / 400（常规底线）',
    use: '表头、页脚口径与坐标轴刻度（禁止新增 9–10px）',
    sample: '截至 2026-11-06 15:00 · 全市场快照 5,342 / 5,356',
    cls: 'num text-[11px] leading-snug text-faint',
  },
] as const

const SURFACES = [
  {token: '--bg', label: 'L0 画布底', cls: 'bg-bg border border-line-soft', role: '工作台底面，非纯白/纯黑'},
  {token: '--panel', label: 'L1 面板体', cls: 'bg-panel border border-line shadow-panel', role: '承载主表格、图表与核心读数'},
  {token: '--tile', label: 'L2 内嵌摘要', cls: 'bg-tile', role: '无外框淡底分区，禁止套硬边卡'},
  {token: '--seg', label: 'L3 控件槽', cls: 'bg-seg', role: '分段轨道与柔和下拉底槽'},
  {token: '--float', label: 'L4 浮层菜单', cls: 'bg-float border border-line shadow-float', role: '下拉菜单、证据卡与右键菜单'},
] as const

const CHANNELS = [
  {name: '方向色（涨 / 跌）', sample: <span className="num inline-flex gap-1.5"><b className="rounded bg-up-bg px-1.5 py-0.5 text-up">+4.26%</b><b className="rounded bg-down-bg px-1.5 py-0.5 text-down">-2.18%</b></span>, rule: '表达涨跌方向，跟随设置的全局红绿对调'},
  {name: '计数 / 连板高度', sample: <span className="num inline-flex items-center gap-1.5"><i className="inline-block h-2 w-10 rounded-[2px] bg-up/80" /><b className="text-up">4 板</b></span>, rule: '表达涨停/连板高度，不混作板块强弱结论'},
  {name: '警示 / 异动 / 关注', sample: <span className="rounded bg-warn-bg px-1.5 py-0.5 font-medium text-warn">部分缺失 · 异动</span>, rule: '仅用于缺数、过期、背离与盘中异动提醒，零条记录不用警示色'},
  {name: '选中 / 当前联动标的', sample: <span className="num rounded-[5px] bg-row-on px-2 py-0.5 font-semibold text-fg ring-1 ring-inset ring-sel-line">宁德时代 300750</span>, rule: '纯中性明度抬升 + 1px 柔和细边，暗底绝不叠彩发脏，不加侧边柱也不套粗黑框'},
  {name: '交互强调 / 焦点 / 引用', sample: <span className="rounded-full bg-link-bg px-2 py-0.5 font-medium text-link">已引用 · 现货升水</span>, rule: '专司焦点环、排序箭头、参照条与 AI 引用，全屏面积 < 2%'},
  {name: '未知斜纹（null ≠ 0）', sample: <span className="inline-flex items-center gap-2"><i className="inline-block h-2.5 w-14 rounded-[2px] border border-line wb-hatch" /><span className="num text-faint">—</span></span>, rule: '缺数据一律画斜纹并写「—」，与真实零值严格分开'},
] as const

export function ShowcaseFoundations() {
  return (
    <div className="flex flex-col gap-6">
      <section id="foundations-colors" aria-labelledby="foundations-colors-h" className="rounded-panel bg-panel p-4 sm:p-5">
        <div className="mb-3 flex flex-wrap items-baseline justify-between gap-2">
          <h2 id="foundations-colors-h" className="text-[14px] font-semibold">色彩角色与实时 WCAG 对比度</h2>
          <span className="text-[11.5px] text-muted">切换浅深主题或红绿映射时自动重算；正文基线 ≥ 4.5:1</span>
        </div>
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-5">
          {COLOR_ROLES.map(role => (
            <ColorPair key={`${role.background}-${role.foreground}`} {...role} />
          ))}
        </div>
      </section>

      <section id="foundations-type" aria-labelledby="foundations-type-h" className="rounded-panel bg-panel p-4 sm:p-5">
        <div className="mb-3 flex flex-wrap items-baseline justify-between gap-2">
          <h2 id="foundations-type-h" className="text-[14px] font-semibold">字号阶梯与等宽数字标尺</h2>
          <span className="text-[11.5px] text-muted">固定字阶不缩放，常规轴签与辅助字底线 11px</span>
        </div>
        <div className="overflow-x-auto">
          <table className="w-full min-w-[560px] border-collapse text-left">
            <thead>
              <tr className="border-b border-inner text-[11px] text-faint">
                <th className="py-2 pr-3 font-medium">角色</th>
                <th className="py-2 pr-3 font-medium">规格</th>
                <th className="py-2 pr-3 font-medium">用途</th>
                <th className="py-2 font-medium">真实样例</th>
              </tr>
            </thead>
            <tbody>
              {TYPE_TOKENS.map(item => (
                <tr key={item.token} className="border-b border-row-line last:border-b-0">
                  <td className="num py-2.5 pr-3 text-[11.5px] font-medium text-fg">{item.token}</td>
                  <td className="num py-2.5 pr-3 text-[11px] text-muted">{item.spec}</td>
                  <td className="py-2.5 pr-3 text-[11.5px] text-muted">{item.use}</td>
                  <td className="py-2.5">
                    <span className={item.cls}>{item.sample}</span>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>

      <section id="foundations-surface" aria-labelledby="foundations-surface-h" className="rounded-panel bg-panel p-4 sm:p-5">
        <div className="mb-3 flex flex-wrap items-baseline justify-between gap-2">
          <h2 id="foundations-surface-h" className="text-[14px] font-semibold">五层表面与圆角层级</h2>
          <span className="text-[11.5px] text-muted">分组顺序：间距对齐 → 字号字重 → 淡底色 → 细线框</span>
        </div>
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-5">
          {SURFACES.map(s => (
            <div key={s.token} className="flex flex-col gap-2">
              <div className={`flex h-16 items-end rounded-panel p-3 ${s.cls}`}>
                <span className="text-[12px] font-medium text-fg">{s.label}</span>
              </div>
              <div className="px-0.5 text-[11px]">
                <div className="num font-medium text-fg">{s.token}</div>
                <div className="text-muted">{s.role}</div>
              </div>
            </div>
          ))}
        </div>
      </section>

      <section id="foundations-channels" aria-labelledby="foundations-channels-h" className="rounded-panel bg-panel p-4 sm:p-5">
        <div className="mb-3 flex flex-wrap items-baseline justify-between gap-2">
          <h2 id="foundations-channels-h" className="text-[14px] font-semibold">语义编码契约（专色专义）</h2>
          <span className="text-[11.5px] text-muted">状态不单靠颜色表达，每种颜色只承担唯一语义</span>
        </div>
        <div className="grid grid-cols-1 gap-2.5 md:grid-cols-2">
          {CHANNELS.map(ch => (
            <div key={ch.name} className="flex flex-col gap-1.5 rounded-ctl bg-tile px-3 py-2.5 text-[11.5px]">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="font-medium text-fg">{ch.name}</span>
                {ch.sample}
              </div>
              <p className="text-muted">{ch.rule}</p>
            </div>
          ))}
        </div>
      </section>
    </div>
  )
}
