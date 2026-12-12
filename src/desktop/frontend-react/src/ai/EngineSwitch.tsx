import {useEffect, useState} from 'react'
import {Unplug} from 'lucide-react'
import {app} from '../core/appState'
import {execute} from '../core/commands'
import {useStore} from '../core/store'
import {showToast} from '../core/toast'
import {SelectMenu, type SelectOption} from '../ui/SelectMenu'
import {isAcpEngine, normalizeEngine, type AcpAgentOption} from './acpChat'
import {acpChat} from './chatClient'

// 对话引擎切换：默认列内置模型（Eino）+ ACP 智能体；acp 模式只列 ACP 智能体。
// 未安装的智能体置灰禁用并写明探测原因；切换 / 断开走命令（ai.setEngine / ai.acp.disconnect）。

async function run(id: string, params: Record<string, unknown> = {}) {
  const r = await execute(id, params, 'user')
  if (!r.ok) showToast(r.error, {tone: 'error'})
  return r
}

function agentOptionOf(a: AcpAgentOption, withPrefix: boolean): SelectOption<string> {
  const unavailable = a.available === false
  const baseLabel = withPrefix ? `ACP · ${a.Name}` : a.Name
  return {
    value: `acp:${a.ID}`,
    label: unavailable ? `${baseLabel}（未安装）` : baseLabel,
    disabled: unavailable,
    hint: unavailable ? (a.reason || '本机未检测到可执行文件') : (a.executablePath || a.Argv.join(' ')),
    badge: unavailable ? '未安装' : undefined,
  }
}

export function EngineSwitch({mode = 'all'}: {mode?: 'all' | 'acp'} = {}) {
  const engine = useStore(app, s => s.aiEngine)
  const streaming = useStore(app, s => s.messages.some(m => m.status === 'streaming'))
  const [agents, setAgents] = useState<AcpAgentOption[]>(acpChat.agents())
  useEffect(() => {
    let live = true
    void acpChat.loadAgents().then(list => { if (live) setAgents(list) }).catch(() => {})
    return () => { live = false }
  }, [])

  const value = normalizeEngine(engine)

  // 通用会话页（mode='acp'）若当前还在内置模型且未流式运行，自动切到首个已安装的 ACP 智能体。
  useEffect(() => {
    if (mode !== 'acp' || streaming || !agents.length) return
    const curAgent = isAcpEngine(value) ? agents.find(a => `acp:${a.ID}` === value) : null
    if (curAgent && curAgent.available !== false) return
    const firstReady = agents.find(a => a.available !== false)
    if (firstReady && `acp:${firstReady.ID}` !== value) {
      void execute('ai.setEngine', {engine: `acp:${firstReady.ID}`}, 'user')
    }
  }, [mode, streaming, agents, value])

  const options: SelectOption<string>[] = mode === 'acp'
    ? agents.map(a => agentOptionOf(a, false))
    : [{value: 'eino', label: '内置模型（Eino）'}, ...agents.map(a => agentOptionOf(a, true))]

  if (mode === 'all' && !options.some(o => o.value === value)) {
    options.push({value, label: `ACP · ${value.slice(4)}`})
  }
  const menuValue = mode === 'acp' ? (isAcpEngine(value) ? value : '') : value
  const unavailableCount = agents.filter(a => a.available === false).length
  const placeholder = agents.length === 0 ? '加载智能体…' : unavailableCount === agents.length ? '无可用智能体' : '选择智能体'

  return (
    <div className="flex min-w-0 items-center gap-1" data-ai-engine={value} data-engine-mode={mode}>
      <SelectMenu
        ariaLabel={mode === 'acp' ? 'ACP 智能体' : '对话引擎'}
        value={menuValue}
        placeholder={placeholder}
        options={options}
        menuMinWidth={240}
        onChange={next => void run('ai.setEngine', {engine: next})}
        className="min-w-0"
      />
      {isAcpEngine(value) && (
        <button
          type="button"
          className="ib shrink-0"
          aria-label="断开 ACP 会话"
          title="断开当前 ACP 会话（关闭外部 Agent 子进程）"
          onClick={async () => {
            const r = await run('ai.acp.disconnect')
            if (r.ok) {
              const closed = (r.result as {closed?: string | null} | undefined)?.closed
              showToast(closed ? '已断开 ACP 会话' : '当前没有运行中的 ACP 会话')
            }
          }}
        >
          <Unplug size={14} />
        </button>
      )}
    </div>
  )
}
