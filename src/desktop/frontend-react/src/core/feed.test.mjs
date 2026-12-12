import assert from 'node:assert/strict'
import {packetStatus} from './feed.ts'

// 运行：node --experimental-strip-types src/core/feed.test.mjs
// C06 五态的唯一出口（卡 WB-FE-G3-ZERO-C11 校准第 4 条）：面板不自判状态，只把「目标集合是否为空」这一个事实传进来。
// 这里钉住三件事：空只在 ok 上成立；partial/stale 不被空吞掉；empty 与 data 必须相称（空包不能 data=null）。

let n = 0
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }

// 1. 有数就是 ok；上游成功但目标集合为空才是 empty
eq(packetStatus('ok', true), 'ok', 'ok + 有数 → ok')
eq(packetStatus('ok', true, false), 'ok', 'empty 默认 false')
eq(packetStatus('ok', true, true), 'empty', 'ok + 目标集合空 → empty')

// 2. 空不能替失败背书：partial 是「有一路没到」，不是干净的空；旧数据即使为空也仍是 stale
eq(packetStatus('partial', true, true), 'partial', 'partial + 空 → partial，不降成 empty')
eq(packetStatus('partial', true, false), 'partial', 'partial → partial')
eq(packetStatus('error', true, true), 'stale', '失败但有上一份 → stale，哪怕那份为空')
eq(packetStatus('error', true, false), 'stale', '失败但有上一份 → stale')

// 3. 什么都没有是 unavailable，而不是 empty（未知与真实空不可互换）
eq(packetStatus('error', false, true), 'unavailable', '失败且没数据 → unavailable')
eq(packetStatus('error', false), 'unavailable', '失败且没数据 → unavailable')
eq(packetStatus('loading', false), 'unavailable', '还没取到 → unavailable')

// 4. empty 只在 hasData 时成立：packet.schema.json 要求 status=empty 时 data 非 null，
//    调用方传错（没数据却标空）时退回 ok，不产出违约的包
eq(packetStatus('ok', false, true), 'ok', '没有数据时不产生 empty（schema 要求 empty 的 data 非 null）')

console.log(`packetStatus: ${n} assertions passed`)
