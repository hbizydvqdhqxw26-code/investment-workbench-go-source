import assert from 'node:assert/strict'
import test from 'node:test'
import {createElement} from 'react'
import {renderToStaticMarkup} from 'react-dom/server'
import {createServer} from 'vite'

test('BoardView renders the partial funds list and honors an explicit relationship choice', async t => {
  const vite = await createServer({configFile: false, server: {middlewareMode: true, hmr: false}, appType: 'custom'})
  t.after(() => vite.close())
  const {BoardView} = await vite.ssrLoadModule('/src/panels/board/BoardView.tsx')
  const {retainFeed, refreshFeed} = await vite.ssrLoadModule('/src/core/feed.ts')
  const {boardKey} = await vite.ssrLoadModule('/src/panels/board/projection.ts')
  const {projectBoardRank} = await vite.ssrLoadModule('/src/panels/board/rankPacket.ts')
  const funds = Array.from({length: 496}, (_, i) => ({
    code: `BK${String(i + 1).padStart(4, '0')}`, name: `测试板块${i + 1}`, main_net: 1e8 + i,
  }))
  const flush = () => new Promise(resolve => setImmediate(resolve))

  for (const [tab, sort] of [['rank', 'change'], ['fund', 'main']]) {
    const key = boardKey('concept', sort, false)
    let packet = {status: 'partial', provider: '东财', rows: funds, total: funds.length}
    t.after(retainFeed(key, async () => projectBoardRank(packet), () => 300000))
    const render = display => renderToStaticMarkup(createElement(BoardView, {
      panel: {id: `test-${tab}`, type: 'board', link: 'none', params: {tab, board: 'concept', display}},
    }))
    await flush()
    const fallback = render()
    assert.match(fallback, /部分缺失/)
    assert.match(fallback, /aria-label="板块明细"/)
    assert.equal([...fallback.matchAll(/data-row-code=/g)].length, 496)
    assert.doesNotMatch(fallback, /data-board-relationship/)
    assert.match(render('relationship'), /缺少涨幅或资金占比，暂不能绘制关系图/)

    packet = {status: 'ok', provider: '东财', rows: [{...funds[0], change_pct: 0, main_pct: 0}], total: 1}
    refreshFeed(key)
    await flush()
    assert.match(render(), /data-board-relationship/)
    assert.doesNotMatch(render(), /暂不能绘制关系图/)
    assert.match(render('table'), /aria-label="板块明细"/)
  }
})
