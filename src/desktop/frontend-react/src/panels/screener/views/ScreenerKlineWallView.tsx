import {useEffect, useMemo, useRef, useState} from 'react'
import {useVirtualizer} from '@tanstack/react-virtual'
import {backend, type KLineBar} from '../../../core/backend'
import type {DynamicBoardMemberWire, ScreenerRowWire} from '../../../core/screenerWire'
import {MiniKlineWall, type MiniCandlePoint, type MiniKlineCardItem} from '../../../views/MiniKlineWall'
import {normalizeCode} from '../../../lib/format'

export interface ScreenerKlineWallViewProps {
  rows: ScreenerRowWire[]
  activeCode: string
  boardMembers?: Record<string, DynamicBoardMemberWire>
  targetDate?: string
  refreshKey?: string
  onPickRow: (row: ScreenerRowWire, focusDay?: string | null) => void
}

function toMiniPoints(raw: KLineBar[] | null | undefined): MiniCandlePoint[] {
  if (!raw?.length) return []
  const out: MiniCandlePoint[] = []
  for (const b of raw) {
    const o = Number(b.open)
    const h = Number(b.high)
    const l = Number(b.low)
    const c = Number(b.close)
    const v = Number(b.volume)
    const pc = Number(b.preClose)
    if (!Number.isFinite(o) || !Number.isFinite(h) || !Number.isFinite(l) || !Number.isFinite(c)) continue
    out.push({
      day: b.day,
      open: o,
      high: h,
      low: l,
      close: c,
      volume: Number.isFinite(v) ? v : 0,
      preClose: Number.isFinite(pc) ? pc : undefined,
    })
  }
  return out
}

function sameSeriesPoints(a: MiniCandlePoint[] | undefined, b: MiniCandlePoint[]): boolean {
  if (!a || a.length !== b.length) return false
  if (a.length === 0) return true
  const lastA = a[a.length - 1]
  const lastB = b[b.length - 1]
  return lastA.day === lastB.day && lastA.close === lastB.close && lastA.volume === lastB.volume
}

/** 视图 2：Finviz Charts 风格 9–12 宫格迷你 K 线墙（纯 SVG + 视口虚拟化 + 按需有限并发日K拉取）。 */
export function ScreenerKlineWallView({
  rows,
  activeCode,
  boardMembers,
  targetDate,
  refreshKey = '',
  onPickRow,
}: ScreenerKlineWallViewProps) {
  const scrollRef = useRef<HTMLDivElement>(null)
  const [colsPerRow, setColsPerRow] = useState(4)
  const [barsByCode, setBarsByCode] = useState<Record<string, MiniCandlePoint[]>>({})
  const [loadingCodes, setLoadingCodes] = useState<Set<string>>(() => new Set())
  const inflightRef = useRef<Set<string>>(new Set())
  const loadedRef = useRef<Set<string>>(new Set())
  const genRef = useRef(0)

  useEffect(() => {
    const el = scrollRef.current
    if (!el || typeof ResizeObserver === 'undefined') return
    const updateCols = (w: number) => {
      // 按容器可用宽度连续计算列数（单卡目标宽度约 245px），宽屏不封顶在 4 列，避免右侧留空
      const innerW = Math.max(0, w - 24)
      const next = Math.max(1, Math.floor((innerW + 10) / 255))
      setColsPerRow(next)
    }
    updateCols(el.clientWidth)
    const ro = new ResizeObserver(entries => {
      if (entries[0]) updateCols(entries[0].contentRect.width)
    })
    ro.observe(el)
    return () => ro.disconnect()
  }, [])

  const rowChunks = useMemo(() => {
    const chunks: ScreenerRowWire[][] = []
    for (let i = 0; i < rows.length; i += colsPerRow) {
      chunks.push(rows.slice(i, i + colsPerRow))
    }
    return chunks
  }, [rows, colsPerRow])

  const virtualizer = useVirtualizer({
    count: rowChunks.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => 196,
    overscan: 2,
    useFlushSync: false,
  })

  const virtualRows = virtualizer.getVirtualItems()
  const visibleSlice = useMemo(() => {
    const out: ScreenerRowWire[] = []
    for (const vr of virtualRows) {
      const chunk = rowChunks[vr.index]
      if (chunk) out.push(...chunk)
    }
    return out
  }, [virtualRows, rowChunks])

  const visibleCodesKey = visibleSlice.map(r => r.code).join(',')
  const visibleSliceRef = useRef<ScreenerRowWire[]>(visibleSlice)
  visibleSliceRef.current = visibleSlice
  const mountedRef = useRef(true)

  useEffect(() => {
    mountedRef.current = true
    return () => {
      mountedRef.current = false
    }
  }, [])

  // 结果日期或刷新版本变化时递增代际号，旧在途回包自动作废且不阻塞新一轮拉取
  useEffect(() => {
    genRef.current += 1
    loadedRef.current.clear()
    inflightRef.current.clear()
  }, [refreshKey])

  // 仅对当前视口 + overscan 的标的按需拉取日 K（按代际隔离在途请求，只记录非空有效结果）
  useEffect(() => {
    const gen = genRef.current
    const keyOf = (code: string) => `${gen}|${code}`
    const pending = visibleSliceRef.current.filter(
      r => !loadedRef.current.has(keyOf(r.code)) && !inflightRef.current.has(keyOf(r.code)),
    )
    if (!pending.length) return
    const be = backend()
    const queue = [...pending]

    for (const r of queue) inflightRef.current.add(keyOf(r.code))
    setLoadingCodes(prev => {
      const next = new Set(prev)
      for (const r of queue) next.add(r.code)
      return next
    })

    const worker = async () => {
      while (queue.length > 0 && mountedRef.current && genRef.current === gen) {
        const item = queue.shift()
        if (!item) break
        const k = keyOf(item.code)
        try {
          const res = await be.GetStockKLineWithFallback(item.code, item.name, '101', 48, '1')
          if (genRef.current !== gen) continue
          const pts = toMiniPoints(res?.data)
          if (pts.length > 0) {
            loadedRef.current.add(k)
            if (mountedRef.current) {
              setBarsByCode(prev => {
                if (sameSeriesPoints(prev[item.code], pts)) return prev
                return {...prev, [item.code]: pts}
              })
            }
          }
        } catch {
          // 瞬时失败不写进 loadedRef，滚出滚回或刷新可自动重试
        } finally {
          inflightRef.current.delete(k)
          if (mountedRef.current && genRef.current === gen) {
            setLoadingCodes(prev => {
              if (!prev.has(item.code)) return prev
              const next = new Set(prev)
              next.delete(item.code)
              return next
            })
          }
        }
      }
      while (queue.length > 0) {
        const rest = queue.shift()
        if (rest) inflightRef.current.delete(keyOf(rest.code))
      }
    }

    const workers = Array.from({length: Math.min(4, queue.length)}, () => worker())
    void Promise.all(workers)
  }, [visibleCodesKey, refreshKey])

  const rowMap = useMemo(() => new Map(rows.map(r => [r.code, r])), [rows])

  if (rows.length === 0) {
    return (
      <div className="flex h-48 items-center justify-center text-[12.5px] text-faint">
        当前无命中标的，放宽筛选条件后即可展开迷你 K 线墙扫图。
      </div>
    )
  }

  return (
    <div ref={scrollRef} className="min-h-0 flex-1 overflow-auto p-3">
      <div className="mb-2 flex items-center justify-between gap-2 text-[11px] text-faint">
        <span className="min-w-0 truncate">每屏展示 {colsPerRow * 3} 张迷你日K（红/绿柱 + 均线 MA5/MA20 + 关键K标点），单击联动主图</span>
        <span className="num shrink-0 whitespace-nowrap">共 {rows.length} 只标的</span>
      </div>
      <div
        className="relative w-full"
        style={{height: `${virtualizer.getTotalSize()}px`}}
      >
        {virtualRows.map(vr => {
          const chunk = rowChunks[vr.index] ?? []
          const items: MiniKlineCardItem[] = chunk.map(r => {
            const norm = normalizeCode(r.code)
            const member = boardMembers?.[r.code] ?? boardMembers?.[norm]
            const isNew = Boolean(member && (!targetDate || member.enterDate === targetDate))
            const badge = r.in_zt
              ? (r.board_count && r.board_count > 1 ? `${r.board_count}板` : '涨停')
              : isNew
                ? '新入池'
                : undefined
            const keyBarDates = r.hit_evidence?.flatMap(e => e.keyBars ?? []) ?? []
            return {
              code: r.code,
              name: r.name,
              price: r.price,
              changePct: r.change_pct,
              turnover: r.turnover,
              board: r.board,
              industry: r.industry,
              limitUp: Boolean(r.in_zt),
              badge,
              reasons: r.hit_reasons,
              keyBarDates,
              bars: barsByCode[r.code],
              loading: loadingCodes.has(r.code) && !barsByCode[r.code],
            }
          })
          return (
            <div
              key={vr.key}
              className="absolute left-0 top-0 w-full pb-2.5"
              style={{transform: `translateY(${vr.start}px)`}}
            >
              <MiniKlineWall
                items={items}
                activeCode={activeCode}
                columns={colsPerRow}
                onPick={card => {
                  const row = rowMap.get(card.code)
                  if (row) onPickRow(row)
                }}
                onDoubleClick={card => {
                  const row = rowMap.get(card.code)
                  if (row) onPickRow(row)
                }}
              />
            </div>
          )
        })}
      </div>
    </div>
  )
}
