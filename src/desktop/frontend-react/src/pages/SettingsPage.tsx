import {useEffect, useState} from 'react'
import {AlertTriangle} from 'lucide-react'
import {app} from '../core/appState'
import {backend} from '../core/backend'
import {execute} from '../core/commands'
import {useStore} from '../core/store'
import {saveSettingsNow, settingsSaveState} from '../core/settings'
import {cn} from '../lib/cn'
import {Seg, SetCard, SetRow} from './SetCard'
import {DataCoverage} from './DataCoverage'
import {MarketApiKeysCard} from './MarketApiKeysCard'

// 设置页（规范 v3 §6）：左侧分组，右侧卡片表单。每项修改都是命令（settings.*），模型同样能调用。
// 四项设置存本机（core/settings.ts，wb-react.settings.v1）：防抖写档、坏档备份、写失败可重试；
// 不写 Go 的 SettingConfig（那份 stock.db 与复盘版共用）。

const GROUPS = [
  {id: 'set-look', label: '外观'},
  {id: 'set-data', label: '数据与刷新'},
  {id: 'set-market-api', label: '数据源 API'},
  {id: 'set-keys', label: '快捷键'},
  {id: 'set-about', label: '关于'},
]

const Kbd = ({k}: {k: string}) => <kbd className="kbd">{k}</kbd>

/** 版本号来自 Go 侧的 main.Version / VersionCommit（构建时按 VERSION 文件注入），
 *  界面上不再另写一份——只有那一份能改。 */
function VersionRow() {
  const [text, setText] = useState('')
  useEffect(() => {
    let alive = true
    const read = async () => {
      try {
        // 这条绑定不在旧类型声明里（core/backend.ts 的 WailsApp 由别的卡在改），按可选能力探测。
        // 键名是实测出来的：Wails 回的是小写 version/content，不是 Go 字段名。
        const host = window.go?.main?.App as unknown as {
          GetVersionInfo?: () => Promise<{version?: string; content?: string; Version?: string; Content?: string}>
        } | undefined
        const info = await host?.GetVersionInfo?.()
        const v = info?.version ?? info?.Version
        const c = info?.content ?? info?.Content
        if (alive && v) setText(String(c || v))
      } catch {
        // 没有 Go 绑定（普通浏览器里打开）就不显示版本，不编一个假的
      }
    }
    void read()
    return () => { alive = false }
  }, [])
  return <SetRow k="版本" sub="观澜"><span className="text-[12.5px] text-muted">{text || '—'}</span></SetRow>
}

export function SettingsPage() {
  const s = useStore(app, x => x)
  // 设置写不进去时，顶栏那条「重试保存」在设置页看不到（设置页没有顶栏），这里同样出一条
  const save = useStore(settingsSaveState, x => x)
  const [on, setOn] = useState(GROUPS[0].id)
  const jump = (id: string) => { setOn(id); document.getElementById(id)?.scrollIntoView({behavior: 'smooth', block: 'start'}) }

  return (
    <div className="h-full overflow-auto">
      <div className="grid grid-cols-[180px_minmax(0,720px)] gap-7 px-8 py-7">
        <nav className="sticky top-7 flex flex-col gap-0.5 self-start" aria-label="设置分组">
          {GROUPS.map(g => (
            <button key={g.id} type="button" onClick={() => jump(g.id)} className={cn('h-[30px] rounded-[7px] px-2.5 text-left text-[13px] text-muted hover:bg-hover hover:text-fg', on === g.id && 'bg-panel font-medium text-fg shadow-seg')}>{g.label}</button>
          ))}
        </nav>
        <div className="flex min-w-0 flex-col gap-[22px]">
          <h1 className="text-[18px] font-semibold">设置</h1>
          <p className="-mt-4 text-[13px] text-muted">设置保存在本机，重启后仍在；不写上游原版的设置库。</p>
          {save.status === 'error' && (
            <div className="flex items-center gap-2 rounded-ctl border border-field-line bg-warn-bg px-2.5 py-1.5 text-[12px] text-warn">
              <AlertTriangle size={13} />
              <span className="min-w-0 flex-1 truncate" title={save.error ?? '设置写入失败'}>{save.error ?? '设置写入失败'}</span>
              <button type="button" className="btn h-7 flex-none px-2 text-[11.5px]" onClick={() => { saveSettingsNow() }}>重试保存</button>
            </div>
          )}
          <SetCard id="set-look" title="外观">
            <SetRow k="主题" sub="跟随系统时按日夜切换">
              <Seg label="主题" value={s.theme} onChange={v => execute('settings.setTheme', {value: v})} options={[{v: 'light', label: '浅色'}, {v: 'dark', label: '深色'}, {v: 'system', label: '跟随系统'}]} />
            </SetRow>
            <SetRow k="涨跌颜色" sub="国内习惯为红涨绿跌">
              <Seg label="涨跌颜色" value={s.upDown} onChange={v => execute('settings.setUpDown', {value: v})} options={[{v: 'red-up', label: '红涨绿跌'}, {v: 'green-up', label: '绿涨红跌'}]} />
            </SetRow>
            <SetRow k="界面密度" sub="影响表格行高">
              <Seg label="界面密度" value={s.density} onChange={v => execute('settings.setDensity', {value: v})} options={[{v: 'compact', label: '紧凑'}, {v: 'standard', label: '标准'}]} />
            </SetRow>
          </SetCard>
          <SetCard id="set-data" title="数据与刷新" desc="行情走上游原后端接口。">
            <SetRow k="盘中刷新" sub="盘口与自选的取数间隔">
              <Seg label="盘中刷新" value={s.refreshMs} onChange={v => execute('settings.setRefresh', {value: v})} options={[{v: 3000, label: '3 秒'}, {v: 5000, label: '5 秒'}, {v: 10000, label: '10 秒'}]} />
            </SetRow>
            <SetRow k="数据来源" sub="是否接上 Wails 后端">
              <span className="text-[12.5px] text-muted">{backend().kind === 'wails' ? '上游后端（Wails）' : '浏览器 mock（确定性样例数据）'}</span>
            </SetRow>
            <SetRow k="数据目录" sub="布局、笔记与研判存在这里">
              <input className="field max-w-[320px] flex-1" value="未接入" disabled aria-label="数据目录" />
              <button type="button" className="btn" disabled>更改</button>
            </SetRow>
            <DataCoverage />
          </SetCard>
          <MarketApiKeysCard />
          <SetCard id="set-keys" title="快捷键">
            <SetRow k="AI 侧栏" sub="展开或收起"><Kbd k="Ctrl" /><Kbd k="J" /></SetRow>
            <SetRow k="命令面板" sub="搜索并执行命令"><Kbd k="Ctrl" /><Kbd k="K" /></SetRow>
            <SetRow k="切换布局" sub="盘中 / 复盘 / 短线"><Kbd k="Ctrl" /><Kbd k="1–9" /></SetRow>
          </SetCard>
          <SetCard id="set-about" title="关于">
            <VersionRow />
            <SetRow k="交易" sub="系统不下单"><span className="text-[12px] leading-relaxed text-faint">AI 只盯盘与提醒；命令表里没有下单命令，交易由你明确提出后单独进行。</span></SetRow>
          </SetCard>
        </div>
      </div>
    </div>
  )
}
