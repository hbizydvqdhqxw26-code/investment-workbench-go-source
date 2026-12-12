import {InlineCitation} from '../../ui/HoverCard'
import {MeterBar} from '../../views/Bars'

interface PairSpec {
  rule: string
  doNode: React.ReactNode
  dontNode: React.ReactNode
}

const PAIRS: readonly PairSpec[] = [
  {
    rule: '未知（null）画斜纹写「—」，与真实零值严格分开',
    doNode: (
      <div className="flex flex-col gap-2 text-[12px]">
        <div className="grid grid-cols-[64px_1fr_36px] items-center gap-2">
          <span className="text-muted">真实为零</span>
          <MeterBar value={0} max={20} fillClass="bg-up" className="h-2 rounded-[2px]" />
          <span className="num text-right text-fg">0</span>
        </div>
        <div className="grid grid-cols-[64px_1fr_36px] items-center gap-2">
          <span className="text-muted">字段缺失</span>
          <MeterBar value={null} max={20} fillClass="bg-up" className="h-2 rounded-[2px]" />
          <span className="num text-right text-faint">—</span>
        </div>
      </div>
    ),
    dontNode: (
      <div className="flex flex-col gap-2 text-[12px]">
        <div className="grid grid-cols-[64px_1fr_36px] items-center gap-2">
          <span className="text-muted">字段缺失</span>
          <div className="h-2 rounded-[2px] bg-inner" />
          <span className="num text-right text-fg">0</span>
        </div>
        <p className="text-[11px] text-warn">缺数据被渲染成 0 与空轨道，读者误判为真实零涨停</p>
      </div>
    ),
  },
  {
    rule: '指标越界用柔和底色 + 具名极值微标，不套伪焦点 outline 外框',
    doNode: (
      <div className="rounded-ctl bg-warn-bg/60 px-3 py-2">
        <div className="flex items-center justify-between gap-2 text-[11px]">
          <span className="text-muted">涨停数</span>
          <span className="num rounded bg-warn-bg px-1.5 py-0.5 font-medium text-warn">极热 93分位</span>
        </div>
        <div className="num mt-0.5 text-[20px] leading-tight font-semibold text-up">86 家</div>
        <div className="num text-[11px] text-faint">昨同期 54 · +32</div>
      </div>
    ),
    dontNode: (
      <div
        className="rounded-[4px] px-2.5 py-2"
        style={{outline: '1.5px solid var(--accent)', outlineOffset: 2}}
      >
        <div className="text-[11px] text-muted">涨停数</div>
        <div className="num mt-0.5 text-[20px] leading-tight font-semibold text-up">86 家</div>
        <div className="text-[11px] text-warn">孤立描边像卡死的键盘焦点框，且缺少越界说明</div>
      </div>
    ),
  },
  {
    rule: '名称列每行至多 1 枚主语义微标，次级跨源线索收进悬停证据卡',
    doNode: (
      <div className="flex items-center justify-between gap-2 rounded-ctl bg-tile px-3 py-2 text-[12.5px]">
        <div className="flex min-w-0 items-center gap-1.5">
          <span className="truncate font-medium text-fg">中际旭创</span>
          <span className="num text-[11px] text-faint">300308</span>
          <InlineCitation
            size="xs"
            tone="up"
            label="3板"
            heading="中际旭创 · 跨源聚合证据"
            badge="含龙虎榜"
            facts={[
              {label: '连板身位', value: '3板 · 09:38首封'},
              {label: '龙虎底牌', value: '2机构净买 1.42亿'},
              {label: '所属自选', value: '光模块主线'},
            ]}
          />
        </div>
        <span className="num font-medium text-up">+20.00%</span>
      </div>
    ),
    dontNode: (
      <div className="flex items-center justify-between gap-2 rounded-ctl bg-tile px-3 py-2 text-[12.5px]">
        <div className="flex min-w-0 items-center gap-1">
          <span className="text-warn">★</span>
          <span className="truncate font-medium text-fg">中际…</span>
          <span className="rounded bg-up-bg px-1 text-[11px] text-up">3板</span>
          <span className="rounded bg-link-bg px-1 text-[11px] text-link">3机构净买</span>
          <span className="rounded bg-warn-bg px-1 text-[11px] text-warn">异动</span>
        </div>
        <span className="num text-up">+20.00%</span>
      </div>
    ),
  },
  {
    rule: '用留白、字重与淡底分层；禁止面板内卡片套硬边框或双邻边撞线',
    doNode: (
      <div className="grid grid-cols-2 divide-x divide-row-line rounded-ctl bg-tile text-[12px]">
        <div className="px-3 py-2">
          <div className="text-[11px] text-muted">上涨家数</div>
          <div className="num font-semibold text-up">3,412</div>
        </div>
        <div className="px-3 py-2">
          <div className="text-[11px] text-muted">涨跌中位数</div>
          <div className="num font-semibold text-up">+0.84%</div>
        </div>
      </div>
    ),
    dontNode: (
      <div className="rounded-ctl border border-line p-2">
        <div className="grid grid-cols-2 gap-1.5 text-[12px]">
          <div className="rounded border border-line px-2 py-1.5">上涨 3,412</div>
          <div className="rounded border border-line px-2 py-1.5">中位 +0.84%</div>
        </div>
      </div>
    ),
  },
  {
    rule: '选中行用纯中性明度抬升 + 1px 柔和细边，禁止暗底叠彩发脏、加侧边柱或套粗黑框',
    doNode: (
      <div className="flex items-center justify-between gap-2 rounded-[5px] bg-row-on px-3 py-2 text-[12.5px] ring-1 ring-inset ring-sel-line">
        <span className="font-semibold text-fg"><span className="text-warn">★</span> 宁德时代 <span className="num text-[11px] font-normal text-faint">300750</span></span>
        <span className="num font-medium text-up">+20.00%</span>
      </div>
    ),
    dontNode: (
      <div className="flex items-center justify-between gap-2 rounded-[5px] bg-link-bg px-3 py-2 text-[12.5px] shadow-[inset_3px_0_0_var(--accent)]">
        <span className="font-medium text-link"><span className="text-warn">★</span> 宁德时代 <span className="num text-[11px] text-faint">300750</span></span>
        <span className="num font-medium text-up">+20.00%</span>
      </div>
    ),
  },
]

export function ShowcaseDoDont() {
  return (
    <section id="do-dont" aria-labelledby="do-dont-h" className="rounded-panel bg-panel p-4 sm:p-5">
      <div className="mb-4 flex flex-wrap items-baseline justify-between gap-2">
        <h2 id="do-dont-h" className="text-[14px] font-semibold">规范对照（Do / Don&apos;t）</h2>
        <span className="text-[11.5px] text-muted">对应 docs/DESIGN.md 最易反复退化的 5 条高危红线</span>
      </div>
      <div className="flex flex-col gap-4">
        {PAIRS.map((pair, idx) => (
          <div key={pair.rule} className="flex flex-col gap-2 border-b border-row-line pb-4 last:border-b-0 last:pb-0">
            <div className="text-[12px] font-medium text-fg">
              {idx + 1}. {pair.rule}
            </div>
            <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
              <div className="flex flex-col gap-1.5 rounded-ctl bg-bg/60 p-3">
                <span className="text-[11px] font-semibold text-live">推荐（Do）</span>
                {pair.doNode}
              </div>
              <div className="flex flex-col gap-1.5 rounded-ctl bg-bg/60 p-3">
                <span className="text-[11px] font-semibold text-warn">避免（Don&apos;t）</span>
                {pair.dontNode}
              </div>
            </div>
          </div>
        ))}
      </div>
    </section>
  )
}
