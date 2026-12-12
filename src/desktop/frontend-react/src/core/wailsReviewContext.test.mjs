import assert from 'node:assert/strict'
import test from 'node:test'
import {readFileSync} from 'node:fs'
import ts from 'typescript'

test('共享复盘绑定仍能反序列化上下文和证据包', async () => {
  const source = readFileSync(new URL('../../wailsjs/go/models.ts', import.meta.url), 'utf8')
  const {outputText} = ts.transpileModule(source, {compilerOptions: {target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.ESNext}})
  const {capability} = await import(`data:text/javascript;base64,${Buffer.from(outputText).toString('base64')}`)
  const context = capability.ReviewContext.createFrom(JSON.stringify({kind: 'close', date: '2026-11-27', evidenceDate: '2026-11-27', digest: 'facts', packets: {pools: [123, 125]}, notes: ['来源缺数']}))
  assert.equal(context.date, '2026-11-27')
  assert.deepEqual(context.packets, {pools: [123, 125]})
  assert.deepEqual(context.notes, ['来源缺数'])
})
