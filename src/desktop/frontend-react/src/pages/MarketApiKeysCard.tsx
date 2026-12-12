import {useEffect, useState} from 'react'
import {AlertCircle, Check, CheckCircle2, Eye, EyeOff, Loader2, Trash2} from 'lucide-react'
import {backend, type MarketProviderKeyStatus} from '../core/backend'
import {SetCard, SetRow} from './SetCard'

interface ProviderMeta {
  provider: 'fuyao' | 'tickflow'
  title: string
  sub: string
  hint: string
  placeholder: string
}

const PROVIDERS: readonly ProviderMeta[] = [
  {
    provider: 'fuyao',
    title: '扶摇（同花顺）',
    sub: 'A 股交易日历与日/周/月线',
    hint: '可直接使用你在 TSP 中配置的扶摇 API Key；留空时自动使用免费公共源。',
    placeholder: '粘贴扶摇 API Key（保存前自动连通验证）',
  },
  {
    provider: 'tickflow',
    title: 'TickFlow',
    sub: '日/周/月线与盘后换手',
    hint: '未填时自动走 TickFlow 免费历史端；填入付费 Key 后可提升频控并支持盘后换手查询。',
    placeholder: '粘贴 TickFlow API Key（保存前自动连通验证）',
  },
]

interface Feedback {
  kind: 'ok' | 'err'
  text: string
}

function ProviderKeyRow({
  meta,
  status,
  loading,
  supported,
  onUpdated,
}: {
  meta: ProviderMeta
  status: MarketProviderKeyStatus | undefined
  loading: boolean
  supported: boolean
  onUpdated: (next: MarketProviderKeyStatus) => void
}) {
  const [input, setInput] = useState('')
  const [show, setShow] = useState(false)
  const [saving, setSaving] = useState(false)
  const [clearing, setClearing] = useState(false)
  const [confirmClear, setConfirmClear] = useState(false)
  const [feedback, setFeedback] = useState<Feedback | null>(null)

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault()
    const trimmed = input.trim()
    const b = backend()
    if (!trimmed || !b.SaveMarketProviderKey) return
    setSaving(true)
    setFeedback(null)
    setConfirmClear(false)
    try {
      const res = await b.SaveMarketProviderKey(meta.provider, trimmed)
      if (res.status?.provider) onUpdated(res.status)
      if (res.ok) {
        setInput('')
        setShow(false)
        setFeedback({kind: 'ok', text: res.message || '验证通过并已保存'})
      } else {
        setFeedback({kind: 'err', text: res.message || 'Key 验证失败，未保存'})
      }
    } catch (err) {
      setFeedback({kind: 'err', text: `保存失败：${err instanceof Error ? err.message : String(err)}`})
    } finally {
      setSaving(false)
    }
  }

  const handleClear = async () => {
    const b = backend()
    if (!b.ClearMarketProviderKey) return
    setClearing(true)
    setFeedback(null)
    try {
      const res = await b.ClearMarketProviderKey(meta.provider)
      if (res.status?.provider) onUpdated(res.status)
      setConfirmClear(false)
      setFeedback({kind: res.ok ? 'ok' : 'err', text: res.message || (res.ok ? '已清除' : '清除失败')})
    } catch (err) {
      setFeedback({kind: 'err', text: `清除失败：${err instanceof Error ? err.message : String(err)}`})
    } finally {
      setClearing(false)
    }
  }

  const busy = saving || clearing
  const configured = status?.configured ?? false
  const sourceLabel =
    status?.source === 'local'
      ? '已配置（本地保存）'
      : status?.source === 'env'
        ? `已配置（环境变量 ${status.envVar}）`
        : '未配置 · 当前走免费公共源'

  return (
    <SetRow k={meta.title} sub={meta.sub}>
      <div className="flex min-w-0 flex-1 flex-col gap-2">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex min-w-0 items-center gap-1.5 text-[12px]">
            {loading ? (
              <span className="text-faint">正在读取配置状态…</span>
            ) : configured ? (
              <>
                <CheckCircle2 size={13} className="shrink-0 text-live" />
                <span className="font-medium text-fg">{sourceLabel}</span>
                {status?.masked && (
                  <span className="rounded bg-kbd px-1.5 py-px font-mono text-[11px] text-muted">{status.masked}</span>
                )}
              </>
            ) : (
              <span className="text-muted">{sourceLabel}</span>
            )}
          </div>
          {!loading && status?.hasLocal && (
            confirmClear ? (
              <div className="flex items-center gap-1.5">
                <button type="button" className="btn h-6 px-2 text-[11px]" disabled={busy} onClick={() => setConfirmClear(false)}>取消</button>
                <button
                  type="button"
                  className="btn h-6 border-warn/40 bg-warn-bg px-2 text-[11px] text-warn"
                  disabled={busy}
                  onClick={() => { void handleClear() }}
                >
                  {clearing ? '清除中…' : '确认清除'}
                </button>
              </div>
            ) : (
              <button
                type="button"
                className="btn inline-flex h-6 items-center gap-1 px-2 text-[11px] text-muted hover:text-fg"
                disabled={busy}
                onClick={() => setConfirmClear(true)}
              >
                <Trash2 size={11} />
                清除本地 Key
              </button>
            )
          )}
        </div>

        <form onSubmit={e => { void handleSave(e) }} className="flex items-center gap-2">
          <div className="relative min-w-0 flex-1">
            <input
              type={show ? 'text' : 'password'}
              className="field w-full pr-8 font-mono text-[12px]"
              placeholder={configured ? '粘贴新 Key 替换当前配置' : meta.placeholder}
              value={input}
              onChange={e => {
                setInput(e.target.value)
                if (feedback) setFeedback(null)
              }}
              autoComplete="off"
              spellCheck={false}
              disabled={busy || !supported}
              aria-label={`${meta.title} API Key`}
            />
            <button
              type="button"
              className="ib absolute top-1/2 right-0.5 -translate-y-1/2"
              tabIndex={-1}
              aria-label={show ? '隐藏 Key' : '显示 Key'}
              onClick={() => setShow(v => !v)}
            >
              {show ? <EyeOff size={13} /> : <Eye size={13} />}
            </button>
          </div>
          <button
            type="submit"
            className="btn btn-pri inline-flex items-center gap-1.5"
            disabled={busy || !supported || !input.trim()}
          >
            {saving ? <Loader2 size={13} className="animate-spin" /> : feedback?.kind === 'ok' ? <Check size={13} /> : null}
            {saving ? '验证中…' : '保存并检测'}
          </button>
        </form>

        <p className="text-[11.5px] leading-relaxed text-faint">{meta.hint}</p>

        {saving && (
          <div className="flex items-center gap-1.5 text-[11.5px] text-muted">
            <Loader2 size={12} className="shrink-0 animate-spin" />
            <span>正在向 {meta.title} 核验 Key 有效性，验证通过后才会写入本地…</span>
          </div>
        )}
        {feedback && !saving && (
          <div
            className={
              feedback.kind === 'ok'
                ? 'flex items-center gap-1.5 text-[11.5px] text-live'
                : 'flex items-start gap-1.5 rounded-ctl border border-field-line bg-warn-bg px-2.5 py-1.5 text-[11.5px] text-warn'
            }
          >
            {feedback.kind === 'ok' ? <CheckCircle2 size={13} className="mt-px shrink-0" /> : <AlertCircle size={13} className="mt-px shrink-0" />}
            <span className="min-w-0 break-words">{feedback.text}</span>
          </div>
        )}
      </div>
    </SetRow>
  )
}

export function MarketApiKeysCard() {
  const [items, setItems] = useState<Record<string, MarketProviderKeyStatus>>({})
  const [loading, setLoading] = useState(true)
  const [supported, setSupported] = useState(true)

  useEffect(() => {
    let alive = true
    const load = async () => {
      const b = backend()
      if (!b.GetMarketProviderKeys) {
        if (alive) {
          setSupported(false)
          setLoading(false)
        }
        return
      }
      try {
        const list = await b.GetMarketProviderKeys()
        if (!alive) return
        const next: Record<string, MarketProviderKeyStatus> = {}
        for (const item of list ?? []) next[item.provider] = item
        setItems(next)
      } catch {
        if (alive) setSupported(false)
      } finally {
        if (alive) setLoading(false)
      }
    }
    void load()
    return () => { alive = false }
  }, [])

  const updateItem = (next: MarketProviderKeyStatus) => {
    setItems(prev => ({...prev, [next.provider]: next}))
  }

  return (
    <SetCard
      id="set-market-api"
      title="数据源 API"
      desc="仅保存在本机数据目录（market-api-keys.json），不上传第三方；先连通校验再保存，优先级高于系统环境变量。"
    >
      {PROVIDERS.map(meta => (
        <ProviderKeyRow
          key={meta.provider}
          meta={meta}
          status={items[meta.provider]}
          loading={loading}
          supported={supported}
          onUpdated={updateItem}
        />
      ))}
    </SetCard>
  )
}
