import test from 'node:test'
import assert from 'node:assert/strict'
import {bindMcpUiBridge} from './mcpUiBridgeModel.ts'

test('bindMcpUiBridge forwards success, denial, and thrown errors cleanly', async () => {
  let handler = null
  const replies = []
  const stop = bindMcpUiBridge({
    subscribe(cb) {
      handler = cb
      return () => { handler = null }
    },
    async runCommand(commandId, params) {
      if (commandId === 'stock.openContext') {
        return {ok: true, result: {opened: true, params}}
      }
      if (commandId === 'denied.cmd') {
        return {ok: false, error: '用户取消了确认'}
      }
      throw new Error('boom')
    },
    async complete(callId, resultJSON, errMsg) {
      replies.push({callId, resultJSON, errMsg})
    },
  })

  assert.ok(handler)
  handler({callId: 'c1', commandId: 'stock.openContext', params: {code: 'sh600519'}})
  handler({callId: 'c2', commandId: 'denied.cmd', params: {}})
  handler({callId: 'c3', commandId: 'explode.cmd', params: {}})
  await new Promise(r => setTimeout(r, 20))

  assert.equal(replies.length, 3)
  assert.deepEqual(JSON.parse(replies[0].resultJSON), {opened: true, params: {code: 'sh600519'}})
  assert.equal(replies[0].errMsg, '')
  assert.equal(replies[1].resultJSON, '')
  assert.equal(replies[1].errMsg, '用户取消了确认')
  assert.equal(replies[2].resultJSON, '')
  assert.equal(replies[2].errMsg, 'boom')

  stop()
  assert.equal(handler, null)
})
