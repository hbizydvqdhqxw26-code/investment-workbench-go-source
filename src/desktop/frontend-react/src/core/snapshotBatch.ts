// 批量读取容器快照（契约 T06 第 4 条）：一次拿全，首包没回来的格单独标出来。
// 纯函数、无依赖（只 import 类型），便于 node --experimental-strip-types 直接单测。
//
// 「首包未到」怎么判（自定，依据是各组件 snapshot 的写法）：手里没有数据（data 为空）、
// 没有报错（errors 为空）、状态是 unavailable，而且**已经解析出了具体入参**（params 有键）——
// 说明它知道自己要取什么、只是还没回来。空白容器（params 为空）与「解析不出标的」这类结构性
// 说明不算取数中，保持组件自己的说明（未知与真实空不能互换）。
// 取数中的格：status 仍是 unavailable，note 写「取数中」；组件原本的说明留在 packet.note 里，不丢。

import type {Packet, PacketStatus} from './panels'

export interface SnapshotPanelInput {
  id: string
  type: string | null
  packet: Packet
}

export interface SnapshotPanelView {
  id: string
  type: string | null
  status: PacketStatus
  note: string | null
  /** 首包还没回来（这一轮等过 waitMs 也还是它） */
  pending: boolean
  packet: Packet
}

export function firstPacketPending(packet: Packet): boolean {
  if (packet.data != null) return false
  if (packet.status !== 'unavailable') return false
  if (Object.keys(packet.errors ?? {}).length) return false
  return Object.keys(packet.params ?? {}).length > 0
}

/** 一次读回的结果：每格一项 + 还在取数的 id 清单（调用方据此报「还没回来」）。 */
export function markSnapshotBatch(
  inputs: readonly SnapshotPanelInput[],
  opts: {waitedMs?: number} = {},
): {panels: SnapshotPanelView[]; pending: string[]} {
  const waitedMs = opts.waitedMs ?? 0
  const panels = inputs.map(p => {
    const pending = firstPacketPending(p.packet)
    return {
      id: p.id,
      type: p.type,
      status: pending ? ('unavailable' as PacketStatus) : p.packet.status,
      note: pending ? (waitedMs > 0 ? `取数中（等 ${waitedMs}ms 仍未回来）` : '取数中') : p.packet.note,
      pending,
      packet: p.packet,
    }
  })
  return {panels, pending: panels.filter(p => p.pending).map(p => p.id)}
}
