import {useEffect, useMemo, useRef, useState, type ReactNode} from 'react'
import {
  Bookmark, ChartCandlestick, ChevronRight, Copy, Download, ExternalLink,
  FolderPlus, Layers, Link2, Sparkles, Star, Trash2,
} from 'lucide-react'
import {sendToComposer} from '../../core/composerDraft'
import type {Group} from '../../core/backend'
import {execute, undo} from '../../core/commands'
import {showToast} from '../../core/toast'
import {useWatchlist} from './projection'
import {superchartTarget} from '../../superchart/target'
import {cn} from '../../lib/cn'
import {normalizeCode} from '../../lib/format'
import {BulkWatchlistPicker} from './BulkWatchlistPicker'
import {FloatingSurface} from '../../ui/FloatingSurface'

// 统一个股行/图右键菜单（全工作台 15 个含个股面板共用）：
//   支持自包含读取自选/分组状态（调用方只需传 x, y, stock, onClose），
//   也支持外部传入 groups/isFollowed/多选批量/导出/标记等增强回调。

export interface StockContextTarget {
  code: string
  name: string
  price?: number | null
}

export interface StockContextMenuProps {
  x: number
  y: number
  stock: StockContextTarget
  groups?: Group[]
  isFollowed?: boolean
  activeGroupId?: number
  selectedCount?: number
  isMarked?: boolean
  onLinkCanvas?: () => void
  onOpenContext?: () => void
  onBulkAddSelected?: () => void
  onOpenNewGroupPicker?: () => void
  onToggleMark?: () => void
  onExportRow?: () => void
  onExportTable?: () => void
  exportTableLabel?: string
  superchartStudies?: string[]
  superchartTriggerDate?: string
  onRemoveFromGroup?: () => void
  onRemoveWatchlist?: () => void
  onClose: () => void
}

export function StockContextMenu({
  x,
  y,
  stock,
  groups: groupsProp,
  isFollowed: isFollowedProp,
  activeGroupId,
  selectedCount = 0,
  isMarked = false,
  onLinkCanvas,
  onOpenContext,
  onBulkAddSelected,
  onOpenNewGroupPicker,
  onToggleMark,
  onExportRow,
  onExportTable,
  exportTableLabel = '复制表格 (TSV)',
  superchartStudies,
  superchartTriggerDate,
  onRemoveFromGroup,
  onRemoveWatchlist,
  onClose,
}: StockContextMenuProps) {
  const [groupSubOpen, setGroupSubOpen] = useState(false)
  const [builtinPickerOpen, setBuiltinPickerOpen] = useState(false)
  const menuRef = useRef<HTMLDivElement>(null)
  const groupTriggerRef = useRef<HTMLButtonElement>(null)
  const subMenuRef = useRef<HTMLDivElement>(null)
  const groupSubTimer = useRef<number | null>(null)
  const norm = normalizeCode(stock.code)
  const code6 = norm.replace(/^(sh|sz|bj)/i, '')

  const wlFeed = useWatchlist()
  const groups = useMemo(() => {
    if (groupsProp) return groupsProp
    return [...(wlFeed.data?.groups ?? [])].sort((a, b) => (a.sort ?? a.ID) - (b.sort ?? b.ID))
  }, [groupsProp, wlFeed.data])
  const isFollowed = useMemo(() => {
    if (isFollowedProp !== undefined) return isFollowedProp
    return (wlFeed.data?.rows ?? []).some(r => normalizeCode(r.code).toLowerCase() === norm.toLowerCase())
  }, [isFollowedProp, wlFeed.data, norm])

  function cancelGroupSubClose() {
    if (groupSubTimer.current != null) window.clearTimeout(groupSubTimer.current)
    groupSubTimer.current = null
  }

  function scheduleGroupSubClose() {
    cancelGroupSubClose()
    groupSubTimer.current = window.setTimeout(() => {
      const triggerHovered = groupTriggerRef.current?.parentElement?.matches(':hover') ?? false
      const subHovered = subMenuRef.current?.matches(':hover') ?? false
      if (!triggerHovered && !subHovered) setGroupSubOpen(false)
    }, 120)
  }

  useEffect(() => () => {
    if (groupSubTimer.current != null) window.clearTimeout(groupSubTimer.current)
  }, [])

  function copyText(text: string, okMsg: string) {
    onClose()
    if (!navigator.clipboard) { showToast('复制失败', {tone: 'error'}); return }
    void navigator.clipboard.writeText(text)
      .then(() => showToast(okMsg))
      .catch(() => showToast('复制失败', {tone: 'error'}))
  }

  async function addWatchlist(groupId?: number, groupName?: string) {
    onClose()
    const r = await execute<{added: boolean; message: string}>(
      'watchlist.add',
      groupId ? {code: norm, groupId} : {code: norm},
      'user',
    )
    if (!r.ok) { showToast(r.error, {tone: 'error'}); return }
    showToast(
      groupName ? `已将「${stock.name}」加入「${groupName}」` : r.result.added ? `已将「${stock.name}」加入自选` : `「${stock.name}」已在自选中`,
      r.result.added
        ? {
            action: {
              label: '撤销',
              run: () => {
                void undo(r.seq).then(u => {
                  if (!u.ok) showToast(u.error, {tone: 'error'})
                })
              },
            },
          }
        : undefined,
    )
  }

  async function removeWatchlistDefault() {
    onClose()
    if (onRemoveWatchlist) {
      onRemoveWatchlist()
      return
    }
    const r = await execute('watchlist.remove', {code: norm, name: stock.name}, 'user')
    if (!r.ok) { showToast(r.error, {tone: 'error'}); return }
    showToast(`已将「${stock.name}」移出自选`, {
      action: {
        label: '撤销',
        run: () => {
          void undo(r.seq).then(u => {
            if (!u.ok) showToast(u.error, {tone: 'error'})
          })
        },
      },
    })
  }

  function openSuperchart() {
    onClose()
    superchartTarget.set({
      code: norm,
      name: stock.name,
      ...(superchartStudies && superchartStudies.length > 0 ? {studies: superchartStudies} : {}),
      ...(superchartTriggerDate ? {triggerDate: superchartTriggerDate} : {}),
    })
    void execute('link.setSymbol', {link: '1', code: norm, name: stock.name})
    void execute('nav.go', {page: 'review'})
  }

  function askAI() {
    onClose()
    void execute('ai.toggleSidebar', {open: true})
    void execute('ai.setTab', {tab: 'chat'})
    sendToComposer(`帮我分析 ${stock.name}（${code6}）的量价走势、资金与关键位置：`)
  }

  return (
    <>
      <FloatingSurface
        open={!builtinPickerOpen}
        onClose={onClose}
        anchorPoint={{x, y}}
        offsetPx={2}
        surfaceRef={menuRef}
        ignoreRefs={[subMenuRef]}
        role="menu"
        ariaLabel={`${stock.name} 右键操作`}
        className="w-[212px] overflow-y-auto rounded-ctl border border-line bg-float p-1 text-[12px] shadow-float anim-float"
      >
        <div className="flex items-baseline justify-between gap-2 px-2 pb-1 pt-0.5">
          <span className="truncate font-medium text-fg">{stock.name}</span>
          <span className="num flex-none text-[10.5px] text-faint">{norm}</span>
        </div>

        {/* 看图与研判 */}
        <Item icon={<ChartCandlestick size={13} />} onClick={openSuperchart}>打开超级图表</Item>
        {onLinkCanvas && (
          <Item icon={<Link2 size={13} />} onClick={() => { onClose(); onLinkCanvas() }}>联动到同组图表</Item>
        )}
        <Item
          icon={<ExternalLink size={13} />}
          onClick={() => {
            onClose()
            if (onOpenContext) {
              onOpenContext()
            } else {
              void execute('stock.openContext', {code: norm, name: stock.name})
            }
          }}
        >
          打开个股上下文
        </Item>
        <Item icon={<Sparkles size={13} className="text-accent" />} onClick={askAI}>向观澜 AI 提问</Item>

        <Sep />

        {/* 自选与固定分组 */}
        {!isFollowed && (
          <Item icon={<Star size={13} className="text-accent" />} onClick={() => void addWatchlist()}>
            加入自选
          </Item>
        )}
        <div
          className="relative"
          onMouseEnter={() => {
            cancelGroupSubClose()
            setGroupSubOpen(true)
          }}
          onMouseLeave={scheduleGroupSubClose}
        >
          <button
            ref={groupTriggerRef}
            type="button"
            role="menuitem"
            aria-haspopup="menu"
            aria-expanded={groupSubOpen}
            onClick={() => setGroupSubOpen(v => !v)}
            className="flex h-7 w-full items-center gap-2 rounded-[6px] px-2 text-left text-fg hover:bg-hover"
          >
            <FolderPlus size={13} className="flex-none text-faint" />
            <span className="min-w-0 flex-1 truncate">加入固定分组</span>
            <ChevronRight size={12} className="flex-none text-faint" />
          </button>
          {groupSubOpen && (
            <FloatingSurface
              open
              onClose={() => setGroupSubOpen(false)}
              anchorRef={groupTriggerRef}
              placement="right-start"
              offsetPx={2}
              maxHeight={260}
              surfaceRef={subMenuRef}
              restoreFocus={false}
              role="menu"
              ariaLabel="加入固定分组"
              onPointerEnter={cancelGroupSubClose}
              onPointerLeave={scheduleGroupSubClose}
              className="w-[176px] overflow-auto rounded-ctl border border-line bg-float p-1 text-[12px] shadow-float"
            >
              {groups.length === 0 && (
                <div className="px-2 py-1 text-[11px] text-faint">暂无固定分组</div>
              )}
              {groups.map(g => (
                <Item key={g.ID} onClick={() => void addWatchlist(g.ID, g.name)}>
                  {g.name}
                </Item>
              ))}
              <Sep />
              <Item
                icon={<FolderPlus size={12} />}
                onClick={() => {
                  if (onOpenNewGroupPicker) {
                    onClose()
                    onOpenNewGroupPicker()
                  } else {
                    setGroupSubOpen(false)
                    setBuiltinPickerOpen(true)
                  }
                }}
              >
                新建分组并加入…
              </Item>
            </FloatingSurface>
          )}
        </div>

        {selectedCount > 1 && onBulkAddSelected && (
          <Item icon={<Layers size={13} className="text-accent" />} onClick={() => { onClose(); onBulkAddSelected() }}>
            已选 {selectedCount} 只批量加分组…
          </Item>
        )}

        {activeGroupId && activeGroupId > 0 && onRemoveFromGroup && (
          <Item onClick={() => { onClose(); onRemoveFromGroup() }}>从当前分组移出</Item>
        )}

        {/* 标记与导出 */}
        <Sep />
        {onToggleMark && (
          <Item icon={<Bookmark size={13} className={isMarked ? 'text-accent' : undefined} />} onClick={() => { onClose(); onToggleMark() }}>
            {isMarked ? '取消标记股票' : '标记重点股票'}
          </Item>
        )}
        <Item icon={<Copy size={13} />} onClick={() => copyText(code6, `已复制代码 ${code6}`)}>复制代码（{code6}）</Item>
        <Item icon={<Copy size={13} />} onClick={() => copyText(`${stock.name} ${code6}`, '已复制名称与代码')}>复制名称与代码</Item>
        {onExportRow && (
          <Item icon={<Download size={13} />} onClick={() => { onClose(); onExportRow() }}>导出当前行 (TSV)</Item>
        )}
        {onExportTable && (
          <Item icon={<Download size={13} />} onClick={() => { onClose(); onExportTable() }}>{exportTableLabel}</Item>
        )}

        {isFollowed && (
          <>
            <Sep />
            <Item icon={<Trash2 size={13} />} danger onClick={() => void removeWatchlistDefault()}>
              移出自选
            </Item>
          </>
        )}
      </FloatingSurface>
      {builtinPickerOpen && (
        <BulkWatchlistPicker
          open={builtinPickerOpen}
          items={[{code: norm, name: stock.name, price: stock.price ?? undefined}]}
          title={`「${stock.name}」加入新分组`}
          onClose={() => {
            setBuiltinPickerOpen(false)
            onClose()
          }}
        />
      )}
    </>
  )
}

export interface DynamicBoardContextMenuProps {
  x: number
  y: number
  boardName: string
  onEdit: () => void
  onSolidify: () => void
  onRefresh?: () => void
  onDelete: () => void
  onClose: () => void
}

/** 左侧「动态板块」条目右键菜单（自选栏与选股页左侧栏统一）。 */
export function DynamicBoardContextMenu({
  x,
  y,
  boardName,
  onEdit,
  onSolidify,
  onRefresh,
  onDelete,
  onClose,
}: DynamicBoardContextMenuProps) {
  return (
    <FloatingSurface
      open
      onClose={onClose}
      anchorPoint={{x, y}}
      offsetPx={2}
      role="menu"
      ariaLabel={`动态板块「${boardName}」的操作`}
      className="w-[188px] rounded-ctl border border-line bg-float p-1 text-[12px] shadow-float anim-float"
    >
        <div className="truncate px-2 pb-1 pt-0.5 text-[11px] text-faint">{boardName}</div>
        <Item onClick={() => { onClose(); onEdit() }}>在选股器中编辑条件</Item>
        <Item onClick={() => { onClose(); onSolidify() }}>固化为固定分组…</Item>
        {onRefresh && <Item onClick={() => { onClose(); onRefresh() }}>刷新实时数据</Item>}
        <Sep />
        <Item danger onClick={() => { onClose(); onDelete() }}>删除动态板块</Item>
    </FloatingSurface>
  )
}

function Item({children, icon, onClick, danger}: {
  children: ReactNode
  icon?: ReactNode
  onClick: () => void
  danger?: boolean
}) {
  return (
    <button
      type="button"
      role="menuitem"
      onClick={onClick}
      className={cn(
        'flex h-7 w-full items-center gap-2 rounded-[6px] px-2 text-left transition-colors hover:bg-hover',
        danger ? 'text-[var(--red)]' : 'text-fg',
      )}
    >
      {icon && <span className="flex-none text-faint">{icon}</span>}
      <span className="min-w-0 flex-1 truncate">{children}</span>
    </button>
  )
}

function Sep() {
  return <div className="my-1 h-px bg-inner" />
}
