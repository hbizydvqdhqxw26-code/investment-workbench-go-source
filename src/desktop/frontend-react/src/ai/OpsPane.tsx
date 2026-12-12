import {useState} from 'react'
import {Undo2} from 'lucide-react'
import {opsLog, undo, type OpEntry} from '../core/commands'
import {useStore} from '../core/store'
import {cn} from '../lib/cn'

// 操作记录（R-WB-023）：主文案是命令自己给的中文一句话（「把容器填入「盘口」」），
// 命令 id 与参数只进悬停里的诊断，不占主文案；纯界面动作（切页签、翻页、开合侧栏、
// 收组件库、编辑事务边界）根本不进这份记录，只在缓存里留一条。
// 撤销本身不是命令，不新增记录；撤销后原条目标「已撤」，下一次撤销落在前一条真实修改上。
// 撤销按顺序（后进先出）：只有最近一条可撤销的操作给按钮，更早的写了为什么不能点。

export function OpsPane() {
  const ops = useStore(opsLog, s => s)
  const [err, setErr] = useState<string | null>(null)
  const newestEntry = [...ops].reverse().find(o => o.undoable && !o.undone)
  async function runUndo(seq?: number) {
    const r = await undo(seq)
    setErr(r.ok ? null : r.error)
  }
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex flex-none flex-col gap-1 px-3.5 py-2">
        <div className="flex items-center justify-between text-[11.5px] text-faint">
          <span>最近 {ops.length} 条 · 新的在上</span>
          <button
            type="button"
            disabled={newestEntry == null}
            className="btn inline-flex h-7 items-center gap-1 px-2"
            title={newestEntry ? `撤销：${textOf(newestEntry)}` : '没有可撤销的操作'}
            onClick={() => void runUndo()}
          >
            <Undo2 size={13} />撤销最近一步
          </button>
        </div>
        {err && <p className="rounded-ctl bg-tile px-2 py-1 text-[11.5px] text-fg">{err}</p>}
      </div>
      <ol className="min-h-0 flex-1 overflow-auto px-2 pb-2">
        {ops.length === 0 && <li className="px-1.5 py-6 text-center text-faint">还没有操作。改动画布或组件的动作会记在这里。</li>}
        {[...ops].reverse().map(o => <Row key={o.seq} o={o} newest={newestEntry?.seq} onUndo={() => void runUndo(o.seq)} />)}
      </ol>
    </div>
  )
}

const textOf = (o: OpEntry) => o.text ?? o.title

function Row({o, newest, onUndo}: {o: OpEntry; newest: number | undefined; onUndo: () => void}) {
  const open = o.undoable && !o.undone
  // 命令 id 与参数是排障用的（R-WB-023 / R-WB-237）：主文案只留中文一句话，
  // 原始 JSON 收进每行默认收起的「诊断」，正常界面不摆内部枚举。
  const detail = `${o.id} ${JSON.stringify(o.params)}`
  return (
    <li
      className={cn('grid grid-cols-[1fr_auto] items-center gap-x-2 rounded-ctl px-1.5 py-1.5 hover:bg-hover', o.undone && 'opacity-55')}
    >
      <div className="min-w-0">
        <div className="flex items-center gap-1.5">
          <span className={cn('flex-none rounded px-1 text-[10px] leading-4 font-semibold', o.source === 'ai' ? 'bg-link-bg text-link' : 'bg-tile text-muted')}>{o.source === 'ai' ? 'AI' : '用户'}</span>
          <span className={cn('truncate text-[12px] font-medium', o.undone && 'line-through')}>{textOf(o)}</span>
          <span className="num ml-auto flex-none text-[10.5px] text-faint">{o.time}</span>
        </div>
        {!o.ok && <div className="pt-0.5 text-[11px] text-fg">失败：{o.error}</div>}
        <details className="mt-0.5 text-[10.5px] leading-[1.5] text-faint" data-op-diag="1">
          <summary className="cursor-default">诊断</summary>
          <span className="num block break-all">{detail}</span>
        </details>
      </div>
      {open && o.seq === newest
        ? <button type="button" className="ib" aria-label={`撤销：${textOf(o)}`} title={`撤销：${textOf(o)}`} onClick={onUndo}><Undo2 size={13} /></button>
        : open
          ? <span className="w-[26px] text-center text-[10.5px] text-faint" title="撤销要按顺序：先撤更近的那一步，这条才轮得到">…</span>
          : <span className="w-[26px] text-center text-[10.5px] text-faint">{o.undone ? '已撤' : o.ok ? '' : '✕'}</span>}
    </li>
  )
}
